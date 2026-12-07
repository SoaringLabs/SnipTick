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

type aiSettings struct {
	adding                bool
	preset, endpoint, key string
	editID                string
	manualID, manualModel string
	issues                map[string]error
	jobs                  map[string]*aiJob
	codexJob              *aiJob
	codexEmail            string
	codexError            error
	notice                string
}

func (a *snipTick) cancelAIJobs() {
	for _, job := range a.ai.jobs {
		job.cancel()
	}
	if a.ai.codexJob != nil {
		a.ai.codexJob.cancel()
	}
	a.ai.jobs = nil
	a.ai.codexJob = nil
	a.ai.key = ""
}

func (a *snipTick) findCodexAccount() {
	a.runCodexDiscovery(false)
}

func (a *snipTick) runCodexDiscovery(signIn bool) {
	if a.ai.codexJob != nil {
		return
	}
	timeout := 8 * time.Second
	if signIn {
		timeout = 3 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	job := &aiJob{cancel: cancel}
	a.ai.codexJob = job
	a.ai.codexError = nil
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
					if a.quitting || a.ai.codexJob != job {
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
		a.settings.Update(func() {
			if a.quitting || a.ai.codexJob != job {
				return
			}
			a.ai.codexJob = nil
			a.ai.codexEmail, a.ai.codexError = email, err
			if signIn && err == nil {
				a.connectCodex()
			}
		})
	}()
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
	a.ai.key = ""
	a.ai.editID = ""
	a.ai.adding = false
	a.startAIProbe(conn)
}

func (a *snipTick) connectCodex() {
	if a.ai.codexEmail == "" {
		return
	}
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
		a.ai.key = ""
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
	a.ai.key = ""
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
				a.ai.key = ""
				a.ai.notice = ""
				if a.ai.adding {
					a.findCodexAccount()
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
	settingsGroup(c, localized("Existing Subscription"), func() {
		switch {
		case a.ai.codexEmail != "":
			settingsRow(c, localized("Codex · Subscription"), func(string) {
				ui.Button(c, localized("Use This Login")).OnClick(a.connectCodex)
			})
			ui.Text(c, a.ai.codexEmail).FontSize(11).TextColor(c.Theme().TextMuted).Padding(0, 0, 8).Wrap()
		case a.ai.codexJob != nil:
			settingsRow(c, localized("Codex · Subscription"), func(string) {
				ui.Text(c, localized("Connecting…")).FontSize(11).TextColor(c.Theme().TextMuted)
			})
		case errors.Is(a.ai.codexError, errAICodexMissing):
			settingsRow(c, localized("Codex · Subscription"), func(string) {
				ui.Link(c, localized("Get Codex ↗"), "").OnClick(func() {
					if err := mygo.Shell.OpenExternal("https://developers.openai.com/codex/cli"); err != nil {
						a.ai.notice = "Couldn’t open the Codex setup page."
					}
				})
			})
		default:
			settingsRow(c, localized("Codex · Subscription"), func(string) {
				ui.Button(c, localized("Sign In…")).OnClick(func() { a.runCodexDiscovery(true) })
			})
		}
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
	settingsGroup(c, localized("API Key · Provider Billing"), func() {
		settingsRow(c, localized("Provider"), func(label string) {
			ui.Select(c, &a.ai.preset, names).Label(label).Width(168)
		})
		if preset.endpoint == "" {
			ui.Divider(c).Background(settingsHairline(c))
			settingsRow(c, localized("API Address"), func(label string) {
				ui.TextInput(c, &a.ai.endpoint).Label(label).Width(190).Placeholder("https://…/v1")
			})
		}
		ui.Divider(c).Background(settingsHairline(c))
		settingsRow(c, localized("API Key"), func(label string) {
			ui.TextInput(c, &a.ai.key).Label(label).Password().Width(140)
			ui.Button(c, localized("Connect")).OnClick(a.connectAIKey)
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
						a.runCodexDiscovery(true)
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
