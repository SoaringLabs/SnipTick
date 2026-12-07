//go:build darwin && !ios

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
	cancel context.CancelFunc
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
	jobs                  map[string]*aiJob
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
			conn.Model, conn.Effort, conn.CheckIssue = "", "", aiCheckAuth
			a.storeAISettings(a.preferencesWithAIConnection(conn))
			a.ai.codexSignInError = "Sign in with this connection’s Codex account."
			return
		}
		a.ai.adding, a.ai.authOpen = false, false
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
		a.startAIProbe(existing)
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
	conn.Model, conn.Effort, conn.CheckIssue = "", "", ""
	if conn != saved && !a.storeAISettings(a.preferencesWithAIConnection(conn)) {
		return
	}
	a.forgetAIJob(conn.ID)
	if a.ai.jobs == nil {
		a.ai.jobs = make(map[string]*aiJob)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	job := &aiJob{cancel: cancel}
	a.ai.jobs[conn.ID] = job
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
		conn.CheckIssue = aiCheckFailure(err)
	} else {
		conn.Model, conn.Effort = model.ID, model.Effort
	}
	prefs := a.preferencesWithAIConnection(conn)
	if conn.verified() && prefs.ActiveAIConnection == "" && !prefs.AISelectionRequired {
		prefs.ActiveAIConnection = conn.ID
	}
	if !a.storeAISettings(prefs) {
		return
	}
	if conn.CheckIssue == aiCheckModelID && a.ai.manualID == "" && a.ai.preset == "" && a.ai.editID == "" {
		a.ai.manualID = id
		a.ai.manualModel = conn.ManualModel
	}
}

func (a *snipTick) cancelAIProbe(id string) {
	if a.ai.jobs[id] == nil {
		return
	}
	a.forgetAIJob(id)
	if conn, ok := a.aiConnection(id); ok {
		conn.CheckIssue = aiCheckCancelled
		a.storeAISettings(a.preferencesWithAIConnection(conn))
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
	a.storeAISettings(prefs)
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

// currentAIAnalyzer snapshots the user-selected connection on the main thread.
// The returned function performs a single request and can run off the UI thread.
func (a *snipTick) currentAIAnalyzer() (func(context.Context, []byte) (aiDetection, error), bool) {
	conn, ok := a.aiConnection(a.prefs.ActiveAIConnection)
	if !ok || !conn.verified() || a.ai.jobs[conn.ID] != nil {
		return nil, false
	}
	return func(ctx context.Context, png []byte) (aiDetection, error) {
		backend, err := aiBackendFor(conn)
		if err != nil {
			return aiDetection{}, err
		}
		detection, _, err := backend.detect(ctx, aiModel{ID: conn.Model, Effort: conn.Effort}, png)
		return detection, err
	}, true
}

func (a *snipTick) aiSettingsView(c *ui.Context) {
	t := c.Theme()
	detected := a.availableAISubscriptions()
	saved := len(a.prefs.AIConnections)
	showCodexSetup := !slices.ContainsFunc(a.prefs.AIConnections, func(conn aiConnection) bool { return conn.Protocol == aiCodex })
	showSubscriptions := showCodexSetup || len(detected) > 0 || a.ai.authOpen
	showCatalog := saved == 0 || a.ai.adding
	if a.ai.editID != "" || a.ai.manualID != "" || a.ai.preset != "" || a.ai.authOpen || (saved > 0 && a.ai.adding) {
		c.OnWindowShortcut(0, ui.KeyEscape, a.dismissAISubview)
	}

	if saved > 0 {
		aiSettingsGroup(c.Key("saved"), "Saved Connections", false, func() {
			ui.Text(c, fmt.Sprintf(localized("%d connections"), saved)).FontSize(11).TextColor(t.TextMuted)
		}, func() {
			for i, conn := range a.prefs.AIConnections {
				if i > 0 {
					ui.Divider(c).Background(settingsHairline(c))
				}
				a.aiConnectionRow(c.Key(conn.ID), conn)
			}
		})
		if a.prefs.ActiveAIConnection == "" && slices.ContainsFunc(a.prefs.AIConnections, aiConnection.verified) {
			ui.Text(c, localized("Choose a ready connection to use for analysis.")).Role(ui.RoleStatus).
				FontSize(11).TextColor(t.TextMuted).Wrap()
		}
	}
	if showCatalog {
		if showSubscriptions {
			a.aiSubscriptionView(c, detected, saved > 0, showCodexSetup)
		}
		a.aiAPIKeyView(c, saved > 0, !showSubscriptions)
	} else {
		hint := localized("Bring Your Own API Key")
		switch {
		case len(detected) > 0:
			hint = fmt.Sprintf(localized("Detected local sign-ins (%d)"), len(detected))
		case showCodexSetup:
			hint = localized("Existing subscription or API Key")
		}
		ui.ButtonBase(c.Key("add")).Role(ui.RoleButton).Label(localized("Add Another Connection")).
			Height(36).Padding(0, 11).Gap(8).Radius(9).FillWidth().MinWidth(0).
			Justify(ui.Start).Border(1, t.Border).BorderStyle(ui.BorderDashed).Background(t.Surface).
			Expanded(false).OnClick(a.toggleAICatalog).Children(func() {
			ui.Text(c, "+ "+localized("Add Another Connection")).Grow(1).MinWidth(0).
				FontSize(12.5).FontWeight(500).SingleLine()
			ui.Text(c, hint).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1)
		})
	}
	if a.ai.notice != "" {
		ui.Text(c, localized(a.ai.notice)).Role(ui.RoleStatus).FontSize(12).TextColor(t.Danger).Wrap()
	}
}

func (a *snipTick) toggleAICatalog() {
	// The add and replace forms share a draft, so only one is open at a time.
	a.ai.closeForm()
	a.ai.adding = !a.ai.adding
	if a.ai.adding && a.settings != nil {
		a.findCodexAccount()
	}
}

func (a *snipTick) dismissAISubview() {
	switch {
	case a.ai.editID != "" || a.ai.preset != "":
		a.ai.closeForm()
	case a.ai.manualID != "":
		a.ai.manualID, a.ai.manualModel = "", ""
	case a.ai.authOpen:
		a.ai.cancelCodexJob()
		a.ai.authOpen = false
		a.ai.codexSignInError = ""
	default:
		a.ai.adding = false
	}
}

func (a *snipTick) aiSubscriptionView(c *ui.Context, detected []detectedAISubscription, saved, showCodexSetup bool) {
	t := c.Theme()
	codexDetected := slices.ContainsFunc(detected, func(sub detectedAISubscription) bool { return sub.protocol == aiCodex })
	authorizing := a.ai.browserAuthPending()
	title := "Existing Subscription"
	if saved {
		title = "Add Connection · Existing Subscription"
	}
	aiSettingsGroup(c.Key("subscription"), title, len(detected) > 0, func() {
		aiBadge(c, localized("Subscription"), t.Accent)
		if saved {
			ui.Link(c, localized("Collapse"), "").OnClick(a.toggleAICatalog)
		}
	}, func() {
		if len(detected) > 0 {
			ui.Text(c, fmt.Sprintf(localized("Detected local sign-ins (%d)"), len(detected))).
				FontSize(11).TextColor(t.TextMuted).Padding(7, 0, 1)
		}
		for i, sub := range detected {
			if i > 0 {
				ui.Divider(c).Background(settingsHairline(c))
			}
			ui.Row(c.Key(sub)).MinHeight(48).Gap(8).AlignItems(ui.Center).Children(func() {
				aiProviderIcon(c, sub.logo)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Text(c, sub.name).FontSize(13).FontWeight(600).SingleLine().Shrink(1)
						aiBadge(c, localized("Detected"), t.Accent)
					})
					ui.Text(c, maskedAIAccount(sub.account)).FontSize(11).TextColor(t.TextMuted).SingleLine().TruncateMiddle()
				})
				if sub.protocol == aiCodex && authorizing {
					return
				}
				aiPrimaryButton(c, "Use This Login").
					Label(localized("Use This Login") + " " + sub.name + " " + maskedAIAccount(sub.account)).
					OnClick(func() { a.connectAISubscription(sub) })
				if sub.protocol == aiCodex {
					ui.ButtonBase(c).Size(24, 26).Radius(5).Role(ui.RoleMenuButton).
						Label(localized("Connection Actions") + " " + sub.name).
						Menu(func(menu *ui.Menu) {
							if menu.Item(localized("Sign In With Another Account…")).Chosen() {
								a.startCodexAccountJob(true, "")
							}
						}).Children(func() {
						ui.Text(c, "⋯").FontSize(14).TextColor(t.TextMuted).SingleLine()
					})
				}
			})
		}

		missingCodex := errors.Is(a.ai.codexError, errAICodexMissing)
		if showCodexSetup && !codexDetected {
			if len(detected) > 0 {
				ui.Divider(c).Background(settingsHairline(c))
			}
			ui.Row(c.Key("codex-sign-in")).MinHeight(48).Gap(8).AlignItems(ui.Center).Children(func() {
				aiProviderIcon(c, "codex")
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, "Codex").FontSize(13).FontWeight(500).SingleLine()
					ui.Text(c, localized("Sign in through the local Codex client")).FontSize(11).
						TextColor(t.TextMuted).SingleLine()
				})
				switch {
				case authorizing:
					return
				case missingCodex:
					aiButton(c, "Get Codex ↗").Expanded(a.ai.authOpen).OnClick(func() { a.ai.authOpen = !a.ai.authOpen })
				default:
					aiButton(c, "Sign In…").OnClick(func() { a.startCodexAccountJob(true, "") })
				}
			})
		}
		if authorizing {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Padding(0, 0, 8).Children(func() {
				aiProgressIndicator(c)
				ui.Text(c, localized("Waiting for OpenAI authorization in the browser…")).Role(ui.RoleStatus).Grow(1).
					FontSize(11).TextColor(t.Accent).Wrap()
				aiButton(c, "Cancel Authorization").Label(localized("Cancel Codex Sign-In")).OnClick(a.cancelCodexAuthorization)
			})
		} else if !codexDetected && missingCodex && a.ai.authOpen {
			ui.Row(c).MinHeight(31).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, localized("Install Codex to connect your ChatGPT plan.")).Grow(1).FontSize(11).Wrap()
				ui.Link(c, localized("Open Setup Guide ↗"), "").OnClick(func() {
					if err := mygo.Shell.OpenExternal("https://developers.openai.com/codex/cli"); err != nil {
						a.ai.notice = "Couldn’t open the Codex setup page."
					}
				})
			})
		}
		if a.ai.codexSignInError != "" {
			ui.Text(c, localized(a.ai.codexSignInError)).Role(ui.RoleStatus).
				FontSize(11).TextColor(t.Warning).Padding(0, 0, 8).Wrap()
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

func aiSettingsGroup(c *ui.Context, title string, highlighted bool, header, content func()) {
	t := c.Theme()
	surface, border := t.Surface, settingsHairline(c)
	if highlighted {
		surface = surface.Mix(t.Accent, 0.055)
		border = t.Accent.Alpha(0.45)
		if c.Preferences().HighContrast {
			border = t.Accent
		}
	}
	group := ui.Column(c).Gap(5)
	if !c.Preferences().ReduceMotion {
		group.Transition(ui.ElementTransition{Duration: 140 * time.Millisecond, Position: true, Enter: &ui.Motion{Y: 3}})
	}
	group.Children(func() {
		ui.Row(c).MinHeight(18).Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, localized(title)).Grow(1).MinWidth(0).FontSize(11).FontWeight(600).TextColor(t.TextMuted).SingleLine()
			header()
		})
		ui.Column(c).Padding(0, 10).Radius(10).Background(surface).Border(1, border).Children(content)
	})
}

func aiBadge(c *ui.Context, text string, color ui.Color) {
	ui.Row(c).Shrink(0).Padding(1, 5).Radius(5).AlignItems(ui.Center).
		Background(c.Theme().Background.Mix(color, 0.12)).Children(func() {
		ui.Text(c, text).FontSize(10).FontWeight(600).TextColor(color).SingleLine()
	})
}

func aiButton(c *ui.Context, label string) ui.Element {
	return ui.Button(c, localized(label)).MinHeight(24).Padding(0, 8).Radius(6).FontSize(11)
}

func aiPrimaryButton(c *ui.Context, label string) ui.Element {
	return ui.PrimaryButton(c, localized(label)).MinHeight(26).Padding(0, 9).Radius(6).FontSize(11).FontWeight(600)
}

func aiFormRow(c *ui.Context, label string, controls func(string)) {
	label = localized(label)
	ui.Row(c).MinHeight(30).Gap(7).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(66).Shrink(0).FontSize(12).FontWeight(500).Wrap()
		controls(label)
	})
}

func (a *snipTick) aiAPIKeyView(c *ui.Context, saved, canCollapse bool) {
	t := c.Theme()
	title := "Bring Your Own API Key"
	if saved {
		title = "Add Connection · Bring Your Own API Key"
	}
	aiSettingsGroup(c.Key("api"), title, false, func() {
		aiBadge(c, localized("Provider Billing"), t.TextMuted)
		if canCollapse {
			ui.Link(c, localized("Collapse"), "").OnClick(a.toggleAICatalog)
		}
	}, func() {
		ui.Column(c).Gap(6).Padding(8, 0).Children(func() {
			for i := 0; i < len(aiPresets); i += 2 {
				ui.Row(c.Key(i)).Gap(6).AlignItems(ui.Stretch).Children(func() {
					for _, preset := range aiPresets[i:min(i+2, len(aiPresets))] {
						a.aiPresetTile(c.Key(preset.name), preset)
					}
				})
			}
		})
		if preset, ok := aiPresetForForm(a.ai.preset); ok && a.ai.editID == "" {
			ui.Divider(c).Background(settingsHairline(c))
			ui.Column(c.Key(preset.name)).Padding(5, 0, 8).Gap(4).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, localized(preset.name)).Grow(1).FontSize(12).FontWeight(600).SingleLine()
					ui.Link(c, localized("Collapse"), "").OnClick(a.ai.closeForm)
				})
				a.aiKeyForm(c, preset, false)
			})
		}
	})
}

func (a *snipTick) aiPresetTile(c *ui.Context, preset aiPreset) {
	t := c.Theme()
	open := a.ai.preset == preset.name && a.ai.editID == ""
	subtitle := localized("Chat Completions compatible · Enter an API address")
	exists := false
	if preset.endpoint != "" {
		u, _ := url.Parse(preset.endpoint)
		subtitle = u.Host
		exists = slices.ContainsFunc(a.prefs.AIConnections, func(conn aiConnection) bool {
			return conn.Endpoint == preset.endpoint && conn.Protocol == preset.protocol
		})
	}
	tile := ui.ButtonBase(c).Role(ui.RoleButton).Label(localized(preset.name)).Expanded(open).
		Grow(1).Basis(0).MinWidth(0).MinHeight(46).Padding(6, 8).Gap(8).Radius(8).
		Justify(ui.Start).AlignItems(ui.Center).OnClick(func() {
		a.ai.closeForm()
		a.ai.manualID, a.ai.manualModel = "", ""
		if !open {
			a.ai.preset = preset.name
			a.ai.focusForm = true
		}
	})
	surface, border := t.Surface.Mix(t.Background, 0.45), settingsHairline(c)
	switch {
	case open:
		surface, border = t.Surface.Mix(t.Accent, 0.07), t.Accent
	case tile.Hovered():
		surface = t.Surface.Mix(t.Accent, 0.04)
	}
	tile.Background(surface).Border(1, border).
		Transition(ui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}).Children(func() {
		aiProviderIcon(c, preset.logo)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, localized(preset.name)).FontSize(12).FontWeight(600).SingleLine()
			ui.Text(c, subtitle).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
		})
		if exists {
			aiDot(c, t.Success)
		}
	})
}

func (a *snipTick) aiKeyForm(c *ui.Context, preset aiPreset, editing bool) {
	form := ui.Column(c).Gap(4)
	if a.ai.focusForm {
		form.ScrollIntoView()
	}
	form.Children(func() { a.aiKeyFields(c, preset, editing) })
}

func (a *snipTick) aiKeyFields(c *ui.Context, preset aiPreset, editing bool) {
	t := c.Theme()
	custom := preset.endpoint == ""
	addressInvalid := a.ai.formError == "Enter a valid HTTPS API address. HTTP is allowed for loopback only."
	keyInvalid := a.ai.formError == "Enter an API key."
	focusAddress := a.ai.focusForm && custom && !keyInvalid
	if custom {
		aiFormRow(c.Key("endpoint"), "API Address", func(label string) {
			field := ui.TextInput(c, &a.ai.endpoint).Label(label).Grow(1).MinWidth(0).Height(26).Padding(0, 7).
				Radius(6).Placeholder("https://api.example.com/v1").OnSubmit(a.connectAIKey).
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
		field := ui.TextInput(c, &a.ai.key).Label(label).Grow(1).MinWidth(0).Height(26).Padding(0, 7).
			Radius(6).Placeholder(placeholder).OnSubmit(a.connectAIKey).
			Invalid(keyInvalid).OnChange(func() { a.ai.formError = "" })
		if a.ai.focusForm && !focusAddress {
			field.Focus(ui.FocusOptions{PreventScroll: true})
		}
		icon, toggleLabel := aiIconHideKey, localized("Hide API Key")
		if !a.ai.keyVisible {
			field.Password()
			icon, toggleLabel = aiIconShowKey, localized("Show API Key")
		}
		ui.Button(c, "").Size(26, 26).Padding(0).Radius(6).Label(toggleLabel).Tooltip(toggleLabel).
			OnClick(func() { a.ai.keyVisible = !a.ai.keyVisible }).Children(func() {
			ui.Icon(c, icon).Size(13, 13).TextColor(t.Text)
		})
		action := "Connect"
		if editing {
			action = "Update Credential"
		}
		aiPrimaryButton(c, action).OnClick(a.connectAIKey)
	})
	a.ai.focusForm = false
	if a.ai.formError != "" {
		ui.Text(c, localized(a.ai.formError)).Role(ui.RoleStatus).FontSize(11).TextColor(t.Danger).Wrap()
	}
	ui.Text(c, localized("Keys are stored in Keychain. A sample image verifies the connection.")).FontSize(10.5).
		TextColor(t.TextMuted).Wrap()
}

func aiDot(c *ui.Context, color ui.Color) {
	ui.Box(c).Size(5, 5).Shrink(0).Radius(3).Background(color).AccessHidden(true)
}

func aiProgressIndicator(c *ui.Context) {
	color := c.Theme().Accent
	if c.Preferences().ReduceMotion {
		ui.Box(c).Size(10, 10).Shrink(0).Radius(5).Border(1, color).AccessHidden(true)
		return
	}
	ui.Spinner(c).Size(12, 12).TextColor(color).AccessHidden(true)
}

func (a *snipTick) aiConnectionRow(c *ui.Context, conn aiConnection) {
	t := c.Theme()
	active := conn.ID == a.prefs.ActiveAIConnection
	probing := a.ai.jobs[conn.ID] != nil
	billing, color := "Provider Billing", t.TextMuted
	detail := maskedAIAccount(conn.Account)
	if conn.Protocol == aiCodex {
		billing, color = "Subscription", t.Accent
	} else if u, err := url.Parse(conn.Endpoint); err == nil && u.Host != "" {
		detail = u.Host + " · ••••"
	}

	ui.Column(c).Padding(8, 0).Gap(4).Children(func() {
		ui.Row(c).MinHeight(24).Gap(6).AlignItems(ui.Center).Children(func() {
			aiProviderIcon(c, aiConnectionLogo(conn))
			ui.Text(c, localized(conn.Name)).Grow(1).MinWidth(0).FontWeight(600).FontSize(13).
				SingleLine().Tooltip(localized(conn.Name))
			aiBadge(c, localized(billing), color)
			if active {
				label, tint := "Current", t.Accent
				switch {
				case probing:
					label = "Current · Verifying"
				case !conn.verified():
					label, tint = "Current · Action needed", t.Warning
				}
				aiBadge(c, localized(label), tint)
			} else if conn.verified() && !probing {
				aiButton(c, "Set as Current").Label(localized("Set as Current") + " " + localized(conn.Name)).
					OnClick(func() { a.selectAIConnection(conn.ID) })
			}
			a.aiConnectionMenu(c, conn, probing)
		})
		if detail != "" {
			ui.Text(c, detail).FontSize(11).TextColor(t.TextMuted).SingleLine().TruncateMiddle()
		}
		a.aiConnectionStatusRow(c, conn, probing)
		if a.ai.manualID == conn.ID && !probing {
			ui.Row(c.Key("manual")).MinHeight(28).Gap(6).AlignItems(ui.Center).Children(func() {
				verify := func() {
					if modelID := strings.TrimSpace(a.ai.manualModel); modelID != "" {
						conn.ManualModel = modelID
						a.startAIProbe(conn)
					}
				}
				input := ui.TextInput(c, &a.ai.manualModel).Label(localized("Model ID")).
					Grow(1).MinWidth(0).MinHeight(26).Padding(0, 7).Radius(6).
					Placeholder(localized("Model ID")).OnSubmit(verify)
				if a.ai.focusForm {
					input.ScrollIntoView().Focus(ui.FocusOptions{PreventScroll: true})
					a.ai.focusForm = false
				}
				aiPrimaryButton(c, "Verify Connection").Disabled(strings.TrimSpace(a.ai.manualModel) == "").OnClick(verify)
			})
		}
		if a.ai.editID == conn.ID {
			if preset, ok := aiPresetForForm(a.ai.preset); ok {
				ui.Divider(c).Background(settingsHairline(c))
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, localized("Replace API Key…")).Grow(1).FontSize(11).FontWeight(600)
					ui.Link(c, localized("Cancel"), "").OnClick(a.ai.closeForm)
				})
				a.aiKeyForm(c.Key("edit"), preset, true)
			}
		}
	})
}

func (a *snipTick) aiConnectionStatusRow(c *ui.Context, conn aiConnection, probing bool) {
	t := c.Theme()
	ui.Row(c).MinHeight(17).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
		switch {
		case probing:
			aiProgressIndicator(c)
			ui.Text(c, localized("Authorized · Verifying with a sample image…")).Role(ui.RoleStatus).
				Grow(1).FontSize(11).TextColor(t.Accent).Wrap()
			aiButton(c, "Cancel").Label(localized("Cancel Verification") + " " + localized(conn.Name)).
				OnClick(func() { a.cancelAIProbe(conn.ID) })
		case conn.verified():
			aiDot(c, t.Success)
			ui.Text(c, localized("Ready")+" ·").FontSize(11).TextColor(t.Success).SingleLine()
			model := conn.Model
			if model == aiEndpointDefault {
				model = localized("Provider Default Model")
			}
			ui.Text(c, model).Grow(1).MinWidth(0).FontSize(11.5).FontWeight(500).SingleLine().Tooltip(model)
			mode := "Automatic Model"
			if conn.ManualModel != "" {
				mode = "Specified Model"
			}
			ui.Text(c, localized(mode)).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
		default:
			a.aiConnectionRecovery(c, conn)
		}
	})
}

func (a *snipTick) aiConnectionRecovery(c *ui.Context, conn aiConnection) {
	t := c.Theme()
	status, color := "Needs verification", t.TextMuted
	action := func() { a.startAIProbe(conn) }
	actionLabel := "Continue Verification"
	switch conn.CheckIssue {
	case aiCheckCancelled:
		status = "Authorized · Verification canceled"
	case aiCheckAuth:
		status, color = "API key unavailable", t.Warning
		actionLabel, action = "Replace API Key", func() { a.editAIKey(conn) }
		if conn.Protocol == aiCodex {
			status = "Codex authorization needs attention."
			actionLabel, action = "Sign In Again", func() { a.reauthorizeCodex(conn) }
		}
	case aiCheckModelID:
		status, color = "Model ID needed", t.Warning
		actionLabel, action = "Specify Model", func() { a.openAIModelForm(conn) }
	case aiCheckVision:
		status, color = "No model passed the image check", t.Warning
		actionLabel, action = "Retry", func() { a.reselectAIModel(conn) }
	case aiCheckCredit:
		status, color = "Usage limit reached", t.Warning
		actionLabel = "Retry"
	case aiCheckConnect:
		status, color = "Connection failed", t.Warning
		actionLabel = "Retry"
	}
	aiDot(c, color)
	ui.Text(c, localized(status)).Role(ui.RoleStatus).Grow(1).FontSize(11).TextColor(color).Wrap()
	if conn.CheckIssue == aiCheckVision {
		ui.Link(c, localized("Specify Model"), "").OnClick(func() { a.openAIModelForm(conn) })
	}
	if !(conn.CheckIssue == aiCheckModelID && a.ai.manualID == conn.ID) {
		aiButton(c, actionLabel).OnClick(action)
	}
}

func (a *snipTick) openAIModelForm(conn aiConnection) {
	a.ai.closeForm()
	a.ai.manualID, a.ai.manualModel = conn.ID, conn.ManualModel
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

func (a *snipTick) aiConnectionMenu(c *ui.Context, conn aiConnection, probing bool) {
	ui.ButtonBase(c).Size(24, 22).Radius(5).Role(ui.RoleMenuButton).
		Label(localized("Connection Actions") + " " + localized(conn.Name)).
		Menu(func(menu *ui.Menu) {
			if !probing && menu.Item(localized("Verify With Automatic Model")).Chosen() {
				a.reselectAIModel(conn)
			}
			if !probing && conn.Protocol == aiCodex {
				if menu.Item(localized("Sign In Again")).Chosen() {
					a.reauthorizeCodex(conn)
				}
				if menu.Item(localized("Sign In With Another Account…")).Chosen() {
					a.ai.closeForm()
					a.ai.adding = true
					a.startCodexAccountJob(true, "")
				}
			}
			if !probing && conn.Protocol != aiCodex {
				label := "Replace API Key…"
				if _, ok := presetForConnection(conn); !ok {
					label = "Replace API Key or Address…"
				}
				if menu.Item(localized(label)).Chosen() {
					a.editAIKey(conn)
				}
			}
			if menu.Item(localized("Remove Connection")).Chosen() {
				a.removeAIConnection(conn)
			}
		}).Children(func() {
		ui.Text(c, "⋯").FontSize(14).TextColor(c.Theme().TextMuted).SingleLine()
	})
}
