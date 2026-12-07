//go:build darwin && !ios

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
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
	cancel context.CancelFunc
	signIn bool
}

type aiSettings struct {
	adding                bool
	preset, endpoint, key string
	keyVisible            bool
	editID                string
	manualID, manualModel string
	issues                map[string]error
	jobs                  map[string]*aiJob
	codexJob              *codexAccountJob
	codexEmail            string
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
	a.ai.clearKey()
}

func (a *snipTick) findCodexAccount() {
	a.startCodexAccountJob(false)
}

func (a *snipTick) startCodexAccountJob(signIn bool) {
	if job := a.ai.codexJob; job != nil {
		if !signIn || job.signIn {
			return
		}
		// An explicit browser sign-in can start while local detection is pending.
		a.ai.cancelCodexJob()
	}
	timeout := 8 * time.Second
	if signIn {
		timeout = 3 * time.Minute
		a.ai.codexSignInError = ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	job := &codexAccountJob{cancel: cancel, signIn: signIn}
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
		a.ai.codexEmail, a.ai.codexError = email, err
		return
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			a.ai.codexSignInError = "Codex sign-in timed out. Try again."
		} else {
			a.ai.codexSignInError = "Couldn’t sign in to Codex. Try again."
		}
		return
	}
	a.ai.codexEmail, a.ai.codexError = email, nil
	a.connectCodex()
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
	if prefs.ActiveAIConnection == "" || (editing && prefs.ActiveAIConnection == old.ID) {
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
	a.ai.clearKey()
	a.ai.editID = ""
	a.ai.adding = false
	a.startAIProbe(conn)
}

func (a *snipTick) connectCodex() {
	if a.ai.codexEmail == "" {
		return
	}
	a.ai.cancelCodexJob()
	a.ai.codexSignInError = ""
	for _, conn := range a.prefs.AIConnections {
		if conn.Protocol == aiCodex && strings.EqualFold(a.ai.codexEmail, conn.Account) {
			a.ai.adding = false
			a.ai.editID = ""
			a.startAIProbe(conn)
			return
		}
	}
	a.addAIConnection(aiConnection{Name: "Codex", Account: a.ai.codexEmail, Protocol: aiCodex}, "")
}

func aiPresetName(preset aiPreset) string {
	return localized(preset.name)
}

func aiPresetForForm(name string) aiPreset {
	for _, preset := range aiPresets {
		if aiPresetName(preset) == name {
			return preset
		}
	}
	return aiPresets[0]
}

func (a *snipTick) connectAIKey() {
	key := strings.TrimSpace(a.ai.key)
	if key == "" {
		a.ai.notice = "Enter an API key."
		return
	}
	preset := aiPresetForForm(a.ai.preset)
	endpoint := preset.endpoint
	name := preset.name
	if endpoint == "" {
		var err error
		endpoint, err = normalizeAIEndpoint(a.ai.endpoint)
		if err != nil {
			a.ai.notice = "Enter a valid API address."
			return
		}
		u, _ := url.Parse(endpoint)
		name = u.Host
	}
	a.addAIConnection(aiConnection{Name: name, Protocol: preset.protocol, Endpoint: endpoint}, key)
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
	a.forgetAIJob(conn.ID)
	if a.ai.jobs == nil {
		a.ai.jobs = make(map[string]*aiJob)
	}
	if a.ai.issues == nil {
		a.ai.issues = make(map[string]error)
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
			if a.quitting || a.ai.jobs[conn.ID] != job {
				return
			}
			delete(a.ai.jobs, conn.ID)
			prefs := a.prefs
			prefs.AIConnections = slices.Clone(prefs.AIConnections)
			i := slices.IndexFunc(prefs.AIConnections, func(item aiConnection) bool { return conn.ID == item.ID })
			if i < 0 {
				return
			}
			prefs.AIConnections[i].Model = model.ID
			prefs.AIConnections[i].Effort = model.Effort
			prefs.AIConnections[i].ManualModel = conn.ManualModel
			if !a.storeAISettings(prefs) && err == nil {
				err = errAIConnect
			}
			a.ai.issues[conn.ID] = err
			if !errors.Is(err, errAIModelID) && a.ai.manualID == conn.ID {
				a.ai.manualID = ""
				a.ai.manualModel = ""
			}
		})
	}()
}

func (a *snipTick) forgetAIJob(id string) {
	if job := a.ai.jobs[id]; job != nil {
		job.cancel()
		delete(a.ai.jobs, id)
	}
	delete(a.ai.issues, id)
	if a.ai.manualID == id {
		a.ai.manualID = ""
		a.ai.manualModel = ""
	}
}

func (a *snipTick) selectAIConnection(id string) {
	if a.prefs.ActiveAIConnection == id {
		return
	}
	prefs := a.prefs
	prefs.ActiveAIConnection = id
	a.storeAISettings(prefs)
}

func (a *snipTick) removeAIConnection(conn aiConnection) {
	prefs := a.prefs
	prefs.AIConnections = slices.DeleteFunc(slices.Clone(prefs.AIConnections), func(item aiConnection) bool { return item.ID == conn.ID })
	if conn.ID == prefs.ActiveAIConnection {
		prefs.ActiveAIConnection = ""
	}
	if !a.storeAISettings(prefs) {
		return
	}
	a.forgetAIJob(conn.ID)
	if a.ai.editID == conn.ID {
		a.ai.editID = ""
		a.ai.clearKey()
		a.ai.adding = false
	}
	if conn.Protocol != aiCodex {
		if err := deleteAIKey(conn.ID); err != nil {
			a.ai.notice = "Couldn’t access the API key in Keychain."
		}
	}
}

func (a *snipTick) editAIKey(conn aiConnection) {
	a.ai.preset = localized("Custom API")
	for _, preset := range aiPresets {
		if preset.endpoint == conn.Endpoint && preset.protocol == conn.Protocol {
			a.ai.preset = aiPresetName(preset)
			break
		}
	}
	a.ai.endpoint = conn.Endpoint
	a.ai.clearKey()
	a.ai.editID = conn.ID
	a.ai.adding = true
}

func aiStatus(err error) string {
	switch {
	case errors.Is(err, errAIAuth):
		return "Sign-in or key needs attention"
	case errors.Is(err, errAIKey):
		return "API key unavailable"
	case errors.Is(err, errAIModelID):
		return "Model ID needed"
	case errors.Is(err, errAICredit):
		return "Usage limit reached"
	case errors.Is(err, errAIModel), errors.Is(err, errAIOutput):
		return "No model passed the image check"
	default:
		return "Connection failed"
	}
}

func (a *snipTick) connectionStatus(conn aiConnection) string {
	if a.ai.jobs[conn.ID] != nil {
		return "Choosing a model…"
	}
	if issue := a.ai.issues[conn.ID]; issue != nil {
		return aiStatus(issue)
	}
	if conn.Model == "" {
		return "Needs verification"
	}
	return "Ready"
}

func (a *snipTick) aiStatusColor(t *ui.Theme) ui.Color {
	conn, ok := a.aiConnection(a.prefs.ActiveAIConnection)
	if !ok {
		return t.TextMuted
	}
	switch a.connectionStatus(conn) {
	case "Ready":
		return t.Success
	case "Choosing a model…":
		return t.Accent
	default:
		return t.Warning
	}
}

// currentAIAnalyzer snapshots the user-selected connection on the main thread.
// The returned function performs a single request and can run off the UI thread.
func (a *snipTick) currentAIAnalyzer() (func(context.Context, []byte) (aiDetection, error), bool) {
	conn, ok := a.aiConnection(a.prefs.ActiveAIConnection)
	if !ok || conn.Model == "" || a.ai.jobs[conn.ID] != nil || a.ai.issues[conn.ID] != nil {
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
	if len(a.prefs.AIConnections) > 0 {
		settingsGroup(c, localized("Saved Connections"), func() {
			for i, conn := range a.prefs.AIConnections {
				if i > 0 {
					ui.Divider(c).Background(settingsHairline(c))
				}
				a.aiConnectionRow(c.Key(conn.ID), conn)
			}
		})
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			label := "Add Connection…"
			if a.ai.adding {
				label = "Cancel"
			}
			ui.Button(c, localized(label)).OnClick(func() {
				a.ai.adding = !a.ai.adding
				a.ai.editID = ""
				a.ai.clearKey()
				a.ai.notice = ""
				if a.ai.adding {
					a.findCodexAccount()
				} else {
					a.ai.cancelCodexJob()
				}
			})
		})
	}
	if len(a.prefs.AIConnections) == 0 || a.ai.adding {
		if a.ai.editID == "" {
			a.aiSubscriptionView(c)
		}
		a.aiAPIKeyView(c)
	}
	if a.ai.notice != "" {
		ui.Text(c, localized(a.ai.notice)).FontSize(12).TextColor(c.Theme().Danger).Wrap()
	}
}

func (a *snipTick) aiSubscriptionView(c *ui.Context) {
	t := c.Theme()
	if a.ai.codexEmail != "" {
		aiSettingsGroup(c.Key("local"), "Quick Connect · Signed-in client detected", "Subscription", true, func() {
			ui.Row(c).MinHeight(settingsRowHeight).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, localized("Local Codex Account")).FontSize(13).FontWeight(500).Wrap()
				ui.Text(c, a.ai.codexEmail).Grow(1).MinWidth(0).FontSize(11.5).TextColor(t.TextMuted).
					SingleLine().TruncateMiddle()
				aiPrimaryButton(c, "Use This Login").OnClick(a.connectCodex)
			})
		})
	}
	aiSettingsGroup(c.Key("subscription"), "Existing Subscription", "Subscription", false, func() {
		settingsRow(c, localized("Sign In to Codex in Browser"), func(string) {
			switch {
			case a.ai.codexJob != nil && a.ai.codexJob.signIn:
				ui.Text(c, localized("Waiting for browser…")).FontSize(11).TextColor(t.TextMuted).Wrap()
				ui.Button(c, localized("Cancel")).Height(26).Radius(6).Padding(0, 10).FontSize(12).
					Label(localized("Cancel Codex Sign-In")).OnClick(a.ai.cancelCodexJob)
			case errors.Is(a.ai.codexError, errAICodexMissing):
				ui.Link(c, localized("Get Codex ↗"), "").OnClick(func() {
					if err := mygo.Shell.OpenExternal("https://developers.openai.com/codex/cli"); err != nil {
						a.ai.notice = "Couldn’t open the Codex setup page."
					}
				})
			default:
				var button ui.Element
				if a.ai.codexEmail == "" {
					button = aiPrimaryButton(c, "Sign In…")
				} else {
					button = ui.Button(c, localized("Sign In…")).Height(26).Radius(6).Padding(0, 10).FontSize(12)
				}
				button.OnClick(func() { a.startCodexAccountJob(true) })
			}
		})
		if a.ai.codexSignInError != "" {
			ui.Text(c, localized(a.ai.codexSignInError)).FontSize(11).TextColor(t.Warning).Padding(0, 0, 8).Wrap()
		}
	})
}

func aiSettingsGroup(c *ui.Context, title, billing string, highlighted bool, content func()) {
	t := c.Theme()
	badgeColor := t.TextMuted
	if billing == "Subscription" {
		badgeColor = t.Accent
	}
	surface, border := t.Surface, settingsHairline(c)
	if highlighted {
		surface = surface.Mix(t.Accent, 0.08)
		border = t.Accent.Alpha(0.55)
		if c.Preferences().HighContrast {
			border = t.Accent
		}
	}
	group := ui.Column(c).Gap(5)
	if !c.Preferences().ReduceMotion {
		group.Transition(ui.ElementTransition{Duration: 160 * time.Millisecond, Position: true, Enter: &ui.Motion{Y: 3, Opacity: 0}})
	}
	group.Children(func() {
		ui.Row(c).MinHeight(18).Padding(0, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, localized(title)).Grow(1).FontSize(11).FontWeight(600).TextColor(t.TextMuted).Wrap()
			ui.Row(c).MinHeight(18).Padding(1, 6).Radius(6).Shrink(0).AlignItems(ui.Center).
				Background(t.Background.Mix(badgeColor, 0.11)).Children(func() {
				ui.Text(c, localized(billing)).FontSize(10.5).FontWeight(600).TextColor(badgeColor).SingleLine()
			})
		})
		ui.Column(c).Padding(0, 12).Radius(10).Background(surface).Border(1, border).Children(content)
	})
}

func aiPrimaryButton(c *ui.Context, label string) ui.Element {
	return ui.PrimaryButton(c, localized(label)).Height(26).Padding(0, 10).Radius(6).FontSize(12).FontWeight(600)
}

func aiFormRow(c *ui.Context, label string, controls func(string)) {
	label = localized(label)
	ui.Row(c).MinHeight(40).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(74).Shrink(0).FontSize(12.5).FontWeight(500).Wrap()
		controls(label)
	})
}

func (a *snipTick) aiAPIKeyView(c *ui.Context) {
	names := make([]string, 0, len(aiPresets))
	for _, p := range aiPresets {
		names = append(names, aiPresetName(p))
	}
	if a.ai.preset == "" {
		a.ai.preset = names[0]
	}
	preset := aiPresetForForm(a.ai.preset)
	aiSettingsGroup(c.Key("api"), "Bring Your Own API Key", "Provider Billing", false, func() {
		aiFormRow(c.Key("preset"), "API Preset", func(label string) {
			ui.Select(c, &a.ai.preset, names).Label(label).Grow(1).MinWidth(0).Height(26).Padding(0, 10).Radius(6).FontSize(12)
		})
		if preset.endpoint == "" {
			ui.Divider(c).Background(settingsHairline(c))
			aiFormRow(c.Key("endpoint"), "API Address", func(label string) {
				ui.TextInput(c, &a.ai.endpoint).Label(label).Grow(1).MinWidth(0).Height(26).Padding(0, 8).
					Radius(6).Placeholder("https://…/v1").OnSubmit(a.connectAIKey)
			})
		}
		ui.Divider(c).Background(settingsHairline(c))
		aiFormRow(c.Key("key"), "API Key", func(label string) {
			ui.Row(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
				field := ui.TextInput(c, &a.ai.key).Label(label).Grow(1).MinWidth(0).Height(26).Padding(0, 8).
					Radius(6).OnSubmit(a.connectAIKey)
				icon, toggleLabel := aiIconHideKey, localized("Hide API Key")
				if !a.ai.keyVisible {
					field.Password()
					icon, toggleLabel = aiIconShowKey, localized("Show API Key")
				}
				ui.Button(c, "").Size(26, 26).Padding(0).Radius(6).Label(toggleLabel).Tooltip(toggleLabel).
					OnClick(func() { a.ai.keyVisible = !a.ai.keyVisible }).Children(func() {
					ui.Icon(c, icon).Size(13, 13).TextColor(c.Theme().Text)
				})
				aiPrimaryButton(c, "Connect").OnClick(a.connectAIKey)
			})
		})
	})
}

func (a *snipTick) aiConnectionRow(c *ui.Context, conn aiConnection) {
	t := c.Theme()
	active := conn.ID == a.prefs.ActiveAIConnection
	status := a.connectionStatus(conn)
	ui.Column(c).Gap(5).Padding(0, 0, 8).Children(func() {
		ui.Row(c).MinHeight(37).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, localized(conn.Name)).Grow(1).FontWeight(600).FontSize(13).Wrap()
			if active {
				ui.Text(c, localized("Current")).FontSize(11).TextColor(t.Accent)
			} else {
				ui.Button(c, localized("Use")).Label(localized("Use") + " " + localized(conn.Name)).OnClick(func() { a.selectAIConnection(conn.ID) })
			}
			a.aiConnectionMenu(c, conn)
		})
		billing := "Provider Billing"
		if conn.Protocol == aiCodex {
			billing = "Subscription"
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			textColor := t.TextMuted
			if status == "Ready" {
				textColor = t.Success
			}
			if a.ai.issues[conn.ID] != nil {
				textColor = t.Warning
			}
			ui.Text(c, localized(status)+" · "+localized(billing)).FontSize(11).TextColor(textColor).Grow(1).Wrap()
		})
		if status == "Ready" {
			mode := "Automatic Model"
			if conn.ManualModel != "" {
				mode = "Specified Model"
			}
			model := conn.Model
			if model == aiEndpointDefault {
				model = localized("Provider Default Model")
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, localized("Model")).FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, model).Grow(1).FontSize(12).Wrap()
				ui.Text(c, localized(mode)).FontSize(11).TextColor(t.TextMuted).Wrap()
			})
		}

		if a.ai.manualID == conn.ID {
			settingsRow(c, localized("Model ID"), func(label string) {
				ui.TextInput(c, &a.ai.manualModel).Label(label).Width(112)
				ui.Button(c, localized("Connect")).Disabled(strings.TrimSpace(a.ai.manualModel) == "").OnClick(func() {
					conn.ManualModel = strings.TrimSpace(a.ai.manualModel)
					a.startAIProbe(conn)
				})
			})
		}
	})
}

func (a *snipTick) aiConnectionMenu(c *ui.Context, conn aiConnection) {
	issue := a.ai.issues[conn.ID]
	actions := []string{}
	if a.ai.jobs[conn.ID] == nil {
		switch {
		case errors.Is(issue, errAIModelID):
			actions = append(actions, localized("Enter Model ID…"))
		case issue != nil || conn.Model == "":
			actions = append(actions, localized("Retry Connection"))
		}
		if conn.Protocol != aiCodex {
			actions = append(actions, localized("Replace API Key…"))
		}
		actions = append(actions, localized("Remove Connection"))
		ui.MenuButton(c, "⋯", func(menu *ui.Menu) {
			for _, name := range actions {
				if !menu.Item(name).Chosen() {
					continue
				}
				switch name {
				case localized("Enter Model ID…"):
					a.ai.manualID = conn.ID
					a.ai.manualModel = conn.ManualModel
				case localized("Replace API Key…"):
					a.editAIKey(conn)
				case localized("Retry Connection"):
					if conn.Protocol == aiCodex && errors.Is(issue, errAIAuth) {
						a.ai.adding = true
						a.startCodexAccountJob(true)
					} else {
						a.startAIProbe(conn)
					}
				case localized("Remove Connection"):
					a.removeAIConnection(conn)
				}
			}
		}).Width(42).Height(26).Padding(0, 5).
			Label(localized("Connection Actions") + " " + localized(conn.Name))
	}
}
