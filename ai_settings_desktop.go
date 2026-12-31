//go:build (darwin && !ios) || windows

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type aiJob struct {
	cancel       context.CancelFunc
	manualModel  string
	keepVerified bool
}

type aiModelCatalog struct {
	cancel context.CancelFunc
	models []aiModel
	err    error
}

type codexAccountJob struct {
	cancel   context.CancelFunc
	signIn   bool
	targetID string
}

type detectedAISubscription struct {
	protocol aiProtocol
	name     string
	account  string
	logo     string
}

type aiSettings struct {
	adding                bool
	preset, endpoint, key string
	keyVisible            bool
	formError             string
	focusForm             bool
	authOpen              bool
	editID                string
	manualID, manualModel string
	expandedID            string
	focusKind, focusID    string
	jobs                  map[string]*aiJob
	modelCatalogs         map[string]*aiModelCatalog
	codexJob              *codexAccountJob
	detected              []detectedAISubscription
	codexError            error
	codexSignInError      string
	notice                string
}

var (
	aiIconShowKey = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M1.5 8S3.8 4 8 4s6.5 4 6.5 4-2.3 4-6.5 4S1.5 8 1.5 8Z" fill="none" stroke="currentColor" stroke-width="1.3"/><circle cx="8" cy="8" r="1.7" fill="currentColor"/></svg>`,
	))
	aiIconHideKey = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg"><path d="M3 3l10 10M5 4.7A7 7 0 0 1 8 4c4.2 0 6.5 4 6.5 4a11 11 0 0 1-2 2.2M10 11.7a7 7 0 0 1-2 .3C3.8 12 1.5 8 1.5 8a10 10 0 0 1 2-2.2" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
	))
)

func (a *aiSettings) clearKey() {
	a.key = ""
	a.keyVisible = false
}

func (a *aiSettings) closeForm() {
	a.clearKey()
	a.preset, a.endpoint, a.editID, a.formError = "", "", "", ""
	a.focusForm = false
}

func (a *aiSettings) requestFocus(kind, id string) {
	a.focusKind = kind
	a.focusID = id
}

func (a *aiSettings) consumeFocus(kind, id string) bool {
	if a.focusKind == kind && a.focusID == id {
		a.focusKind = ""
		a.focusID = ""
		return true
	}
	return false
}

func (a *aiSettings) clearPendingFocus() {
	a.focusKind = ""
	a.focusID = ""
}

func (a *aiSettings) setCodexAccount(email string) {
	a.detected = slices.DeleteFunc(a.detected, func(item detectedAISubscription) bool { return item.protocol == aiCodex })
	if email != "" {
		a.detected = append(a.detected, detectedAISubscription{protocol: aiCodex, name: "Codex", account: email, logo: "codex"})
	}
}

func (a *aiSettings) cancelCodexJob() {
	if job := a.codexJob; job != nil {
		a.codexJob = nil
		job.cancel()
	}
}

func (a *snipTick) cancelAIJobs() {
	for _, job := range a.ai.jobs {
		job.cancel()
	}
	for id := range a.ai.modelCatalogs {
		a.forgetAIModelCatalog(id)
	}
	a.ai.cancelCodexJob()
	a.ai.jobs = nil
	a.ai.closeForm()
}

func (a *snipTick) findCodexAccount() {
	a.startCodexAccountJob(false, "")
}

func (a *snipTick) startCodexAccountJob(signIn bool, targetID string) {
	if job := a.ai.codexJob; job != nil {
		if !signIn || (job.signIn && job.targetID == targetID) {
			return
		}
		// An explicit browser sign-in can start while local detection is pending.
		a.ai.cancelCodexJob()
	}
	timeout := 8 * time.Second
	if signIn {
		timeout = 3 * time.Minute
		a.ai.authOpen = true
		a.ai.codexSignInError = ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	job := &codexAccountJob{cancel: cancel, signIn: signIn, targetID: targetID}
	a.ai.codexJob = job
	go func() {
		defer cancel()
		var email string
		var err error
		if signIn {
			email, err = signInCodex(ctx, func(raw string) error {
				u, err := url.Parse(raw)
				if err != nil || u.Scheme != "https" || (u.Hostname() != "auth.openai.com" && u.Hostname() != "chatgpt.com") {
					return errAIAuth
				}
				opened := make(chan error, 1)
				a.settings.Update(func() {
					if a.quitting || a.ai.codexJob != job || ctx.Err() != nil {
						opened <- errAIAuth
						return
					}
					opened <- mygo.Shell.OpenExternal(raw)
				})
				select {
				case err := <-opened:
					return err
				case <-ctx.Done():
					return ctx.Err()
				}
			})
		} else {
			email, err = connectedCodexAccount(ctx)
		}
		if err != nil && ctx.Err() != nil {
			err = ctx.Err()
		}
		a.settings.Update(func() {
			a.finishCodexAccountJob(job, email, err)
		})
	}()
}

func (a *snipTick) finishCodexAccountJob(job *codexAccountJob, email string, err error) {
	if a.quitting || a.ai.codexJob != job {
		return
	}
	a.ai.codexJob = nil
	if !job.signIn {
		a.ai.setCodexAccount(email)
		a.ai.codexError = err
		return
	}
	if err != nil {
		if errors.Is(err, errAICodexMissing) {
			a.ai.codexError = err
			a.ai.authOpen = true
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			a.ai.codexSignInError = "Codex sign-in timed out. Try again."
		} else {
			a.ai.codexSignInError = "Couldn’t sign in to Codex. Try again."
		}
		return
	}
	a.ai.setCodexAccount(email)
	a.ai.codexError = nil
	if job.targetID != "" {
		conn, ok := a.aiConnection(job.targetID)
		if !ok {
			return
		}
		if !strings.EqualFold(conn.Account, email) {
			a.forgetAIJob(conn.ID)
			a.forgetAIModelCatalog(conn.ID)
			conn.CheckIssue = aiCheckAuth
			a.storeAISettings(a.preferencesWithAIConnection(conn))
			a.ai.codexSignInError = "Sign in with this connection’s Codex account."
			return
		}
		a.ai.adding, a.ai.authOpen = false, false
		if conn.Model != "" {
			if conn.CheckIssue == aiCheckAuth {
				conn.CheckIssue = ""
				a.storeAISettings(a.preferencesWithAIConnection(conn))
			}
			return
		}
		a.startAIProbe(conn)
		return
	}
	a.connectAISubscription(detectedAISubscription{protocol: aiCodex, name: "Codex", account: email})
}

func (a *snipTick) storeAISettings(prefs preferences) bool {
	if err := savePreferences(a.prefsPath, prefs); err != nil {
		a.ai.notice = "Couldn’t save AI settings. Try again."
		return false
	}
	a.prefs = prefs
	a.ai.notice = ""
	return true
}

func (a *snipTick) aiConnection(id string) (aiConnection, bool) {
	for _, conn := range a.prefs.AIConnections {
		if conn.ID == id {
			return conn, true
		}
	}
	return aiConnection{}, false
}

func (a *snipTick) addAIConnection(conn aiConnection, key string) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		a.ai.notice = "Couldn’t save AI settings. Try again."
		return
	}
	conn.ID = hex.EncodeToString(id)
	if conn.Protocol != aiCodex {
		if err := saveAIKey(conn.ID, key); err != nil {
			a.ai.notice = "Couldn’t access the API key in Keychain."
			return
		}
	}
	prefs := a.prefs
	prefs.AIConnections = slices.Clone(prefs.AIConnections)
	old, editing := a.aiConnection(a.ai.editID)
	if editing {
		index := slices.IndexFunc(prefs.AIConnections, func(item aiConnection) bool { return item.ID == old.ID })
		prefs.AIConnections[index] = conn
	} else {
		prefs.AIConnections = append(prefs.AIConnections, conn)
	}
	if editing && prefs.ActiveAIConnection == old.ID {
		prefs.ActiveAIConnection = conn.ID
	}
	if !a.storeAISettings(prefs) {
		if conn.Protocol != aiCodex {
			_ = deleteAIKey(conn.ID)
		}
		return
	}
	if editing {
		a.forgetAIJob(old.ID)
		a.forgetAIModelCatalog(old.ID)
		if a.ai.expandedID == old.ID {
			if prefs.ActiveAIConnection == conn.ID {
				a.ai.expandedID = ""
			} else {
				a.ai.expandedID = conn.ID
			}
		}
		if old.Protocol != aiCodex {
			if err := deleteAIKey(old.ID); err != nil {
				a.ai.notice = "Couldn’t access the API key in Keychain."
			}
		}
	}
	a.ai.closeForm()
	a.ai.adding, a.ai.authOpen = false, false
	a.startAIProbe(conn)
}

func (a *snipTick) savedSubscription(subscription detectedAISubscription) (aiConnection, bool) {
	for _, conn := range a.prefs.AIConnections {
		if conn.Protocol == subscription.protocol && strings.EqualFold(conn.Account, subscription.account) {
			return conn, true
		}
	}
	return aiConnection{}, false
}

func (a *snipTick) availableAISubscriptions() []detectedAISubscription {
	return slices.DeleteFunc(slices.Clone(a.ai.detected), func(item detectedAISubscription) bool {
		_, exists := a.savedSubscription(item)
		return exists
	})
}

func (a *snipTick) connectAISubscription(subscription detectedAISubscription) {
	a.ai.cancelCodexJob()
	a.ai.codexSignInError = ""
	a.ai.closeForm()
	if existing, ok := a.savedSubscription(subscription); ok {
		a.ai.adding, a.ai.authOpen = false, false
		if !existing.verified() {
			a.startAIProbe(existing)
		}
		return
	}
	a.addAIConnection(aiConnection{Name: subscription.name, Account: subscription.account, Protocol: subscription.protocol}, "")
	if _, ok := a.savedSubscription(subscription); ok && len(a.availableAISubscriptions()) > 0 {
		a.ai.adding = true
	}
}

func aiPresetForForm(name string) (aiPreset, bool) {
	index := slices.IndexFunc(aiPresets, func(preset aiPreset) bool { return preset.name == name })
	if index < 0 {
		return aiPreset{}, false
	}
	return aiPresets[index], true
}

func (a *snipTick) connectAIKey() {
	preset, ok := aiPresetForForm(a.ai.preset)
	if !ok {
		return
	}
	endpoint := preset.endpoint
	name := preset.name
	if endpoint == "" {
		var err error
		endpoint, err = normalizeAIEndpoint(a.ai.endpoint)
		if err != nil {
			a.ai.formError = "Enter a valid HTTPS API address. HTTP is allowed for loopback only."
			a.ai.focusForm = true
			return
		}
		u, _ := url.Parse(endpoint)
		name = u.Host
	}
	key := strings.TrimSpace(a.ai.key)
	if key == "" {
		a.ai.formError = "Enter an API key."
		a.ai.focusForm = true
		return
	}
	conn := aiConnection{Name: name, Protocol: preset.protocol, Endpoint: endpoint}
	if old, ok := a.aiConnection(a.ai.editID); ok && old.Protocol == conn.Protocol && old.Endpoint == endpoint {
		conn.ManualModel = old.ManualModel
	}
	a.ai.formError = ""
	a.addAIConnection(conn, key)
}

func aiBackendFor(conn aiConnection) (aiBackend, error) {
	if conn.Protocol == aiCodex {
		return aiCodexBackend{email: conn.Account}, nil
	}
	key, err := loadAIKey(conn.ID)
	if err != nil || key == "" {
		return nil, errAIKey
	}
	return aiAPI{connection: conn, key: key, client: aiHTTPClient}, nil
}

func (a *snipTick) startAIProbe(conn aiConnection) {
	saved, ok := a.aiConnection(conn.ID)
	if !ok {
		return
	}
	keepVerified := saved.verified() && conn.ManualModel != saved.ManualModel
	if !keepVerified {
		conn.Model, conn.Effort, conn.CheckIssue = "", "", ""
		if conn != saved && !a.storeAISettings(a.preferencesWithAIConnection(conn)) {
			return
		}
	}
	a.forgetAIJob(conn.ID)
	if a.ai.jobs == nil {
		a.ai.jobs = make(map[string]*aiJob)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	job := &aiJob{cancel: cancel, manualModel: conn.ManualModel, keepVerified: keepVerified}
	a.ai.jobs[conn.ID] = job
	a.ai.notice = ""
	go func() {
		defer cancel()
		var model aiModel
		backend, err := aiBackendFor(conn)
		if err == nil {
			model, err = chooseAIModel(ctx, backend, conn.ManualModel)
		}
		a.settings.Update(func() {
			a.finishAIProbe(conn.ID, job, model, err)
		})
	}()
}

func (a *snipTick) preferencesWithAIConnection(conn aiConnection) preferences {
	prefs := a.prefs
	prefs.AIConnections = slices.Clone(prefs.AIConnections)
	i := slices.IndexFunc(prefs.AIConnections, func(item aiConnection) bool { return conn.ID == item.ID })
	prefs.AIConnections[i] = conn
	return prefs
}

func (a *snipTick) finishAIProbe(id string, job *aiJob, model aiModel, err error) {
	if a.quitting || a.ai.jobs[id] != job {
		return
	}
	delete(a.ai.jobs, id)
	conn, ok := a.aiConnection(id)
	if !ok {
		return
	}
	if err != nil {
		if job.keepVerified {
			a.ai.notice = "Couldn’t verify the selected model."
			return
		}
		conn.CheckIssue = aiCheckFailure(err)
	} else {
		if job.keepVerified {
			conn.ManualModel = job.manualModel
		}
		conn.Model, conn.Effort = model.ID, model.Effort
		if conn.ManualModel == "" {
			conn.AutomaticModel, conn.AutomaticEffort = model.ID, model.Effort
		}
	}
	prefs := a.preferencesWithAIConnection(conn)
	if conn.verified() && prefs.ActiveAIConnection == "" && !prefs.AISelectionRequired {
		prefs.ActiveAIConnection = conn.ID
	}
	if !a.storeAISettings(prefs) {
		return
	}
	if prefs.ActiveAIConnection == conn.ID && a.ai.expandedID == conn.ID {
		a.ai.expandedID = ""
	}
	if conn.CheckIssue == aiCheckModelID && a.ai.manualID == "" && a.ai.preset == "" && a.ai.editID == "" {
		a.ai.manualID = id
		a.ai.manualModel = conn.ManualModel
		if id != a.prefs.ActiveAIConnection {
			a.ai.expandedID = id
		}
	}
}

func (a *snipTick) cancelAIProbe(id string) {
	job := a.ai.jobs[id]
	if job == nil {
		return
	}
	a.forgetAIJob(id)
	a.requestConnectionFocus(id)
	if job.keepVerified {
		return
	}
	if conn, ok := a.aiConnection(id); ok {
		conn.CheckIssue = aiCheckCancelled
		a.storeAISettings(a.preferencesWithAIConnection(conn))
	}
}

func (a *snipTick) loadAIModelCatalog(conn aiConnection) {
	if a.settings == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), aiRequestTimeout)
	catalog := &aiModelCatalog{cancel: cancel}
	if a.ai.modelCatalogs == nil {
		a.ai.modelCatalogs = make(map[string]*aiModelCatalog)
	}
	a.ai.modelCatalogs[conn.ID] = catalog
	go func() {
		defer cancel()
		var models []aiModel
		backend, err := aiBackendFor(conn)
		if err == nil {
			models, err = backend.models(ctx)
		}
		a.settings.Update(func() {
			if !a.quitting && a.ai.modelCatalogs[conn.ID] == catalog {
				catalog.models, catalog.err = aiSelectableModels(models), err
				catalog.cancel = nil
			}
		})
	}()
}

func (a *snipTick) forgetAIModelCatalog(id string) {
	if catalog := a.ai.modelCatalogs[id]; catalog != nil {
		if catalog.cancel != nil {
			catalog.cancel()
		}
		delete(a.ai.modelCatalogs, id)
	}
}

func (a *snipTick) forgetAIJob(id string) {
	if job := a.ai.jobs[id]; job != nil {
		job.cancel()
		delete(a.ai.jobs, id)
	}
	if a.ai.manualID == id {
		a.ai.manualID = ""
		a.ai.manualModel = ""
	}
}

func (a *snipTick) selectAIConnection(id string) {
	conn, ok := a.aiConnection(id)
	if !ok || !conn.verified() || a.ai.jobs[id] != nil || a.prefs.ActiveAIConnection == id {
		return
	}
	prefs := a.prefs
	prefs.ActiveAIConnection = id
	prefs.AISelectionRequired = false
	if !a.storeAISettings(prefs) {
		return
	}
	if a.ai.expandedID == id {
		a.ai.expandedID = ""
	}
	a.ai.requestFocus("current-menu", id)
}

func (a *snipTick) removeAIConnection(conn aiConnection) {
	prefs := a.prefs
	prefs.AIConnections = slices.DeleteFunc(slices.Clone(prefs.AIConnections), func(item aiConnection) bool { return item.ID == conn.ID })
	if conn.ID == prefs.ActiveAIConnection {
		prefs.ActiveAIConnection = ""
		prefs.AISelectionRequired = len(prefs.AIConnections) > 0
	}
	if len(prefs.AIConnections) == 0 {
		prefs.AISelectionRequired = false
	}
	if !a.storeAISettings(prefs) {
		return
	}
	a.forgetAIJob(conn.ID)
	a.forgetAIModelCatalog(conn.ID)
	if a.ai.expandedID == conn.ID {
		a.ai.expandedID = ""
	}
	if a.ai.codexJob != nil && a.ai.codexJob.targetID == conn.ID {
		a.ai.cancelCodexJob()
		a.ai.authOpen = false
	}
	if a.ai.editID == conn.ID {
		a.ai.closeForm()
	}
	if conn.Protocol != aiCodex {
		if err := deleteAIKey(conn.ID); err != nil {
			a.ai.notice = "Couldn’t access the API key in Keychain."
		}
	}
	if a.prefs.ActiveAIConnection != "" {
		a.ai.requestFocus("current-menu", a.prefs.ActiveAIConnection)
	} else if len(a.prefs.AIConnections) > 0 {
		a.ai.requestFocus("row", a.prefs.AIConnections[0].ID)
	}
}

func (a *snipTick) editAIKey(conn aiConnection) {
	a.ai.closeForm()
	a.ai.manualID, a.ai.manualModel = "", ""
	a.ai.preset = "Custom API"
	if preset, ok := presetForConnection(conn); ok {
		a.ai.preset = preset.name
	}
	a.ai.endpoint = conn.Endpoint
	a.ai.editID = conn.ID
	if conn.ID != a.prefs.ActiveAIConnection {
		a.ai.expandedID = conn.ID
	}
	a.ai.focusForm = true
}

func presetForConnection(conn aiConnection) (aiPreset, bool) {
	for _, preset := range aiPresets {
		if preset.endpoint != "" && preset.endpoint == conn.Endpoint && preset.protocol == conn.Protocol {
			return preset, true
		}
	}
	return aiPreset{}, false
}

func aiCheckFailure(err error) aiCheckIssue {
	switch {
	case errors.Is(err, errAIAuth), errors.Is(err, errAIKey):
		return aiCheckAuth
	case errors.Is(err, errAIModelID):
		return aiCheckModelID
	case errors.Is(err, errAICredit):
		return aiCheckCredit
	case errors.Is(err, errAIModel), errors.Is(err, errAIOutput):
		return aiCheckVision
	default:
		return aiCheckConnect
	}
}

func (a *snipTick) aiStatusColor(t *ui.Theme) ui.Color {
	conn, ok := a.aiConnection(a.prefs.ActiveAIConnection)
	if !ok {
		if len(a.ai.jobs) > 0 || a.ai.browserAuthPending() {
			return t.Accent
		}
		return t.TextMuted
	}
	switch {
	case conn.verified():
		return t.Success
	case a.ai.jobs[conn.ID] != nil:
		return t.Accent
	default:
		return t.Warning
	}
}

func (a *aiSettings) browserAuthPending() bool {
	return a.codexJob != nil && a.codexJob.signIn
}

func (a *snipTick) readyAIConnection() (aiConnection, bool) {
	conn, ok := a.aiConnection(a.prefs.ActiveAIConnection)
	return conn, ok && conn.verified()
}

func (a *snipTick) prepareRedactionAI() {
	a.cancelRedactionAIPreparation()
	// Warm the local Codex process during selection for either AI Redaction or Translation.
	if conn, ok := a.readyAIConnection(); ok && conn.Protocol == aiCodex {
		a.redactionCodex = (aiCodexBackend{email: conn.Account}).prepare(aiModel{ID: conn.Model, Effort: conn.Effort})
	}
}

func (a *snipTick) takePreparedCodex(conn aiConnection) *aiCodexPreparation {
	if conn.Protocol != aiCodex || a.redactionCodex == nil {
		return nil
	}
	if !strings.EqualFold(a.redactionCodex.backend.email, conn.Account) {
		return nil
	}
	prepared := a.redactionCodex
	a.redactionCodex = nil
	if prepared.confirm != nil {
		prepared.confirm <- aiModel{ID: conn.Model, Effort: conn.Effort}
	}
	return prepared
}

func (a *snipTick) cancelRedactionAIPreparation() {
	if a.redactionCodex != nil {
		a.redactionCodex.cancel()
		a.redactionCodex = nil
	}
}

type aiScanAnalyzer struct {
	detect  func(context.Context, []byte) (aiDetection, error)
	release func()
}

// currentAIAnalyzer snapshots the user-selected connection on the main thread.
// The scan owns the preparation even when encoding fails before detection.
func (a *snipTick) currentAIAnalyzer() (aiScanAnalyzer, bool) {
	conn, ok := a.readyAIConnection()
	if !ok {
		return aiScanAnalyzer{}, false
	}
	prepared := a.takePreparedCodex(conn)
	model := aiModel{ID: conn.Model, Effort: conn.Effort}
	release := func() {}
	if prepared != nil {
		release = prepared.cancel
	}
	return aiScanAnalyzer{release: release, detect: func(ctx context.Context, png []byte) (aiDetection, error) {
		// Bound both HTTP and the Codex app-server from the time analysis starts.
		ctx, cancel := context.WithTimeout(ctx, aiRequestTimeout)
		defer cancel()
		if prepared != nil {
			detection, _, err := prepared.detect(ctx, model, png)
			return detection, err
		}
		backend, err := aiBackendFor(conn)
		if err != nil {
			return aiDetection{}, err
		}
		detection, _, err := backend.detect(ctx, model, png)
		return detection, err
	}}, true
}

func aiConnectionModelBadge(conn aiConnection) string {
	provider := strings.TrimSpace(conn.Name)
	if provider == "" {
		provider = "AI"
	}
	model := strings.TrimSpace(conn.Model)
	if model == "" || model == aiEndpointDefault {
		return provider
	}
	return provider + " · " + model
}

// Once the source is known, changing the target only needs a translation.
// Keep image fallback for selections without a usable transcript.
func (req *aiTranslationRequest) resolveTranslationSource(ctx context.Context, png []byte, read func(context.Context, byte, []byte) ocrResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if req.SourceText == "" && req.SourceLanguage == "" {
		ocr := read(ctx, ocrTranslation, png)
		if err := ctx.Err(); err != nil {
			return err
		}
		if ocr.OK && translationTextCandidate(ocr.Text) {
			req.SourceText = normalizeTranslationMultiline(ocr.Text)
		}
	}
	if req.TextOnly && strings.TrimSpace(req.SourceText) == "" {
		return errTranslationOCR
	}
	if req.SourceText != "" && req.SourceLanguage == "" {
		req.SourceLanguage = detectTranslationLanguage(req.SourceText)
		if req.SourceReady != nil {
			req.SourceReady(req.SourceText, req.SourceLanguage)
		}
	}
	return ctx.Err()
}

// currentAITranslator snapshots the active verified AI connection on the main thread.
func (a *snipTick) currentAITranslator(timing *translationTiming) (func(context.Context, []byte, aiTranslationRequest) (aiTranslation, error), string, bool) {
	conn, ok := a.readyAIConnection()
	if !ok {
		return nil, "", false
	}
	selection := a.takePreparedCodex(conn)
	model := aiModel{ID: conn.Model, Effort: conn.Effort}
	badge := aiConnectionModelBadge(conn)
	return func(ctx context.Context, png []byte, req aiTranslationRequest) (aiTranslation, error) {
		ctx, cancel := context.WithTimeout(ctx, aiTranslationTimeout)
		defer cancel()
		prepared := selection
		// Preview and recent captures have no selection phase. Overlap
		// their one-shot Codex handshake with OCR, without sending input.
		if prepared == nil && conn.Protocol == aiCodex && req.SourceText == "" && req.SourceLanguage == "" {
			prepared = (aiCodexBackend{email: conn.Account}).prepare(model)
		}
		if prepared != nil {
			defer prepared.cancel()
		}
		read := localOCR.request
		if timing != nil {
			read = func(ctx context.Context, kind byte, data []byte) ocrResult {
				start := time.Now()
				result := localOCR.request(ctx, kind, data)
				timing.ocr = time.Since(start)
				return result
			}
		}
		if err := req.resolveTranslationSource(ctx, png, read); err != nil {
			return aiTranslation{}, err
		}
		if prepared != nil {
			return req.sendTranslation(ctx, prepared, model, png)
		}
		backend, err := aiBackendFor(conn)
		if err != nil {
			return aiTranslation{}, err
		}
		return req.sendTranslation(ctx, backend, model, png)
	}, badge, true
}

func (req aiTranslationRequest) sendTranslation(ctx context.Context, backend aiTranslationBackend, model aiModel, png []byte) (aiTranslation, error) {
	if req.SourceText != "" {
		translated, _, err := backend.translateText(ctx, model, req)
		return translated, err
	}
	if req.TextOnly {
		return aiTranslation{}, errTranslationOCR
	}
	translated, _, err := backend.translate(ctx, model, prepareTranslationImage(png), req)
	return translated, err
}

func (a *snipTick) aiSettingsView(c *ui.Context) {
	t := c.Theme()
	detected := a.availableAISubscriptions()
	saved := len(a.prefs.AIConnections)
	showCodexSetup := !slices.ContainsFunc(a.prefs.AIConnections, func(conn aiConnection) bool { return conn.Protocol == aiCodex })
	showSubscriptions := showCodexSetup || len(detected) > 0 || a.ai.authOpen
	showCatalog := saved == 0 || a.ai.adding
	hasExpandedOther := a.ai.expandedID != "" && a.ai.expandedID != a.prefs.ActiveAIConnection &&
		slices.ContainsFunc(a.prefs.AIConnections, func(conn aiConnection) bool { return conn.ID == a.ai.expandedID })
	if a.ai.editID != "" || a.ai.manualID != "" || a.ai.preset != "" || a.ai.authOpen || (saved > 0 && a.ai.adding) || hasExpandedOther {
		c.OnWindowShortcut(0, ui.KeyEscape, a.dismissAISubview)
	}

	if saved > 0 {
		a.aiSavedConnectionsView(c)
	}
	if showCatalog {
		if showSubscriptions {
			a.aiSubscriptionView(c, detected, saved > 0, showCodexSetup)
		}
		a.aiAPIKeyView(c, saved > 0, !showSubscriptions)
	} else {
		p := snipTickPalette(c)
		hint := localized("API Keys")
		switch {
		case len(detected) > 0:
			hint = fmt.Sprintf(localized("Local sign-ins (%d)"), len(detected))
		case showCodexSetup:
			hint = localized("Subscription or API key")
		}
		addBtn := ui.ButtonBase(c.Key("add")).Role(ui.RoleButton).Label(localized("Add Connection")).
			Height(38).Padding(0, 14).Gap(8).Radius(dsRadiusMD).FillWidth().MinWidth(0).
			Justify(ui.Start).AlignItems(ui.Center).
			Border(1, p.borderControl).BorderStyle(ui.BorderDashed).
			Transition(dsColorTransition(dsDurMicro)).
			Expanded(false).OnClick(a.toggleAICatalog)
		if a.ai.consumeFocus("add", "") {
			addBtn.Focus(ui.FocusOptions{PreventScroll: true})
		}
		bg := p.surfaceCard
		if addBtn.Hovered() {
			bg = p.surfaceRecessed
		}
		addBtn.Background(bg).Children(func() {
			ui.Text(c, "+ "+localized("Add Connection")).Grow(1).MinWidth(0).
				FontSize(dsTypeControl).FontWeight(500).TextColor(p.textPrimary).SingleLine()
			ui.Text(c, hint).FontSize(dsTypeCaption).TextColor(p.textTertiary).SingleLine().Shrink(1)
		})
	}
	if a.ai.notice != "" {
		ui.Text(c, localized(a.ai.notice)).Role(ui.RoleStatus).FontSize(12).TextColor(t.Danger).Wrap()
	}
	a.ai.clearPendingFocus()
}

func (a *snipTick) toggleAICatalog() {
	// The add and replace forms share a draft, so only one is open at a time.
	a.ai.closeForm()
	wasAdding := a.ai.adding
	a.ai.adding = !a.ai.adding
	if wasAdding && !a.ai.adding && len(a.prefs.AIConnections) > 0 {
		a.ai.requestFocus("add", "")
	}
	if a.ai.adding && a.settings != nil {
		a.findCodexAccount()
	}
}

func (a *snipTick) requestConnectionFocus(id string) {
	if id == "" {
		return
	}
	if id == a.prefs.ActiveAIConnection {
		a.ai.requestFocus("current-menu", id)
	} else {
		a.ai.requestFocus("row", id)
	}
}

func (a *snipTick) dismissAISubview() {
	switch {
	case a.ai.editID != "":
		targetID := a.ai.editID
		a.ai.closeForm()
		a.requestConnectionFocus(targetID)
	case a.ai.preset != "":
		presetName := a.ai.preset
		a.ai.closeForm()
		a.ai.requestFocus("preset", presetName)
	case a.ai.manualID != "":
		targetID := a.ai.manualID
		a.ai.manualID, a.ai.manualModel = "", ""
		a.requestConnectionFocus(targetID)
	case a.ai.authOpen:
		a.ai.cancelCodexJob()
		a.ai.authOpen = false
		a.ai.codexSignInError = ""
	case len(a.prefs.AIConnections) > 0 && a.ai.adding:
		a.ai.adding = false
		a.ai.requestFocus("add", "")
	case a.ai.expandedID != "":
		targetID := a.ai.expandedID
		a.ai.expandedID = ""
		a.ai.requestFocus("row", targetID)
	}
}

func (a *snipTick) aiSubscriptionView(c *ui.Context, detected []detectedAISubscription, saved, showCodexSetup bool) {
	p := snipTickPalette(c)
	codexDetected := slices.ContainsFunc(detected, func(sub detectedAISubscription) bool { return sub.protocol == aiCodex })
	authorizing := a.ai.browserAuthPending()
	title := "Existing Subscription"
	if saved {
		title = "Connect a Subscription"
	}
	aiSettingsGroup(c.Key("subscription"), title, len(detected) > 0, func() {
		dsMetaTag(c, localized("Subscription"), true)
	}, func() {
		if saved {
			aiCatalogCollapseButton(c, a.toggleAICatalog)
		}
	}, func() {
		if len(detected) > 0 {
			ui.Text(c, fmt.Sprintf(localized("Local sign-ins (%d)"), len(detected))).
				FontSize(dsTypeCaption).TextColor(p.textTertiary).Padding(10, 14, 0)
		}
		for i, sub := range detected {
			if i > 0 {
				ui.Divider(c).Margin(0, 14).Background(settingsHairline(c))
			}
			ui.Row(c.Key(sub)).Padding(12, 14).Gap(11).AlignItems(ui.Center).Children(func() {
				dsProviderIcon(c, sub.logo, 28, 18)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).MinWidth(0).Gap(7).AlignItems(ui.Center).Children(func() {
						ui.Text(c, sub.name).FontSize(dsTypeLabel).FontWeight(600).TextColor(p.textPrimary).SingleLine().Shrink(1)
						dsMetaTag(c, localized("Detected"), true)
					})
					ui.Text(c, maskedAIAccount(sub.account)).FontSize(dsTypeMeta).TextColor(p.textSecondary).SingleLine().TruncateMiddle()
				})
				if sub.protocol == aiCodex && authorizing {
					return
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					dsCompactPrimaryButton(c, localized("Use Account")).
						Label(localized("Use Account") + " " + sub.name + " " + maskedAIAccount(sub.account)).
						OnClick(func() { a.connectAISubscription(sub) })
					if sub.protocol == aiCodex {
						dsGhostButton(c, dsCompactControlHeight, 0).Size(dsCompactControlHeight, dsCompactControlHeight).
							Role(ui.RoleMenuButton).
							Label(localized("Connection Actions") + " " + sub.name).
							Menu(func(menu *ui.Menu) {
								if menu.Item(localized("Sign In With Another Account…")).Chosen() {
									a.startCodexAccountJob(true, "")
								}
							}).Children(func() {
							ui.Icon(c, dsIconMore).Size(14, 14).TextColor(p.textTertiary)
						})
					}
				})
			})
		}

		missingCodex := errors.Is(a.ai.codexError, errAICodexMissing)
		if showCodexSetup && !codexDetected {
			if len(detected) > 0 {
				ui.Divider(c).Margin(0, 14).Background(settingsHairline(c))
			}
			ui.Row(c.Key("codex-sign-in")).Padding(12, 14).Gap(11).AlignItems(ui.Center).Children(func() {
				dsProviderIcon(c, "codex", 28, 18)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, "Codex").FontSize(dsTypeLabel).FontWeight(600).TextColor(p.textPrimary).SingleLine()
					ui.Text(c, localized("Sign in with Codex")).FontSize(dsTypeMeta).
						TextColor(p.textSecondary).SingleLine()
				})
				switch {
				case authorizing:
					return
				case missingCodex:
					dsCompactButton(c, localized("Get Codex ↗")).Expanded(a.ai.authOpen).OnClick(func() { a.ai.authOpen = !a.ai.authOpen })
				default:
					dsCompactButton(c, localized("Sign In…")).OnClick(func() { a.startCodexAccountJob(true, "") })
				}
			})
		}
		if authorizing {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 14, 12).Children(func() {
				aiProgressIndicator(c)
				ui.Text(c, localized("Continue in your browser…")).Role(ui.RoleStatus).Grow(1).MinWidth(0).
					FontSize(dsTypeMeta).TextColor(p.accent).Wrap()
				dsCompactButton(c, localized("Cancel Authorization")).Label(localized("Cancel Codex Sign-In")).OnClick(a.cancelCodexAuthorization)
			})
		} else if !codexDetected && missingCodex && a.ai.authOpen {
			ui.Row(c).MinHeight(34).Gap(8).Padding(0, 14, 10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, localized("Install Codex to connect your ChatGPT plan.")).Grow(1).MinWidth(0).
					FontSize(dsTypeMeta).TextColor(p.textSecondary).Wrap()
				dsLinkButton(c, localized("Open Setup Guide ↗"), localized("Open Setup Guide ↗")).OnClick(func() {
					if err := mygo.Shell.OpenExternal("https://developers.openai.com/codex/cli"); err != nil {
						a.ai.notice = "Couldn’t open the Codex setup page."
					}
				})
			})
		}
		if a.ai.codexSignInError != "" {
			ui.Text(c, localized(a.ai.codexSignInError)).Role(ui.RoleStatus).
				FontSize(dsTypeCaption).TextColor(p.warning).Padding(0, 14, 10).Wrap()
		}
	})
}

func (a *snipTick) cancelCodexAuthorization() {
	a.ai.cancelCodexJob()
	a.ai.authOpen = false
	a.ai.codexSignInError = ""
}

func maskedAIAccount(account string) string {
	name, domain, ok := strings.Cut(account, "@")
	if !ok || domain == "" {
		return "•••"
	}
	runes := []rune(name)
	prefix := string(runes[:min(len(runes), 2)])
	if len(runes) > 4 {
		return prefix + "***" + string(runes[len(runes)-2:]) + "@" + domain
	}
	return prefix + "***@" + domain
}

func aiSettingsGroup(c *ui.Context, title string, highlighted bool, headerLeft, headerRight, content func()) {
	p := snipTickPalette(c)
	surface, border := p.surfaceCard, p.hairline
	if highlighted {
		surface = surface.Mix(p.accent, 0.055)
		border = p.accentBorder
		if c.Preferences().HighContrast {
			border = p.accent
		}
	}
	group := ui.Column(c).Gap(6).Transition(dsDisclosureTransition(c.Preferences().ReduceMotion))
	group.Children(func() {
		ui.Row(c).MinHeight(22).Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, localized(title)).FontSize(dsTypeSection).FontWeight(600).
					TextColor(p.textTertiary).SingleLine().Shrink(1).MinWidth(0)
				if headerLeft != nil {
					headerLeft()
				}
			})
			if headerRight != nil {
				headerRight()
			}
		})
		ui.Column(c).Radius(dsRadiusMD).Background(surface).Border(1, border).Children(content)
	})
}

func aiCatalogCollapseButton(c *ui.Context, onClick func()) {
	p := snipTickPalette(c)
	dsGhostButton(c, 24, 7).Gap(3).Expanded(true).Label(localized("Collapse")).OnClick(onClick).Children(func() {
		ui.Text(c, localized("Collapse")).FontSize(11.5).FontWeight(500).TextColor(p.textSecondary).SingleLine()
		ui.Icon(c, dsIconChevron).Size(12, 12).TextColor(p.textTertiary).Rotate(180).AccessHidden(true)
	})
}

func aiInlineCancelButton(c *ui.Context, onClick func()) {
	p := snipTickPalette(c)
	dsGhostButton(c, 22, 7).Gap(4).Label(localized("Cancel")).OnClick(onClick).Children(func() {
		ui.Text(c, localized("Cancel")).FontSize(11).FontWeight(500).TextColor(p.textSecondary).SingleLine()
		ui.Text(c, "Esc").Font(dsFontMono).FontSize(10).TextColor(p.textTertiary).SingleLine().AccessHidden(true)
	})
}

func aiFormRow(c *ui.Context, label string, controls func(string)) {
	p := snipTickPalette(c)
	label = localized(label)
	ui.Row(c).MinHeight(30).GapX(8).GapY(6).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Text(c, label).MinWidth(68).Shrink(0).FontSize(dsTypeFormLabel).FontWeight(500).
			TextColor(p.textPrimary).SingleLine()
		ui.Row(c).Grow(1).MinWidth(164).Gap(6).AlignItems(ui.Center).Children(func() {
			controls(label)
		})
	})
}

func (a *snipTick) aiAPIKeyView(c *ui.Context, saved, canCollapse bool) {
	p := snipTickPalette(c)
	title := "API Keys"
	if saved {
		title = "Add an API Key"
	}
	aiSettingsGroup(c.Key("api"), title, false, func() {
		dsMetaTag(c, localized("Provider Billing"), false)
	}, func() {
		if canCollapse {
			aiCatalogCollapseButton(c, a.toggleAICatalog)
		}
	}, func() {
		ui.Column(c).Gap(8).Padding(12, 14).Children(func() {
			columns := 2
			if width, _ := c.Size(); width < 660 {
				columns = 1
			}
			for i := 0; i < len(aiPresets); i += columns {
				ui.Row(c.Key(i)).Gap(8).AlignItems(ui.Stretch).Children(func() {
					for _, preset := range aiPresets[i:min(i+columns, len(aiPresets))] {
						a.aiPresetTile(c.Key(preset.name), preset)
					}
				})
			}
		})
		if preset, ok := aiPresetForForm(a.ai.preset); ok && a.ai.editID == "" {
			well := ui.Column(c.Key("form-"+preset.name)).Margin(0, 12, 12, 12).Padding(11, 12).Gap(8).
				Radius(8).Background(p.surfaceRecessed).Border(1, p.hairline).
				Transition(dsDisclosureTransition(c.Preferences().ReduceMotion))
			well.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, localized(preset.name)).Grow(1).MinWidth(0).FontSize(12).FontWeight(600).
						TextColor(p.textPrimary).SingleLine()
					presetName := preset.name
					aiInlineCancelButton(c, func() {
						a.ai.closeForm()
						a.ai.requestFocus("preset", presetName)
					})
				})
				a.aiKeyForm(c, preset, false)
			})
		}
	})
}

func (a *snipTick) aiPresetTile(c *ui.Context, preset aiPreset) {
	p := snipTickPalette(c)
	open := a.ai.preset == preset.name && a.ai.editID == ""
	subtitle := localized("Compatible with Chat Completions")
	exists := false
	isHost := false
	if preset.endpoint != "" {
		u, _ := url.Parse(preset.endpoint)
		subtitle = u.Host
		isHost = true
		exists = slices.ContainsFunc(a.prefs.AIConnections, func(conn aiConnection) bool {
			return conn.Endpoint == preset.endpoint && conn.Protocol == preset.protocol
		})
	}
	tile := ui.ButtonBase(c).Role(ui.RoleButton).Label(localized(preset.name)).Expanded(open).
		Grow(1).Basis(0).MinWidth(0).MinHeight(48).Padding(8, 10).Gap(9).Radius(8).
		Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(func() {
		a.ai.closeForm()
		a.ai.manualID, a.ai.manualModel = "", ""
		if !open {
			a.ai.preset = preset.name
			a.ai.focusForm = true
		}
	})
	if a.ai.consumeFocus("preset", preset.name) {
		tile.Focus(ui.FocusOptions{PreventScroll: true})
	}
	surface, border := p.surfaceRecessed, p.hairline
	switch {
	case open:
		surface, border = p.accentSoft, p.accent
	case tile.Hovered():
		surface = p.accentSoft
	}
	tile.Background(surface).Border(1, border).
		Transition(dsColorTransition(dsDurFast)).Children(func() {
		dsProviderIcon(c, preset.logo, 26, 16)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, localized(preset.name)).FontSize(dsTypeControl).FontWeight(600).
				TextColor(p.textPrimary).SingleLine()
			sub := ui.Text(c, subtitle).FontSize(10.5).TextColor(p.textTertiary).SingleLine()
			if isHost {
				sub.Font(dsFontMono)
			}
		})
		if exists {
			aiDot(c, p.success)
		}
	})
}

func (a *snipTick) aiKeyForm(c *ui.Context, preset aiPreset, editing bool) {
	form := ui.Column(c).Gap(8)
	if a.ai.focusForm {
		form.ScrollIntoView()
	}
	form.Children(func() { a.aiKeyFields(c, preset, editing) })
}

func (a *snipTick) aiKeyFields(c *ui.Context, preset aiPreset, editing bool) {
	p := snipTickPalette(c)
	custom := preset.endpoint == ""
	addressInvalid := a.ai.formError == "Enter a valid HTTPS API address. HTTP is allowed for loopback only."
	keyInvalid := a.ai.formError == "Enter an API key."
	focusAddress := a.ai.focusForm && custom && !keyInvalid
	if custom {
		aiFormRow(c.Key("endpoint"), "API Address", func(label string) {
			field := dsTextInput(c, &a.ai.endpoint, true, true).Label(label).Grow(1).MinWidth(0).
				Placeholder("https://api.example.com/v1").OnSubmit(a.connectAIKey).
				Invalid(addressInvalid).OnChange(func() { a.ai.formError = "" })
			if focusAddress {
				field.Focus(ui.FocusOptions{PreventScroll: true})
			}
		})
	}
	aiFormRow(c.Key("key"), "API Key", func(label string) {
		placeholder := localized("Paste an API key…")
		if editing {
			placeholder = localized("Paste a new API key…")
		}
		field := dsTextInput(c, &a.ai.key, true, false).Label(label).Grow(1).MinWidth(0).
			Placeholder(placeholder).OnSubmit(a.connectAIKey).
			Invalid(keyInvalid).OnChange(func() { a.ai.formError = "" })
		if a.ai.focusForm && !focusAddress {
			field.Focus(ui.FocusOptions{PreventScroll: true})
		}
		icon, toggleLabel := aiIconHideKey, localized("Hide API Key")
		if !a.ai.keyVisible {
			field.Password()
			icon, toggleLabel = aiIconShowKey, localized("Show API Key")
		}
		ui.Button(c, "").Size(dsControlHeight, dsControlHeight).Padding(0).Radius(dsRadiusSM).Shrink(0).
			Transition(dsColorTransition(dsDurMicro)).Label(toggleLabel).Tooltip(toggleLabel).
			OnClick(func() { a.ai.keyVisible = !a.ai.keyVisible }).Children(func() {
			ui.Icon(c, icon).Size(14, 14).TextColor(p.textPrimary)
		})
		action := "Connect"
		if editing {
			action = "Update Credential"
		}
		dsPrimaryButton(c, localized(action)).OnClick(a.connectAIKey)
	})
	a.ai.focusForm = false
	if a.ai.formError != "" {
		ui.Text(c, localized(a.ai.formError)).Role(ui.RoleStatus).FontSize(dsTypeCaption).TextColor(p.danger).Wrap()
	}
	ui.Text(c, localized("Keychain stores your API key. Verification sends a test image.")).FontSize(dsTypeCaption).
		TextColor(p.textTertiary).Wrap()
}

func aiDot(c *ui.Context, color ui.Color) {
	ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(color).AccessHidden(true)
}

func aiProgressIndicator(c *ui.Context) {
	color := c.Theme().Accent
	if c.Preferences().ReduceMotion {
		ui.Box(c).Size(10, 10).Shrink(0).Radius(5).Border(1.5, color).AccessHidden(true)
		return
	}
	ui.Spinner(c).Size(12, 12).TextColor(color).AccessHidden(true)
}

func aiConnectionHost(conn aiConnection) string {
	if conn.Endpoint == "" {
		return ""
	}
	if u, err := url.Parse(conn.Endpoint); err == nil && u.Host != "" {
		return u.Host
	}
	return ""
}

func aiConnectionSafeAddress(conn aiConnection) string {
	if conn.Protocol == aiCodex {
		return maskedAIAccount(conn.Account)
	}
	if conn.Endpoint != "" {
		if u, err := url.Parse(conn.Endpoint); err == nil && u.Host != "" {
			clean := url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}
			if s := strings.TrimRight(clean.String(), "/"); s != "" {
				return s
			}
			return u.Host
		}
	}
	return "••••"
}

func aiConnectionSummaryDetail(conn aiConnection) string {
	if conn.Protocol == aiCodex {
		return maskedAIAccount(conn.Account)
	}
	if host := aiConnectionHost(conn); host != "" {
		return host + " · ••••"
	}
	return "••••"
}

func aiConnectionBilling(conn aiConnection) string {
	if conn.Protocol == aiCodex {
		return "Subscription"
	}
	return "Provider Billing"
}

func aiConnectionModelDisplay(conn aiConnection) string {
	if conn.Model == aiEndpointDefault {
		return localized("Provider Default Model")
	}
	return conn.Model
}

func (a *snipTick) selectAIModel(id string, choice aiModel) {
	conn, ok := a.aiConnection(id)
	if !ok || a.ai.jobs[id] != nil {
		return
	}
	if !conn.verified() {
		if choice.ID != "" {
			conn.ManualModel = choice.ID
			a.startAIProbe(conn)
		}
		return
	}

	automatic := conn.automaticSelection()
	model := choice
	if choice.ID == "" {
		if automatic.ID == "" {
			return
		}
		model = automatic
	} else if model.ID == conn.Model && model.Effort == "" {
		model.Effort = conn.Effort
	}
	conn.AutomaticModel, conn.AutomaticEffort = automatic.ID, automatic.Effort
	conn.ManualModel, conn.Model, conn.Effort = choice.ID, model.ID, model.Effort
	if a.storeAISettings(a.preferencesWithAIConnection(conn)) {
		a.forgetAIJob(id)
	}
}

func (a *snipTick) aiModelSelect(c *ui.Context, conn aiConnection, label string) {
	catalog := a.ai.modelCatalogs[conn.ID]
	var options []string
	if conn.verified() && conn.automaticSelection().ID != "" {
		options = append(options, "")
	}
	if catalog != nil {
		for _, model := range catalog.models {
			options = append(options, model.ID)
		}
	}
	if conn.ManualModel != "" && !slices.Contains(options, conn.ManualModel) {
		options = append(options, conn.ManualModel)
	}

	chosen := conn.ManualModel
	value := aiConnectionModelDisplay(conn)
	if value == "" {
		value = localized("Choose Model")
	} else if conn.ManualModel == "" && conn.Model != aiEndpointDefault {
		value = fmt.Sprintf(localized("Automatic · %s"), value)
	}
	labels := dsSelectLabels{
		label: localized(label),
		value: value,
		option: func(id string) string {
			if id == "" {
				return localized("Automatic Model")
			}
			return id
		},
	}
	switch {
	case catalog == nil || catalog.cancel != nil:
		labels.status = localized("Loading models…")
	case catalog.err != nil:
		labels.status = localized("Couldn’t load available models.")
	case len(catalog.models) == 0:
		labels.status = localized("No selectable models returned.")
	}
	trigger, open := dsSelectLabeled(c, &chosen, options, labels)
	probing := a.ai.jobs[conn.ID] != nil
	trigger.FillWidth().MaxWidth(settingsControlWidth).Shrink(1).MinWidth(0).Tooltip(value).Disabled(probing)
	if trigger.Changed() && chosen != conn.ManualModel && !probing {
		if chosen == "" {
			a.selectAIModel(conn.ID, aiModel{})
		} else if catalog != nil {
			for _, model := range catalog.models {
				if model.ID == chosen {
					a.selectAIModel(conn.ID, model)
					break
				}
			}
		}
	}
	if !open {
		if catalog != nil && catalog.err != nil {
			a.forgetAIModelCatalog(conn.ID)
		}
		return
	}
	if catalog == nil {
		a.loadAIModelCatalog(conn)
	}
}

type aiDisambigInfo struct {
	text string
	mono bool
}

func aiConnectionDisambiguators(conns []aiConnection) map[string]aiDisambigInfo {
	nameCounts := make(map[string]int, len(conns))
	for _, conn := range conns {
		nameCounts[localized(conn.Name)]++
	}
	peerIdentity := func(conn aiConnection) string {
		if conn.Protocol == aiCodex {
			if conn.Account == "" {
				return ""
			}
			return maskedAIAccount(conn.Account)
		}
		return aiConnectionHost(conn)
	}
	type peerKey struct{ name, id string }
	peerTotals := make(map[peerKey]int, len(conns))
	for _, conn := range conns {
		name := localized(conn.Name)
		if nameCounts[name] <= 1 {
			continue
		}
		peerTotals[peerKey{name: name, id: peerIdentity(conn)}]++
	}
	peerSeen := make(map[peerKey]int, len(conns))
	result := make(map[string]aiDisambigInfo, len(conns))
	for _, conn := range conns {
		name := localized(conn.Name)
		if nameCounts[name] <= 1 {
			continue
		}
		ident := peerIdentity(conn)
		key := peerKey{name: name, id: ident}
		peerSeen[key]++
		if peerTotals[key] > 1 {
			result[conn.ID] = aiDisambigInfo{
				text: fmt.Sprintf(localized("Connection %d"), peerSeen[key]),
				mono: false,
			}
		} else if ident != "" {
			result[conn.ID] = aiDisambigInfo{
				text: ident,
				mono: true,
			}
		} else {
			result[conn.ID] = aiDisambigInfo{
				text: localized(aiConnectionBilling(conn)),
				mono: false,
			}
		}
	}
	return result
}

func aiConnectionAccessName(conn aiConnection, disambig aiDisambigInfo) string {
	name := localized(conn.Name)
	if disambig.text != "" {
		return name + " · " + disambig.text
	}
	return name
}

func aiSavedSectionHeader(c *ui.Context, title, meta string) {
	p := snipTickPalette(c)
	ui.Row(c).MinHeight(20).Padding(0, 4).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).Grow(1).MinWidth(0).FontSize(dsTypeSection).FontWeight(600).
			TextColor(p.textTertiary).SingleLine().Shrink(1)
		if meta != "" {
			ui.Text(c, meta).FontSize(dsTypeCaption).FontFeatures("tnum").
				TextColor(p.textTertiary).SingleLine().Shrink(0)
		}
	})
}

func aiDrawerTransition(reduceMotion bool) ui.ElementTransition {
	tr := dsDisclosureTransition(reduceMotion)
	tr.Position = false
	tr.Enter.Collapse = !reduceMotion
	return tr
}

func aiDisambigBadge(c *ui.Context, disambig aiDisambigInfo, tooltip string, narrow bool) {
	if disambig.text == "" {
		return
	}
	p := snipTickPalette(c)
	maxW := float32(132)
	if narrow {
		maxW = 82
	}
	ui.Row(c).Height(18).Padding(0, 5).Radius(4).AlignItems(ui.Center).
		Background(p.surfaceMeta).Shrink(1).MinWidth(0).MaxWidth(maxW).Children(func() {
		txt := ui.Text(c, disambig.text).FontSize(10.5).TextColor(p.textTertiary).
			SingleLine().TruncateMiddle().MinWidth(0).Shrink(1).Tooltip(tooltip)
		if disambig.mono {
			txt.Font(dsFontMono)
		}
	})
}

func aiCurrentStatusPill(c *ui.Context, text string, tone dsTone, probing, ready, narrow bool) ui.Element {
	p := snipTickPalette(c)
	fg, bg, border := p.toneColors(tone)
	if c.Preferences().HighContrast {
		border = fg
	}
	padX := float32(8)
	if narrow {
		padX = 7
	}
	return ui.Row(c).Height(dsStatusPillHeight).Shrink(0).Padding(0, padX).Gap(5).Radius(dsRadiusPill).
		Role(ui.RoleStatus).AlignItems(ui.Center).Justify(ui.Center).Background(bg).Border(1, border).
		Children(func() {
			switch {
			case probing:
				aiProgressIndicator(c)
			case ready:
				ui.Icon(c, iconCheck).Size(11, 11).TextColor(fg).AccessHidden(true)
			default:
				aiDot(c, fg)
			}
			ui.Text(c, text).FontSize(dsTypeBadge).FontWeight(550).TextColor(fg).SingleLine()
		})
}

func aiCompactWarningButton(c *ui.Context, text, accessLabel string, onClick func()) ui.Element {
	p := snipTickPalette(c)
	btn := ui.ButtonBase(c).Role(ui.RoleButton).Label(accessLabel).
		Height(dsCompactControlHeight).Padding(0, 9).Radius(6).Shrink(0).
		Center().Cursor(ui.CursorPointer).Transition(dsColorTransition(dsDurMicro)).OnClick(onClick)
	bg := p.warningSoft
	border := p.warningBorder
	if c.Preferences().HighContrast {
		border = p.warning
	}
	switch {
	case btn.Pressed():
		bg = p.warningSoft.Mix(p.warning, 0.16)
	case btn.Hovered():
		bg = p.warningSoft.Mix(p.warning, 0.08)
	}
	return btn.Background(bg).Border(1, border).Children(func() {
		ui.Text(c, text).FontSize(11.5).FontWeight(550).TextColor(p.warning).SingleLine()
	})
}

func aiMiniButton(c *ui.Context, text string) ui.Element {
	return ui.Button(c, text).Height(24).Padding(0, 8).Radius(6).
		FontSize(11).FontWeight(500).Shrink(0).Transition(dsColorTransition(dsDurMicro))
}

func aiDangerMiniButton(c *ui.Context, text, accessLabel string, onClick func()) ui.Element {
	p := snipTickPalette(c)
	btn := ui.ButtonBase(c).Role(ui.RoleButton).Label(accessLabel).
		Height(24).Padding(0, 8).Radius(6).Shrink(0).
		Center().Cursor(ui.CursorPointer).Transition(dsColorTransition(dsDurMicro)).OnClick(onClick)
	bg := ui.Transparent
	switch {
	case btn.Pressed():
		bg = p.dangerSoft.Mix(p.danger, 0.14)
	case btn.Hovered():
		bg = p.dangerSoft
	}
	return btn.Background(bg).Children(func() {
		ui.Text(c, text).FontSize(11).FontWeight(500).TextColor(p.danger).SingleLine()
	})
}

func (a *snipTick) toggleAIConnectionDetails(id string) {
	if a.ai.expandedID == id {
		a.ai.expandedID = ""
		if a.ai.editID == id {
			a.ai.closeForm()
		}
		if a.ai.manualID == id {
			a.ai.manualID, a.ai.manualModel = "", ""
		}
		return
	}
	a.ai.expandedID = id
}

func (a *snipTick) aiSavedConnectionsView(c *ui.Context) {
	p := snipTickPalette(c)
	winW, _ := c.Size()
	narrow := winW > 0 && winW <= 520
	saved := len(a.prefs.AIConnections)
	disambigs := aiConnectionDisambiguators(a.prefs.AIConnections)
	activeConn, hasActive := a.aiConnection(a.prefs.ActiveAIConnection)

	var others []aiConnection
	for _, conn := range a.prefs.AIConnections {
		if hasActive && conn.ID == activeConn.ID {
			continue
		}
		others = append(others, conn)
	}

	// Section 1: Pinned Current Connection (or No-Active prompt banner).
	ui.Column(c.Key("saved-current")).Gap(6).Children(func() {
		aiSavedSectionHeader(c, localized("Current Connection"), fmt.Sprintf(localized("%d connections"), saved))
		if hasActive {
			a.aiCurrentConnectionCard(c.Key("current"), activeConn, disambigs[activeConn.ID], narrow)
		} else {
			border := p.warningBorder
			if c.Preferences().HighContrast {
				border = p.warning
			}
			msg := localized("Verify a connection below to use it.")
			if slices.ContainsFunc(a.prefs.AIConnections, aiConnection.verified) {
				msg = localized("Choose a verified connection below.")
			}
			ui.Row(c.Key("no-active")).Padding(9, 12).Gap(8).Radius(dsRadiusMD).
				AlignItems(ui.Center).Background(p.warningSoft).Border(1, border).Children(func() {
				ui.Icon(c, iconAlert).Size(15, 15).Shrink(0).TextColor(p.warning).AccessHidden(true)
				ui.Text(c, msg).Role(ui.RoleStatus).Grow(1).MinWidth(0).
					FontSize(dsTypeMeta).FontWeight(500).TextColor(p.warning).Wrap()
			})
		}
	})

	// Section 2: Lightweight list of other saved connections.
	if len(others) > 0 {
		othersTitle := localized("Available Connections")
		if hasActive {
			othersTitle = localized("Other Connections")
		}
		ui.Column(c.Key("saved-others")).Gap(6).Children(func() {
			aiSavedSectionHeader(c, othersTitle, localized("Click for details"))
			ui.Column(c).Radius(dsRadiusMD).Background(p.surfaceCard).Border(1, p.hairline).Clip().Children(func() {
				for i, conn := range others {
					if i > 0 {
						ui.Divider(c).Margin(0, 12).Background(settingsHairline(c))
					}
					a.aiOtherConnectionRow(c.Key(conn.ID), conn, disambigs[conn.ID], narrow)
				}
			})
		})
	}
}

func (a *snipTick) aiCurrentConnectionCard(c *ui.Context, conn aiConnection, disambig aiDisambigInfo, narrow bool) {
	p := snipTickPalette(c)
	probing := a.ai.jobs[conn.ID] != nil
	ready := conn.verified()
	rec := a.aiConnectionRecoverySpec(conn)
	detail := aiConnectionSummaryDetail(conn)
	accessName := aiConnectionAccessName(conn, disambig)
	billing := aiConnectionBilling(conn)

	cardBorder := p.accentBorder
	if !probing && !ready {
		cardBorder = p.warningBorder
		if c.Preferences().HighContrast {
			cardBorder = p.warning
		}
	} else if c.Preferences().HighContrast {
		cardBorder = p.accent
	}

	topPadY, topPadX, topPadB, topGap, railGap := float32(12), float32(14), float32(10), float32(10), float32(5)
	specPadY, specPadX, specPadB := float32(9), float32(14), float32(11)
	if narrow {
		topPadY, topPadX, topPadB, topGap, railGap = 11, 12, 9, 8, 4
		specPadY, specPadX, specPadB = 8, 12, 10
	}

	ui.Column(c).Radius(dsRadiusMD).Background(p.surfaceCard).Border(1, cardBorder).Clip().
		Transition(dsColorTransition(dsDurFast)).Children(func() {
		// Top Band: Provider icon + identity + status pill & overflow menu.
		ui.Row(c).Padding(topPadY, topPadX, topPadB, topPadX).Gap(topGap).MinWidth(0).AlignItems(ui.Center).Children(func() {
			dsProviderIcon(c, aiConnectionLogo(conn), 28, 18)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, localized(conn.Name)).FontSize(dsTypeLabel).FontWeight(600).
						TextColor(p.textPrimary).SingleLine().Shrink(1).MinWidth(0).Tooltip(localized(conn.Name))
					aiDisambigBadge(c, disambig, detail, narrow)
				})
				ui.Text(c, detail).Font(dsFontMono).FontSize(dsTypeMeta).TextColor(p.textSecondary).
					SingleLine().TruncateMiddle().MinWidth(0).Tooltip(detail)
			})
			ui.Row(c).Gap(railGap).AlignItems(ui.Center).Shrink(0).Children(func() {
				pillLabel, pillTone := "Current", dsToneAccent
				switch {
				case probing:
					pillLabel = "Current · Verifying"
				case !ready:
					pillLabel, pillTone = "Current · Action needed", dsToneWarning
				}
				aiCurrentStatusPill(c, localized(pillLabel), pillTone, probing, ready, narrow)
				a.aiConnectionMenu(c, conn, probing, true, accessName)
			})
		})

		// Inline status / recovery strip when verifying or non-ready (never false ready).
		if probing {
			ui.Row(c.Key("active-verifying")).Padding(9, topPadX).GapX(8).GapY(6).
				AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().
				Background(p.accentSoft).BorderWidth(1, 0, 0, 0).BorderColor(p.hairline).Children(func() {
				ui.Row(c).Grow(1).MinWidth(140).Gap(6).AlignItems(ui.Center).Children(func() {
					aiProgressIndicator(c)
					ui.Text(c, localized("Verifying with a test image…")).Role(ui.RoleStatus).
						Grow(1).MinWidth(0).FontSize(dsTypeMeta).FontWeight(550).TextColor(p.accent).Wrap()
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					dsCompactButton(c, localized("Cancel Verification")).
						Label(localized("Cancel Verification") + " " + accessName).
						OnClick(func() { a.cancelAIProbe(conn.ID) })
				})
			})
		} else if !ready {
			showPrimaryRecovery := !(conn.CheckIssue == aiCheckModelID && a.ai.manualID == conn.ID)
			showVisionManual := conn.CheckIssue == aiCheckVision && a.ai.manualID != conn.ID
			ui.Row(c.Key("active-recovery")).Padding(9, topPadX).GapX(8).GapY(6).
				AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().
				Background(p.warningSoft).BorderWidth(1, 0, 0, 0).BorderColor(p.hairline).Children(func() {
				ui.Row(c).Grow(1).MinWidth(140).Gap(6).AlignItems(ui.Center).Children(func() {
					aiDot(c, p.warning)
					ui.Text(c, localized(rec.status)).Role(ui.RoleStatus).
						Grow(1).MinWidth(0).FontSize(dsTypeMeta).FontWeight(550).TextColor(p.warning).Wrap()
				})
				if showPrimaryRecovery || showVisionManual {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
						if showPrimaryRecovery {
							dsCompactButton(c, localized(rec.actionLabel)).
								Label(localized(rec.actionLabel)).
								OnClick(rec.action)
						}
						if showVisionManual {
							dsCompactButton(c, localized("Specify Model")).
								OnClick(func() { a.openAIModelForm(conn) })
						}
					})
				}
			})
		}

		specs := ui.Grid(c).Padding(specPadY, specPadX, specPadB, specPadX).GapX(12).
			ColumnTracks(ui.Fr(1), ui.FitContent()).
			Background(p.surfaceRecessed).BorderWidth(1, 0, 0, 0).BorderColor(p.hairline)
		specs.Children(func() {
			ui.Column(c).MinWidth(0).MaxWidth(300).Gap(2).Children(func() {
				ui.Text(c, localized("Current Model")).FontSize(10.5).TextColor(p.textTertiary).SingleLine()
				if ready || conn.CheckIssue == aiCheckVision {
					a.aiModelSelect(c.Key(conn.ID), conn, "Current Model")
				} else {
					ui.Text(c, localized("Unavailable")).FontSize(dsTypeMeta).FontWeight(500).
						TextColor(p.textTertiary).SingleLine()
				}
			})
			ui.Column(c).MinWidth(0).Gap(2).AlignItems(ui.Start).Children(func() {
				ui.Text(c, localized("Billing")).FontSize(10.5).TextColor(p.textTertiary).SingleLine()
				dsMetaTag(c, localized(billing), conn.Protocol == aiCodex)
			})
		})

		// Inline manual-model or credential-replacement form inside the current card.
		if (a.ai.manualID == conn.ID && !probing) || a.ai.editID == conn.ID {
			ui.Column(c.Key("current-form-"+conn.ID)).Padding(10, 12).Gap(8).
				BorderWidth(1, 0, 0, 0).BorderColor(p.hairline).
				Transition(aiDrawerTransition(c.Preferences().ReduceMotion)).Children(func() {
				a.aiConnectionInlineForms(c, conn, probing)
			})
		}
	})
}

func (a *snipTick) aiOtherConnectionRow(c *ui.Context, conn aiConnection, disambig aiDisambigInfo, narrow bool) {
	p := snipTickPalette(c)
	probing := a.ai.jobs[conn.ID] != nil
	ready := conn.verified()
	rec := a.aiConnectionRecoverySpec(conn)
	formOpen := (a.ai.manualID == conn.ID && !probing) || a.ai.editID == conn.ID
	expanded := a.ai.expandedID == conn.ID || formOpen
	accessName := aiConnectionAccessName(conn, disambig)
	detail := aiConnectionSummaryDetail(conn)
	safeAddr := aiConnectionSafeAddress(conn)
	billing := aiConnectionBilling(conn)

	rowPadX, rowGap := float32(14), float32(9)
	drawerLeft := float32(47)
	if narrow {
		rowPadX, rowGap = 12, 7
		drawerLeft = 12
	}

	ui.Column(c).Children(func() {
		// Lightweight single-line-action row with explicit inspect vs activate separation.
		row := ui.Row(c).MinHeight(46).Padding(9, rowPadX).Gap(rowGap).MinWidth(0).AlignItems(ui.Center).
			Transition(dsColorTransition(dsDurMicro))
		rowBg := ui.Transparent
		if row.Hovered() {
			rowBg = p.surfaceMeta.Alpha(0.55)
		}
		row.Background(rowBg).Children(func() {
			// Left interactive area toggles disclosure details ONLY — never activates!
			mainBtn := ui.ButtonBase(c.Key("toggle-row")).Role(ui.RoleButton).
				Label(localized("Inspect Details") + " " + accessName).
				Tooltip(localized("View connection details")).
				Expanded(expanded).Grow(1).MinWidth(0).Gap(rowGap).Radius(6).
				Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				OnClick(func() { a.toggleAIConnectionDetails(conn.ID) })
			if a.ai.consumeFocus("row", conn.ID) {
				mainBtn.Focus(ui.FocusOptions{PreventScroll: true})
			}
			mainBtn.Children(func() {
				dsProviderIcon(c, aiConnectionLogo(conn), 24, 15).Radius(6)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, localized(conn.Name)).FontSize(12.5).FontWeight(600).
							TextColor(p.textPrimary).SingleLine().Shrink(1).MinWidth(0).Tooltip(localized(conn.Name))
						aiDisambigBadge(c, disambig, detail, narrow)
					})
					// Line 2: one meaningful status or model.
					switch {
					case probing:
						ui.Row(c).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
							aiProgressIndicator(c)
							ui.Text(c, localized("Verifying…")).Role(ui.RoleStatus).
								FontSize(11).FontWeight(500).TextColor(p.accent).
								SingleLine().MinWidth(0).Shrink(1)
						})
					case ready:
						modelDisplay := aiConnectionModelDisplay(conn)
						ui.Row(c).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
							aiDot(c, p.success)
							ui.Text(c, modelDisplay).Font(dsFontMono).FontSize(11).
								TextColor(p.textSecondary).SingleLine().MinWidth(0).Shrink(1).Tooltip(modelDisplay)
						})
					default:
						ui.Row(c).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
							aiDot(c, p.warning)
							ui.Text(c, localized(rec.shortStatus)).Role(ui.RoleStatus).
								FontSize(11).FontWeight(500).TextColor(p.warning).
								SingleLine().MinWidth(0).Shrink(1).Tooltip(localized(rec.status))
						})
					}
				})
			})

			// Fixed trailing controls: contextual primary action + disclosure chevron + overflow menu.
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				switch {
				case probing:
					dsCompactButton(c, localized("Cancel")).
						Label(localized("Cancel Verification") + " " + accessName).
						OnClick(func() { a.cancelAIProbe(conn.ID) })
				case ready:
					dsCompactButton(c, localized("Set as Current")).
						Label(localized("Set as Current") + " " + accessName).
						OnClick(func() { a.selectAIConnection(conn.ID) })
				default:
					aiCompactWarningButton(c, localized(rec.actionLabel), localized(rec.actionLabel)+" "+accessName, rec.action)
				}

				chevLabel := localized("Expand Details") + " " + accessName
				chevTip := localized("View details")
				chevTarget := float32(0)
				if expanded {
					chevLabel = localized("Collapse Details") + " " + accessName
					chevTip = localized("Collapse details")
					chevTarget = 180
				}
				chevBtn := dsGhostButton(c.Key("chev-toggle"), 24, 0).Size(24, 24).
					Role(ui.RoleButton).Label(chevLabel).Tooltip(chevTip).Expanded(expanded).
					OnClick(func() { a.toggleAIConnectionDetails(conn.ID) })
				chevDeg := chevTarget
				if !c.Preferences().ReduceMotion {
					chevDeg = chevBtn.AnimateTo("chev", chevTarget, ui.Animation{Duration: dsDurFast, Ease: dsEaseOut})
				}
				chevBtn.Children(func() {
					ui.Icon(c, dsIconChevron).Size(12, 12).TextColor(p.textTertiary).Rotate(chevDeg).AccessHidden(true)
				})

				a.aiConnectionMenu(c, conn, probing, false, accessName)
			})
		})

		// Disclosure drawer: full safe metadata + contextual verify/edit/remove + inline forms.
		if expanded {
			ui.Column(c.Key("drawer-"+conn.ID)).Padding(0, rowPadX, 10, drawerLeft).Gap(8).
				Transition(aiDrawerTransition(c.Preferences().ReduceMotion)).Children(func() {
				ui.Column(c).Padding(13, 16).Gap(13).Radius(8).
					Background(p.surfaceRecessed).Border(1, p.hairline).Children(func() {
					ui.Grid(c).ColumnTracks(ui.FitContent(), ui.Fr(1)).GapX(12).GapY(10).
						AlignItems(ui.Center).Children(func() {
						// Row 1: Billing
						ui.Text(c, localized("Billing")).FontSize(dsTypeMeta).TextColor(p.textTertiary).SingleLine()
						ui.Row(c).MinWidth(0).AlignItems(ui.Center).Children(func() {
							dsMetaTag(c, localized(billing), conn.Protocol == aiCodex)
						})

						// Row 2: Safe Account or Endpoint
						addrLabel := localized("API Endpoint")
						if conn.Protocol == aiCodex {
							addrLabel = localized("Subscription Account")
						}
						ui.Text(c, addrLabel).FontSize(dsTypeMeta).TextColor(p.textTertiary).SingleLine()
						ui.Text(c, safeAddr).Font(dsFontMono).FontSize(dsTypeMeta).
							TextColor(p.textPrimary).MinWidth(0).Wrap().Tooltip(safeAddr)

						ui.Text(c, localized("Model")).FontSize(dsTypeMeta).TextColor(p.textTertiary).SingleLine()
						ui.Column(c).MinWidth(0).Gap(3).Children(func() {
							if ready || conn.CheckIssue == aiCheckVision {
								a.aiModelSelect(c.Key("model-select"), conn, "Model")
							}
							if probing {
								ui.Text(c, localized("Verifying with a test image…")).Role(ui.RoleStatus).
									FontSize(dsTypeMeta).TextColor(p.accent).MinWidth(0).Wrap()
							} else if !ready {
								ui.Text(c, localized(rec.status)).Role(ui.RoleStatus).
									FontSize(dsTypeMeta).TextColor(p.warning).MinWidth(0).Wrap()
							}
						})
					})

					// Contextual footer actions: Verify / Edit / Specify Model + Remove.
					ui.Row(c).Padding(10, 0, 0, 0).GapX(6).GapY(6).AlignItems(ui.Center).
						Justify(ui.SpaceBetween).Wrap().
						BorderWidth(1, 0, 0, 0).BorderColor(p.hairline).Children(func() {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Wrap().Children(func() {
							if !probing {
								if !ready || conn.automaticSelection().ID == "" {
									aiMiniButton(c, localized("Verify With Automatic Model")).
										OnClick(func() { a.reselectAIModel(conn) })
								}
								if conn.Protocol == aiCodex {
									aiMiniButton(c, localized("Sign In Again")).
										OnClick(func() { a.reauthorizeCodex(conn) })
								} else {
									editLabel := localized("Replace API Key")
									if _, ok := presetForConnection(conn); !ok {
										editLabel = localized("Replace API Key or Address")
									}
									aiMiniButton(c, editLabel).OnClick(func() { a.editAIKey(conn) })
									aiMiniButton(c, localized("Specify Model")).
										OnClick(func() { a.openAIModelForm(conn) })
								}
							}
						})
						aiDangerMiniButton(c, localized("Remove"), localized("Remove Connection")+" "+accessName, func() {
							a.removeAIConnection(conn)
						})
					})
				})

				a.aiConnectionInlineForms(c, conn, probing)
			})
		}
	})
}

func (a *snipTick) aiConnectionInlineForms(c *ui.Context, conn aiConnection, probing bool) {
	p := snipTickPalette(c)
	if a.ai.manualID == conn.ID && !probing {
		ui.Column(c.Key("manual-"+conn.ID)).Padding(10, 12).Gap(7).Radius(8).
			Background(p.surfaceRecessed).Border(1, p.hairline).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, localized("Specify Model")).Grow(1).MinWidth(0).FontSize(12).FontWeight(600).
					TextColor(p.textPrimary).SingleLine()
				aiInlineCancelButton(c, func() {
					targetID := conn.ID
					a.ai.manualID, a.ai.manualModel = "", ""
					a.requestConnectionFocus(targetID)
				})
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				apply := func() {
					if modelID := strings.TrimSpace(a.ai.manualModel); modelID != "" {
						a.selectAIModel(conn.ID, aiModel{ID: modelID})
					}
				}
				input := dsTextInput(c, &a.ai.manualModel, true, false).Label(localized("Model ID")).
					Grow(1).MinWidth(0).Placeholder(localized("Model ID")).OnSubmit(apply)
				if a.ai.focusForm {
					input.ScrollIntoView().Focus(ui.FocusOptions{PreventScroll: true})
					a.ai.focusForm = false
				}
				action := "Verify Connection"
				if conn.verified() {
					action = "Use Model"
				}
				dsPrimaryButton(c, localized(action)).
					Disabled(strings.TrimSpace(a.ai.manualModel) == "").OnClick(apply)
			})
		})
	}
	if a.ai.editID == conn.ID {
		if preset, ok := aiPresetForForm(a.ai.preset); ok {
			title := localized("Replace API Key")
			if _, ok := presetForConnection(conn); !ok {
				title = localized("Replace API Key or Address")
			}
			ui.Column(c.Key("edit-well-"+conn.ID)).Padding(11, 12).Gap(8).Radius(8).
				Background(p.surfaceRecessed).Border(1, p.hairline).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).Grow(1).MinWidth(0).FontSize(12).FontWeight(600).
						TextColor(p.textPrimary).SingleLine()
					aiInlineCancelButton(c, func() {
						targetID := conn.ID
						a.ai.closeForm()
						a.requestConnectionFocus(targetID)
					})
				})
				a.aiKeyForm(c.Key("edit"), preset, true)
			})
		}
	}
}

type aiRecoverySpec struct {
	status      string
	shortStatus string
	actionLabel string
	action      func()
}

func (a *snipTick) aiConnectionRecoverySpec(conn aiConnection) aiRecoverySpec {
	spec := aiRecoverySpec{
		status:      "Needs verification",
		shortStatus: "Needs verification",
		actionLabel: "Continue Verification",
		action:      func() { a.startAIProbe(conn) },
	}
	switch conn.CheckIssue {
	case aiCheckCancelled:
		spec.status = "Authorized · Verification canceled"
		spec.shortStatus = "Verification canceled"
	case aiCheckAuth:
		spec.status = "API key unavailable"
		spec.shortStatus = "Key unavailable"
		spec.actionLabel = "Replace API Key"
		spec.action = func() { a.editAIKey(conn) }
		if conn.Protocol == aiCodex {
			spec.status = "Codex authorization needs attention."
			spec.shortStatus = "Authorization needed"
			spec.actionLabel = "Sign In Again"
			spec.action = func() { a.reauthorizeCodex(conn) }
		}
	case aiCheckModelID:
		spec.status = "Model ID needed"
		spec.shortStatus = "Model needed"
		spec.actionLabel = "Specify Model"
		spec.action = func() { a.openAIModelForm(conn) }
	case aiCheckVision:
		spec.status = "No model passed the image check"
		spec.shortStatus = "Image check failed"
		spec.actionLabel = "Retry"
		spec.action = func() { a.reselectAIModel(conn) }
	case aiCheckCredit:
		spec.status = "Usage limit reached"
		spec.shortStatus = "Limit reached"
		spec.actionLabel = "Retry"
	case aiCheckConnect:
		spec.status = "Connection failed"
		spec.shortStatus = "Connect failed"
		spec.actionLabel = "Retry"
	}
	return spec
}

func (a *snipTick) openAIModelForm(conn aiConnection) {
	a.ai.closeForm()
	a.ai.manualID, a.ai.manualModel = conn.ID, conn.ManualModel
	if conn.ID != a.prefs.ActiveAIConnection {
		a.ai.expandedID = conn.ID
	}
	a.ai.focusForm = true
}

func (a *snipTick) reauthorizeCodex(conn aiConnection) {
	a.ai.closeForm()
	a.ai.adding = true
	a.startCodexAccountJob(true, conn.ID)
}

func (a *snipTick) reselectAIModel(conn aiConnection) {
	conn.ManualModel = ""
	a.startAIProbe(conn)
}

func (a *snipTick) aiConnectionMenu(c *ui.Context, conn aiConnection, probing, active bool, accessName string) {
	p := snipTickPalette(c)
	btn := dsGhostButton(c.Key("menu"), dsCompactControlHeight, 0).Size(dsCompactControlHeight, dsCompactControlHeight).
		Role(ui.RoleMenuButton).
		Label(localized("Connection Actions") + " " + accessName).
		Tooltip(localized("Connection Actions")).
		Menu(func(menu *ui.Menu) {
			hasTop := false
			if !active && conn.verified() && !probing {
				hasTop = true
				if menu.Item(localized("Set as Current")).Chosen() {
					a.selectAIConnection(conn.ID)
				}
			}
			if probing {
				hasTop = true
				if menu.Item(localized("Cancel Verification")).Chosen() {
					a.cancelAIProbe(conn.ID)
				}
			} else {
				hasTop = true
				if !conn.verified() || conn.automaticSelection().ID == "" {
					if menu.Item(localized("Verify With Automatic Model")).Chosen() {
						a.reselectAIModel(conn)
					}
				}
				if conn.Protocol == aiCodex {
					if menu.Item(localized("Sign In Again")).Chosen() {
						a.reauthorizeCodex(conn)
					}
					if menu.Item(localized("Sign In With Another Account…")).Chosen() {
						a.ai.closeForm()
						a.ai.adding = true
						a.startCodexAccountJob(true, "")
					}
				} else {
					if menu.Item(localized("Specify Model…")).Chosen() {
						a.openAIModelForm(conn)
					}
					label := "Replace API Key…"
					if _, ok := presetForConnection(conn); !ok {
						label = "Replace API Key or Address…"
					}
					if menu.Item(localized(label)).Chosen() {
						a.editAIKey(conn)
					}
				}
			}
			if hasTop {
				menu.Separator()
			}
			if menu.Item(localized("Remove Connection")).Chosen() {
				a.removeAIConnection(conn)
			}
		})
	if active && a.ai.consumeFocus("current-menu", conn.ID) {
		btn.Focus(ui.FocusOptions{PreventScroll: true})
	}
	btn.Children(func() {
		ui.Icon(c, dsIconMore).Size(14, 14).TextColor(p.textTertiary)
	})
}
