//go:build (darwin && !ios) || windows

package main

import (
	"fmt"
	"log"
	"slices"

	"github.com/SoaringLabs/movo/kubai"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var (
	iconSyncLaptop = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><rect x="2.6" y="3" width="10.8" height="7.4" rx="1.3"/><path d="M1.4 12.2h13.2"/></svg>`,
	))
	iconSyncDesktop = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><rect x="2.2" y="4.5" width="11.6" height="7" rx="2"/><circle cx="11.2" cy="8.2" r="0.8" fill="currentColor" stroke="none"/><path d="M4.6 8.2h3.2"/></svg>`,
	))
	iconSyncIMac = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><rect x="2" y="2.4" width="12" height="8.4" rx="1.4"/><path d="M2.2 8.8h11.6M6 13.6h4M8 10.8v2.8"/></svg>`,
	))
	iconSyncDevices = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><rect x="1.8" y="3" width="8.4" height="6.2" rx="1.2"/><path d="M1.2 10.8h9.6"/><rect x="8.8" y="6.8" width="5.4" height="6" rx="1"/><path d="M10.8 11h1.4"/></svg>`,
	))
	iconSyncPause = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="currentColor" xmlns="http://www.w3.org/2000/svg"><rect x="3.5" y="2.8" width="3" height="10.4" rx="1"/><rect x="9.5" y="2.8" width="3" height="10.4" rx="1"/></svg>`,
	))
	iconSyncPlus = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" xmlns="http://www.w3.org/2000/svg"><path d="M8 3.2v9.6M3.2 8h9.6"/></svg>`,
	))
	iconSyncRefresh = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><path d="M3 6.2A5.2 5.2 0 1 1 4 11.4M3 2.8v3.4h3.4"/></svg>`,
	))
	iconSyncClipboard = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><rect x="3.5" y="3.2" width="9" height="10.6" rx="1.4"/><path d="M6 2.2h4v2H6z"/></svg>`,
	))
	iconSyncShield = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><path d="M8 2.2 13 4.2v3.7c0 3-2.1 5-5 5.9-2.9-.9-5-2.9-5-5.9V4.2L8 2.2Z"/></svg>`,
	))
	iconSyncDirect = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><circle cx="3.5" cy="8" r="1.8"/><circle cx="12.5" cy="8" r="1.8"/><path d="M5.4 8h5.2"/></svg>`,
	))
	iconSyncLAN = ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><path d="M2.6 6.2a7.6 7.6 0 0 1 10.8 0M4.8 8.8a4.6 4.6 0 0 1 6.4 0M7.2 11.6a1.2 1.2 0 0 1 1.6 0"/></svg>`,
	))
)

func deviceIconSVG(kind string) *ui.SVG {
	switch kind {
	case deviceIconStudio, deviceIconMini:
		return iconSyncDesktop
	case deviceIconIMac:
		return iconSyncIMac
	default:
		return iconSyncLaptop
	}
}

func (a *snipTick) currentDeviceSyncSnapshot() deviceSyncSnapshot {
	if a.deviceSync == nil {
		return deviceSyncSnapshot{
			Enabled:   a.prefs.DeviceSyncEnabled,
			LocalName: "Mac",
			LocalIcon: deviceIconLaptop,
		}
	}
	return a.deviceSync.snapshot
}

func (a *snipTick) deviceSyncStatusColor(t *ui.Theme) ui.Color {
	snap := a.currentDeviceSyncSnapshot()
	if !snap.Enabled {
		return t.TextMuted.Alpha(0.48)
	}
	if snap.OutgoingPairing != nil || snap.IncomingPairing != nil {
		return t.Accent
	}
	hasOnline := false
	hasReconnecting := false
	allPaused := len(snap.PairedDevices) > 0
	for _, dev := range snap.PairedDevices {
		if !dev.Paused {
			allPaused = false
			if dev.Status == devicePeerOnline {
				hasOnline = true
			} else if dev.Status == devicePeerReconnecting {
				hasReconnecting = true
			}
		}
	}
	switch {
	case hasReconnecting:
		return t.Accent
	case hasOnline:
		return t.Success
	case allPaused:
		return t.Warning
	default:
		return t.TextMuted.Alpha(0.48)
	}
}

func (a *snipTick) setDeviceSyncEnabled(enabled bool) {
	if a.deviceSync == nil {
		a.prefs.DeviceSyncEnabled = enabled
		a.savePreferences()
		return
	}
	if !enabled {
		a.deviceSync.discoveryOpen = false
	}
	if a.deviceSync.engine != nil {
		if err := a.deviceSync.engine.SetEnabled(enabled); err != nil {
			log.Printf("device sync: toggle enabled=%v: %v", enabled, err)
		}
		a.deviceSync.snapshot = a.deviceSync.engine.Snapshot()
	} else {
		a.deviceSync.snapshot.Enabled = enabled
		a.prefs.DeviceSyncEnabled = enabled
		a.savePreferences()
	}
}

func (a *snipTick) confirmUnpairDevice(dev deviceSyncPeerView) {
	if a.deviceSync == nil || a.deviceSync.confirmingUnpair {
		return
	}
	opts := mygo.MessageOptions{
		Parent:             a.settings,
		Type:               mygo.MessageWarning,
		Message:            fmt.Sprintf(localized("Unpair “%s”?"), dev.Name),
		Detail:             localized("Disconnecting stops automatic SnipTick clipboard sync between both devices. To sync again later, pair with a 6-digit code."),
		Buttons:            []string{localized("Cancel"), localized("Unpair")},
		DefaultButton:      0,
		CancelButton:       0,
		DestructiveButtons: []int{1},
	}
	if a.deviceSync.confirmUnpairFn != nil {
		if a.deviceSync.confirmUnpairFn(opts) {
			a.unpairDevice(dev.ID)
		}
		return
	}
	a.deviceSync.confirmingUnpair = true
	go func() {
		result, err := mygo.Dialog.Message(opts)
		mygo.RunOnMain(func() {
			if a.quitting || a.deviceSync == nil {
				return
			}
			a.deviceSync.confirmingUnpair = false
			if err != nil {
				log.Printf("device sync: confirm unpair: %v", err)
			}
			if err == nil && result.Button == 1 {
				a.unpairDevice(dev.ID)
			}
			a.invalidateSettingsIfReady()
		})
	}()
}

func (a *snipTick) unpairDevice(peerID string) {
	if a.deviceSync == nil {
		return
	}
	if a.deviceSync.engine != nil {
		a.deviceSync.engine.UnpairPeer(peerID)
		a.deviceSync.snapshot = a.deviceSync.engine.Snapshot()
		return
	}
	a.deviceSync.snapshot.PairedDevices = slices.DeleteFunc(
		slices.Clone(a.deviceSync.snapshot.PairedDevices),
		func(d deviceSyncPeerView) bool { return d.ID == peerID },
	)
}

func (a *snipTick) dismissDeviceSyncSubview() {
	if a.deviceSync == nil {
		return
	}
	snap := a.deviceSync.snapshot
	switch {
	case snap.OutgoingPairing != nil || snap.IncomingPairing != nil:
		if a.deviceSync.engine != nil {
			a.deviceSync.engine.CancelPairing()
			a.deviceSync.snapshot = a.deviceSync.engine.Snapshot()
		} else {
			a.deviceSync.snapshot.OutgoingPairing = nil
			a.deviceSync.snapshot.IncomingPairing = nil
		}
	case a.deviceSync.discoveryOpen && len(snap.PairedDevices) > 0:
		a.deviceSync.discoveryOpen = false
	}
}

func (a *snipTick) deviceSyncSettingsView(c *ui.Context) {
	snap := a.currentDeviceSyncSnapshot()
	ctrl := a.deviceSync
	hasEscTarget := snap.OutgoingPairing != nil || snap.IncomingPairing != nil ||
		(ctrl != nil && ctrl.discoveryOpen && len(snap.PairedDevices) > 0)
	if hasEscTarget {
		c.OnWindowShortcut(0, ui.KeyEscape, a.dismissDeviceSyncSubview)
	}

	// 1. Incoming pairing request banner
	if snap.Enabled && snap.IncomingPairing != nil {
		a.deviceSyncIncomingBanner(c, snap, *snap.IncomingPairing)
	}

	// 2. Transient notice / local network permission notice
	if snap.Notice != nil {
		a.deviceSyncNoticeBanner(c, *snap.Notice)
	}

	// 3. Master switch card
	a.deviceSyncMasterSection(c, snap)

	// 4. Default-off onboarding card when no paired devices exist
	if !snap.Enabled && len(snap.PairedDevices) == 0 {
		a.deviceSyncEmptyOffCard(c)
	}

	// 5. Paired devices section (always visible when paired devices exist, even if master switch is off)
	if len(snap.PairedDevices) > 0 {
		a.deviceSyncPairedSection(c, snap)
	}

	// 6. Nearby LAN discovery section (when master switch is ON)
	if snap.Enabled {
		a.deviceSyncDiscoverySection(c, snap)
	}

	// 7. Concise sync rules summary
	a.deviceSyncRulesSection(c)
}

func (a *snipTick) deviceSyncNoticeBanner(c *ui.Context, notice deviceSyncNotice) {
	p := snipTickPalette(c)
	tone := dsToneNeutral
	switch notice.Tone {
	case deviceNoticeSuccess:
		tone = dsToneSuccess
	case deviceNoticeWarning:
		tone = dsToneWarning
	}
	fg, bg, border := p.toneColors(tone)
	if tone == dsToneNeutral {
		bg, border = p.surfaceCard, p.hairline
	}
	text := localized(notice.MessageKey)
	if notice.MessageArg != "" {
		text = fmt.Sprintf(text, notice.MessageArg)
	}
	ui.Row(c.Key("sync-notice")).Role(ui.RoleStatus).Padding(9, 12).Gap(10).Radius(dsRadiusMD).
		AlignItems(ui.Center).Background(bg).Border(1, border).
		Transition(dsDisclosureTransition(c.Preferences().ReduceMotion)).Children(func() {
		ui.Text(c, text).Grow(1).MinWidth(0).FontSize(11.5).TextColor(fg).Wrap()
		if notice.PermissionDenied {
			dsCompactButton(c, localized("Open System Settings")).OnClick(openLocalNetworkPrivacySettings)
		}
		if notice.RetryAction {
			dsCompactPrimaryButton(c, localized("Retry")).OnClick(func() {
				a.setDeviceSyncEnabled(true)
			})
		}
		dsGhostButton(c, 24, 7).Label(localized("Close")).OnClick(func() {
			if a.deviceSync != nil && a.deviceSync.engine != nil {
				a.deviceSync.engine.DismissNotice()
				a.deviceSync.snapshot = a.deviceSync.engine.Snapshot()
			} else if a.deviceSync != nil {
				a.deviceSync.snapshot.Notice = nil
			}
		}).Children(func() {
			ui.Text(c, localized("Close")).FontSize(11.5).FontWeight(500).TextColor(p.textSecondary).SingleLine()
		})
	})
}

func (a *snipTick) deviceSyncMasterSection(c *ui.Context, snap deviceSyncSnapshot) {
	p := snipTickPalette(c)
	meta := localized("Off by Default")
	desc := localized("When off, this device isn’t visible on your LAN, doesn’t discover or connect to other devices, and never sends or receives clipboard items.")
	if snap.Enabled {
		meta = localized("Enabled · Direct LAN")
		desc = localized("Automatically syncs SnipTick screenshots, re-copies, OCR text, and color values both ways with paired devices.")
	}
	ui.Column(c.Key("master-group")).Gap(settingsSectionGap).Children(func() {
		ui.Row(c).MinHeight(20).Padding(0, settingsSectionHeaderInset).Gap(8).AlignItems(ui.Center).Children(func() {
			settingsSectionTitle(c, localized("LAN Device Sync")).Grow(1).MinWidth(0).SingleLine()
			ui.Text(c, meta).FontSize(dsTypeCaption).TextColor(p.textTertiary).SingleLine().Shrink(0)
		})
		ui.Column(c).Radius(dsRadiusMD).Background(p.surfaceCard).Border(1, p.hairline).Children(func() {
			row := ui.Row(c).Padding(12, 14).Gap(11).AlignItems(ui.Center)
			row.Children(func() {
				drawSettingsIcon(c, row, "LAN Device Sync", kubai.Accent("#20A997").LaptopSync, 22, 26)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, localized("Enable LAN Device Sync")).FontSize(dsTypeLabel).FontWeight(600).
						TextColor(p.textPrimary).Wrap()
					ui.Text(c, desc).FontSize(dsTypeMeta).TextColor(p.textSecondary).Wrap()
				})
				enabled := snap.Enabled
				if dsSwitch(c, &enabled).Label(localized("Enable LAN Device Sync")).Changed() {
					a.setDeviceSyncEnabled(enabled)
				}
			})
			if snap.Enabled {
				ui.Divider(c).Background(p.hairline)
				ui.Row(c).Padding(9, 14, 11).GapX(14).GapY(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().
					Background(p.surfaceRecessed).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
						ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(p.success).AccessHidden(true)
						ui.Text(c, localized("Visible as:")).FontSize(dsTypeMeta).TextColor(p.textSecondary).SingleLine()
						ui.Text(c, snap.LocalName).FontSize(dsTypeMeta).FontWeight(600).TextColor(p.textPrimary).
							SingleLine().TruncateMiddle().Shrink(1)
					})
					ui.Row(c).Gap(5).AlignItems(ui.Center).Wrap().Children(func() {
						dsMetaTag(c, localized("Screenshot"), false)
						dsMetaTag(c, localized("Re-copy"), false)
						dsMetaTag(c, localized("OCR Text"), false)
						dsMetaTag(c, localized("Color"), false)
					})
				})
			}
		})
	})
}

func (a *snipTick) deviceSyncEmptyOffCard(c *ui.Context) {
	p := snipTickPalette(c)
	ui.Column(c.Key("empty-off")).Padding(20, 16).Gap(7).AlignItems(ui.Center).
		Radius(dsRadiusMD).Background(p.surfaceCard).Border(1, p.hairline).Children(func() {
		ui.Row(c).Size(38, 38).Radius(10).Center().Background(p.surfaceRecessed).Border(1, p.hairline).
			AccessHidden(true).Children(func() {
			ui.Icon(c, iconSyncDevices).Size(18, 18).TextColor(p.textTertiary)
		})
		ui.Text(c, localized("LAN Device Sync Is Off")).FontSize(dsTypeLabel).FontWeight(600).
			TextColor(p.textPrimary).TextAlign(ui.Center)
		ui.Text(c, localized("Copy a screenshot on macOS or Windows and paste it on another computer. Turn on sync on both devices on the same LAN, then compare the 6-digit codes before pairing.")).
			MaxWidth(440).FontSize(dsTypeMeta).TextColor(p.textSecondary).TextAlign(ui.Center).Wrap()
		ui.Box(c).Padding(4, 0, 0).Children(func() {
			dsPrimaryButton(c, localized("Turn On & Search Nearby Devices")).OnClick(func() {
				if a.deviceSync != nil {
					a.deviceSync.discoveryOpen = true
				}
				a.setDeviceSyncEnabled(true)
				if a.deviceSync != nil && a.deviceSync.engine != nil {
					a.deviceSync.engine.Rescan()
					a.deviceSync.snapshot = a.deviceSync.engine.Snapshot()
				}
			})
		})
	})
}

func deviceSyncIconBox(c *ui.Context, iconKind string, muted, accent bool) {
	p := snipTickPalette(c)
	bg, border, fg := p.surfaceRecessed, p.hairline, p.textPrimary
	if accent {
		bg, border, fg = p.accentSoft, p.accentBorder, p.accent
	} else if muted {
		fg = p.textTertiary
	}
	ui.Row(c).Size(30, 30).Shrink(0).Radius(dsRadiusSM).Center().Background(bg).Border(1, border).
		AccessHidden(true).Children(func() {
		ui.Icon(c, deviceIconSVG(iconKind)).Size(17, 17).TextColor(fg)
	})
}

func deviceSyncStatusPill(c *ui.Context, enabled bool, dev deviceSyncPeerView) {
	p := snipTickPalette(c)
	switch {
	case !enabled:
		dsStatusPill(c, localized("Off"), dsToneNeutral, false, true, false)
	case dev.Paused:
		fg, bg, border := p.toneColors(dsToneWarning)
		ui.Row(c).Height(dsStatusPillHeight).Shrink(0).Padding(0, 8).Gap(5).Radius(dsRadiusPill).
			AlignItems(ui.Center).Background(bg).Border(1, border).Children(func() {
			ui.Icon(c, iconSyncPause).Size(10, 10).TextColor(fg).AccessHidden(true)
			ui.Text(c, localized("Paused")).FontSize(dsTypeBadge).FontWeight(550).TextColor(fg).SingleLine()
		})
	case dev.Status == devicePeerOnline:
		dsStatusPill(c, localized("Online"), dsToneSuccess, false, true, false)
	case dev.Status == devicePeerReconnecting:
		fg, bg, border := p.toneColors(dsToneAccent)
		ui.Row(c).Height(dsStatusPillHeight).Shrink(0).Padding(0, 8).Gap(5).Radius(dsRadiusPill).
			AlignItems(ui.Center).Background(bg).Border(1, border).Children(func() {
			if c.Preferences().ReduceMotion {
				ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(fg).AccessHidden(true)
			} else {
				ui.Spinner(c).Size(11, 11).TextColor(fg).AccessHidden(true)
			}
			ui.Text(c, localized("Reconnecting…")).FontSize(dsTypeBadge).FontWeight(550).TextColor(fg).SingleLine()
		})
	default:
		dsStatusPill(c, localized("Offline"), dsToneNeutral, false, true, false)
	}
}

func deviceSyncPeerSubtitle(enabled bool, dev deviceSyncPeerView) string {
	switch {
	case !enabled:
		return localized("Sync is off; will reconnect automatically when turned on")
	case dev.Paused:
		return localized("Two-way sync paused with this device (neither sending nor receiving)")
	case dev.Status == devicePeerOnline:
		return localized("Direct LAN connection · Silent two-way sync active")
	case dev.Status == devicePeerReconnecting:
		return localized("Back on the same LAN, reconnecting automatically…")
	default:
		return localized("Not on the same LAN or asleep · Reconnects automatically when back")
	}
}

func (a *snipTick) deviceSyncPairedSection(c *ui.Context, snap deviceSyncSnapshot) {
	p := snipTickPalette(c)
	onlineCount := 0
	if snap.Enabled {
		for _, dev := range snap.PairedDevices {
			if !dev.Paused && dev.Status == devicePeerOnline {
				onlineCount++
			}
		}
	}
	meta := fmt.Sprintf(localized("%d saved · Sync is off"), len(snap.PairedDevices))
	if snap.Enabled {
		if len(snap.PairedDevices) == 1 {
			meta = fmt.Sprintf(localized("1 device · %d online"), onlineCount)
		} else {
			meta = fmt.Sprintf(localized("%d devices · %d online"), len(snap.PairedDevices), onlineCount)
		}
	}

	ui.Column(c.Key("paired-group")).Gap(settingsSectionGap).Children(func() {
		ui.Row(c).MinHeight(20).Padding(0, settingsSectionHeaderInset).Gap(8).AlignItems(ui.Center).Children(func() {
			settingsSectionTitle(c, localized("Paired Devices")).Grow(1).MinWidth(0).SingleLine()
			ui.Text(c, meta).FontSize(dsTypeCaption).FontFeatures("tnum").TextColor(p.textTertiary).SingleLine().Shrink(0)
		})
		ui.Column(c).Radius(dsRadiusMD).Background(p.surfaceCard).Border(1, p.hairline).Children(func() {
			for i, dev := range snap.PairedDevices {
				if i > 0 {
					ui.Divider(c).Margin(0, 14).Background(p.hairline)
				}
				device := dev
				isOnline := snap.Enabled && !device.Paused && device.Status == devicePeerOnline
				dimmed := !snap.Enabled || (!device.Paused && device.Status == devicePeerOffline)
				isJustPaired := snap.JustPairedID == device.ID

				row := ui.Row(c.Key(device.ID)).Padding(11, 14).Gap(11).AlignItems(ui.Center)
				if isJustPaired {
					row.Background(p.successSoft)
				}
				if dimmed {
					row.Opacity(0.68)
				}
				row.Children(func() {
					deviceSyncIconBox(c, device.Icon, !isOnline, false)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Row(c).MinWidth(0).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
							ui.Text(c, device.Name).FontSize(dsTypeLabel).FontWeight(600).
								TextColor(p.textPrimary).SingleLine().TruncateMiddle().Shrink(1)
							if isJustPaired {
								dsMetaTag(c, localized("Just Paired"), true)
							}
						})
						ui.Text(c, deviceSyncPeerSubtitle(snap.Enabled, device)).FontSize(dsTypeMeta).
							TextColor(p.textSecondary).Wrap()
					})
					ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
						deviceSyncStatusPill(c, snap.Enabled, device)
						moreBtn := dsGhostButton(c, dsCompactControlHeight, 0).
							Size(dsCompactControlHeight, dsCompactControlHeight).
							Role(ui.RoleMenuButton).
							Label(fmt.Sprintf(localized("More actions for %s"), device.Name))
						dsMenuButton(c, moreBtn, func(menu *ui.Menu) {
							if snap.Enabled {
								pauseLabel := localized("Pause sync with this device")
								nextPaused := true
								if device.Paused {
									pauseLabel = localized("Resume sync with this device")
									nextPaused = false
								}
								if menu.Item(pauseLabel).Chosen() {
									if a.deviceSync != nil && a.deviceSync.engine != nil {
										a.deviceSync.engine.SetPeerPaused(device.ID, nextPaused)
										a.deviceSync.snapshot = a.deviceSync.engine.Snapshot()
									}
								}
								menu.Separator()
							}
							if menu.Item(localized("Unpair…")).Chosen() {
								a.confirmUnpairDevice(device)
							}
						})
						moreBtn.Children(func() {
							ui.Icon(c, dsIconMore).Size(14, 14).TextColor(p.textTertiary)
						})
					})
				})
			}
		})
	})
}

func (a *snipTick) deviceSyncDiscoverySection(c *ui.Context, snap deviceSyncSnapshot) {
	p := snipTickPalette(c)
	ctrl := a.deviceSync
	expanded := len(snap.PairedDevices) == 0 || snap.OutgoingPairing != nil || (ctrl != nil && ctrl.discoveryOpen)
	nearbyCount := len(snap.NearbyDevices)

	if !expanded {
		hint := localized("No new devices found on this LAN")
		if nearbyCount == 1 {
			hint = localized("1 nearby device found")
		} else if nearbyCount > 1 {
			hint = fmt.Sprintf(localized("%d nearby devices found"), nearbyCount)
		}
		addBtn := ui.ButtonBase(c.Key("add-lan-mac")).Role(ui.RoleButton).Label(localized("Add LAN Device")).
			MinHeight(40).Padding(8, 14).Gap(10).Radius(dsRadiusMD).FillWidth().MinWidth(0).
			Justify(ui.SpaceBetween).AlignItems(ui.Center).
			Border(1, p.borderControl).BorderStyle(ui.BorderDashed).
			Cursor(ui.CursorPointer).
			Transition(dsColorTransition(dsDurMicro)).
			Expanded(false).OnClick(func() {
			if ctrl != nil {
				ctrl.discoveryOpen = true
				if ctrl.engine != nil {
					ctrl.engine.Rescan()
					ctrl.snapshot = ctrl.engine.Snapshot()
				}
			}
		})
		bg := p.surfaceCard
		if addBtn.Hovered() {
			bg = p.surfaceRecessed
		}
		addBtn.Background(bg).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconSyncPlus).Size(13, 13).TextColor(p.textPrimary).AccessHidden(true)
				ui.Text(c, localized("Add LAN Device")).FontSize(dsTypeControl).FontWeight(500).
					TextColor(p.textPrimary).SingleLine()
			})
			ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
				if nearbyCount > 0 {
					ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(p.accent).AccessHidden(true)
				}
				ui.Text(c, hint).FontSize(dsTypeCaption).TextColor(p.textTertiary).SingleLine()
			})
		})
		return
	}

	canCollapse := len(snap.PairedDevices) > 0 && snap.OutgoingPairing == nil
	cardBg, cardBorder := p.surfaceCard, p.hairline
	if snap.OutgoingPairing != nil {
		cardBg = p.surfaceCard.Mix(p.accent, 0.045)
		cardBorder = p.accentBorder
	}

	ui.Column(c.Key("discovery-group")).Gap(settingsSectionGap).
		Transition(dsDisclosureTransition(c.Preferences().ReduceMotion)).Children(func() {
		ui.Row(c).MinHeight(22).Padding(0, settingsSectionHeaderInset).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				settingsSectionTitle(c, localized("Nearby Devices on This LAN")).SingleLine().Shrink(1)
				if snap.Scanning {
					ui.Row(c).Height(dsMetaTagHeight).Shrink(0).Padding(0, 7).Gap(4).Radius(dsRadiusXS).
						AlignItems(ui.Center).Background(p.accentSoft).Children(func() {
						if !c.Preferences().ReduceMotion {
							ui.Spinner(c).Size(9, 9).TextColor(p.accent).AccessHidden(true)
						}
						ui.Text(c, localized("Searching…")).FontSize(dsTypeBadge).FontWeight(500).
							TextColor(p.accent).SingleLine()
					})
				} else {
					dsMetaTag(c, fmt.Sprintf(localized("%d found"), nearbyCount), nearbyCount > 0)
				}
			})
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				dsGhostButton(c, 24, 7).Gap(4).Disabled(snap.Scanning).Label(localized("Rescan")).OnClick(func() {
					if ctrl != nil && ctrl.engine != nil {
						ctrl.engine.Rescan()
						ctrl.snapshot = ctrl.engine.Snapshot()
					}
				}).Children(func() {
					ui.Icon(c, iconSyncRefresh).Size(12, 12).TextColor(p.textSecondary).AccessHidden(true)
					ui.Text(c, localized("Rescan")).FontSize(11.5).FontWeight(500).TextColor(p.textSecondary).SingleLine()
				})
				if canCollapse {
					aiCatalogCollapseButton(c, func() {
						if ctrl != nil {
							ctrl.discoveryOpen = false
						}
					})
				}
			})
		})

		ui.Column(c).Radius(dsRadiusMD).Background(cardBg).Border(1, cardBorder).Children(func() {
			if nearbyCount == 0 && snap.OutgoingPairing == nil {
				ui.Column(c).Padding(18, 14).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, localized("No unpaired devices found on this LAN")).FontSize(dsTypeLabel).FontWeight(500).
						TextColor(p.textPrimary).TextAlign(ui.Center)
					ui.Text(c, localized("Make sure the other device is on the same Wi-Fi or LAN and has “LAN Device Sync” turned on in SnipTick Settings.")).
						MaxWidth(440).FontSize(dsTypeCaption).TextColor(p.textTertiary).TextAlign(ui.Center).Wrap()
				})
				return
			}

			// Render nearby peers plus any active outgoing pairing target if it momentarily disappeared from browse.
			peers := slices.Clone(snap.NearbyDevices)
			if snap.OutgoingPairing != nil && !slices.ContainsFunc(peers, func(n deviceSyncNearbyView) bool { return n.ID == snap.OutgoingPairing.PeerID }) {
				peers = append([]deviceSyncNearbyView{{
					ID:   snap.OutgoingPairing.PeerID,
					Name: snap.OutgoingPairing.PeerName,
					Icon: snap.OutgoingPairing.PeerIcon,
				}}, peers...)
			}

			for i, peer := range peers {
				if i > 0 {
					ui.Divider(c).Margin(0, 14).Background(p.hairline)
				}
				target := peer
				isPairingThis := snap.OutgoingPairing != nil && snap.OutgoingPairing.PeerID == target.ID
				inProgress := isPairingThis && snap.OutgoingPairing.State == devicePairingVerifying
				otherPairingActive := snap.OutgoingPairing != nil && !isPairingThis

				ui.Row(c.Key("nearby-"+target.ID)).Padding(11, 14).Gap(11).AlignItems(ui.Center).Children(func() {
					deviceSyncIconBox(c, target.Icon, false, isPairingThis)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Row(c).MinWidth(0).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
							ui.Text(c, target.Name).FontSize(dsTypeLabel).FontWeight(600).
								TextColor(p.textPrimary).SingleLine().TruncateMiddle().Shrink(1)
							if inProgress && len(snap.OutgoingPairing.Code) == 6 {
								dsMetaTag(c, localized("Verifying"), true)
							}
						})
						if !isPairingThis {
							ui.Text(c, localized("Same LAN · Ready to pair")).FontSize(dsTypeMeta).
								TextColor(p.textSecondary).SingleLine()
						}
					})
					if inProgress {
						dsCompactButton(c, localized("Cancel")).OnClick(func() {
							if ctrl != nil && ctrl.engine != nil {
								ctrl.engine.CancelPairing()
								ctrl.snapshot = ctrl.engine.Snapshot()
							}
						})
					} else if !isPairingThis {
						dsCompactPrimaryButton(c, localized("Pair")).Disabled(otherPairingActive).OnClick(func() {
							if ctrl != nil && ctrl.engine != nil {
								_ = ctrl.engine.StartPairing(target.ID)
								ctrl.snapshot = ctrl.engine.Snapshot()
							}
						})
					}
				})

				if isPairingThis {
					a.deviceSyncOutgoingPairingWell(c, snap, *snap.OutgoingPairing)
				}
			}
		})
	})
}

func deviceSyncCodeStage(c *ui.Context, code, caption string) {
	p := snipTickPalette(c)
	ui.Column(c).Padding(13, 12).Gap(8).AlignItems(ui.Center).Radius(dsRadiusSM).
		Background(p.surfaceRecessed).Border(1, p.hairline).Children(func() {
		if len(code) != 6 {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if !c.Preferences().ReduceMotion {
					ui.Spinner(c).Size(13, 13).TextColor(p.accent).AccessHidden(true)
				}
				ui.Text(c, localized("Establishing encrypted direct session…")).FontSize(12).TextColor(p.textSecondary)
			})
			return
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Justify(ui.Center).
			Label(fmt.Sprintf(localized("6-digit verification code %s %s"), code[:3], code[3:])).Children(func() {
			for idx := 0; idx < 6; idx++ {
				if idx == 3 {
					ui.Box(c).Width(10).Height(1).AccessHidden(true)
				}
				digit := code[idx : idx+1]
				ui.Box(c).Size(34, 42).Center().Radius(dsRadiusSM).
					Background(p.surfaceCard).Border(1, p.borderControl).
					Shadow(0, 1, 2, 0, p.shadowContact).Children(func() {
					ui.Text(c, digit).Font(dsFontMono).FontSize(21).FontWeight(600).
						FontFeatures("tnum").TextColor(p.textPrimary).SingleLine()
				})
			}
		})
		ui.Text(c, caption).FontSize(dsTypeCaption).TextColor(p.textSecondary).TextAlign(ui.Center).Wrap()
	})
}

func deviceSyncDualConfirmTrack(c *ui.Context, localName, peerName string, localConfirmed, remoteConfirmed bool) {
	p := snipTickPalette(c)
	renderNode := func(name string, confirmed, isRemote bool) {
		bg, border := p.surfaceRecessed, p.hairline
		stateColor := p.textTertiary
		stateText := localized("Waiting for you")
		if isRemote {
			stateText = localized("Waiting for peer")
		}
		if confirmed {
			bg, border, stateColor = p.successSoft, p.successBorder, p.success
			if isRemote {
				stateText = localized("Peer confirmed")
			} else {
				stateText = localized("Confirmed")
			}
		}
		ui.Row(c).Grow(1).Basis(0).MinWidth(0).Padding(7, 10).Gap(6).Radius(dsRadiusSM).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).
			Background(bg).Border(1, border).
			Transition(dsColorTransition(dsDurFast)).Children(func() {
			ui.Text(c, name).FontSize(11.5).FontWeight(500).TextColor(p.textPrimary).
				SingleLine().TruncateMiddle().Shrink(1)
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				if confirmed {
					ui.Icon(c, iconCheck).Size(11, 11).TextColor(stateColor).AccessHidden(true)
				} else if isRemote && !c.Preferences().ReduceMotion {
					ui.Spinner(c).Size(10, 10).TextColor(p.textTertiary).AccessHidden(true)
				}
				ui.Text(c, stateText).FontSize(11).FontWeight(550).TextColor(stateColor).SingleLine()
			})
		})
	}

	width, _ := c.Size()
	localLabel := fmt.Sprintf(localized("This Device (%s)"), localName)
	if width < 640 {
		ui.Column(c).Gap(8).Children(func() {
			renderNode(localLabel, localConfirmed, false)
			renderNode(peerName, remoteConfirmed, true)
		})
		return
	}
	ui.Row(c).Gap(8).Children(func() {
		renderNode(localLabel, localConfirmed, false)
		renderNode(peerName, remoteConfirmed, true)
	})
}

func (a *snipTick) deviceSyncOutgoingPairingWell(c *ui.Context, snap deviceSyncSnapshot, pair deviceSyncPairingView) {
	p := snipTickPalette(c)
	ctrl := a.deviceSync
	well := ui.Column(c.Key("outgoing-well")).Margin(0, 12, 12, 12).Padding(13, 14).Gap(11).
		Radius(9).Background(p.surfaceCard).Border(1, p.accentBorder).
		Shadow(0, 2, 10, -4, p.shadowContact).
		Transition(dsDisclosureTransition(c.Preferences().ReduceMotion))

	well.Children(func() {
		if pair.State == devicePairingRejected || pair.State == devicePairingFailed {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, localized("Pairing Incomplete")).FontSize(12.5).FontWeight(600).TextColor(p.warning)
				msg := fmt.Sprintf(localized("“%s” cancelled or didn’t confirm the 6-digit code. Make sure the device is nearby and try again."), pair.PeerName)
				if pair.State == devicePairingFailed {
					msg = fmt.Sprintf(localized("Couldn’t connect to “%s”. Check that both devices are on the same LAN. If retrying fails, close this request and start pairing from the other device."), pair.PeerName)
				}
				ui.Text(c, msg).FontSize(dsTypeMeta).TextColor(p.textSecondary).Wrap()
			})
			ui.Row(c).Gap(6).Justify(ui.End).Children(func() {
				dsCompactButton(c, localized("Close")).OnClick(func() {
					if ctrl != nil && ctrl.engine != nil {
						ctrl.engine.CancelPairing()
						ctrl.snapshot = ctrl.engine.Snapshot()
					}
				})
				dsCompactPrimaryButton(c, localized("Retry Pairing")).OnClick(func() {
					if ctrl != nil && ctrl.engine != nil {
						ctrl.engine.CancelPairing()
						_ = ctrl.engine.StartPairing(pair.PeerID)
						ctrl.snapshot = ctrl.engine.Snapshot()
					}
				})
			})
			return
		}

		ui.Row(c).Gap(10).AlignItems(ui.Start).Justify(ui.SpaceBetween).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, localized("Verify 6-Digit Code on Both Devices")).FontSize(12.5).FontWeight(600).
					TextColor(p.textPrimary)
				ui.Text(c, fmt.Sprintf(localized("Check that “%s” shows the same code, then confirm on both devices."), pair.PeerName)).
					FontSize(dsTypeMeta).TextColor(p.textSecondary).Wrap()
			})
			aiInlineCancelButton(c, func() {
				if ctrl != nil && ctrl.engine != nil {
					ctrl.engine.CancelPairing()
					ctrl.snapshot = ctrl.engine.Snapshot()
				}
			})
		})

		deviceSyncCodeStage(c, pair.Code, localized("One-time direct pairing code · Creates an encrypted direct connection once both sides confirm"))
		deviceSyncDualConfirmTrack(c, snap.LocalName, pair.PeerName, pair.LocalConfirmed, pair.RemoteConfirmed)

		ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().Children(func() {
			ui.Text(c, localized("Direct peer-to-peer pairing without relay")).FontSize(dsTypeCaption).
				TextColor(p.textTertiary)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				dsCompactButton(c, localized("Cancel")).OnClick(func() {
					if ctrl != nil && ctrl.engine != nil {
						ctrl.engine.CancelPairing()
						ctrl.snapshot = ctrl.engine.Snapshot()
					}
				})
				confirmLabel := localized("Codes Match, Pair")
				if pair.LocalConfirmed {
					confirmLabel = localized("Confirmed, waiting for peer…")
				}
				dsCompactPrimaryButton(c, confirmLabel).Disabled(pair.LocalConfirmed || len(pair.Code) != 6).OnClick(func() {
					if ctrl != nil && ctrl.engine != nil {
						_ = ctrl.engine.ConfirmPairing()
						ctrl.snapshot = ctrl.engine.Snapshot()
					}
				})
			})
		})
	})
}

func (a *snipTick) deviceSyncIncomingBanner(c *ui.Context, snap deviceSyncSnapshot, req deviceSyncPairingView) {
	p := snipTickPalette(c)
	ctrl := a.deviceSync
	ui.Column(c.Key("incoming-pairing")).Padding(13, 14).Gap(11).Radius(dsRadiusMD).
		Background(p.surfaceCard.Mix(p.accent, 0.055)).Border(1, p.accentBorder).
		Transition(dsDisclosureTransition(c.Preferences().ReduceMotion)).Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				dsMetaTag(c, localized("Pairing Request"), true)
				ui.Text(c, fmt.Sprintf(localized("“%s” wants to pair with this device"), req.PeerName)).
					FontSize(12.5).FontWeight(600).TextColor(p.textPrimary).Wrap()
			})
			ui.Text(c, localized("Verify that both devices show the same 6-digit code, then confirm on both devices to start direct two-way sync.")).
				FontSize(dsTypeMeta).TextColor(p.textSecondary).Wrap()
		})

		deviceSyncCodeStage(c, req.Code, localized("Effective once both devices confirm the same 6-digit code"))
		deviceSyncDualConfirmTrack(c, snap.LocalName, req.PeerName, req.LocalConfirmed, req.RemoteConfirmed)

		ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().Children(func() {
			ui.Text(c, localized("Direct peer-to-peer pairing without relay")).FontSize(dsTypeCaption).
				TextColor(p.textTertiary)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				dsCompactButton(c, localized("Decline")).OnClick(func() {
					if ctrl != nil && ctrl.engine != nil {
						ctrl.engine.CancelPairing()
						ctrl.snapshot = ctrl.engine.Snapshot()
					}
				})
				confirmLabel := localized("Codes Match, Pair")
				if req.LocalConfirmed {
					confirmLabel = localized("Confirmed, waiting for peer…")
				}
				dsCompactPrimaryButton(c, confirmLabel).Disabled(req.LocalConfirmed || len(req.Code) != 6).OnClick(func() {
					if ctrl != nil && ctrl.engine != nil {
						_ = ctrl.engine.ConfirmPairing()
						ctrl.snapshot = ctrl.engine.Snapshot()
					}
				})
			})
		})
	})
}

func (a *snipTick) deviceSyncRulesSection(c *ui.Context) {
	p := snipTickPalette(c)
	type syncRule struct {
		icon  *ui.SVG
		title string
		body  string
	}
	rules := []syncRule{
		{
			icon:  iconSyncClipboard,
			title: localized("Only SnipTick clipboard items"),
			body:  localized("Automatically syncs screenshots, re-copies, OCR text, and color values both ways. Regular system copies are never synced."),
		},
		{
			icon:  iconSyncShield,
			title: localized("Silent receive to clipboard only"),
			body:  localized("Received items are written directly to the clipboard with no notifications, previews, Recent Captures entries, or disk writes."),
		},
		{
			icon:  iconSyncDirect,
			title: localized("Independent direct links, no relay"),
			body:  localized("Each paired device connects directly and can be paused individually. Received items are never forwarded to other devices."),
		},
		{
			icon:  iconSyncLAN,
			title: localized("Auto-reconnect without backfill"),
			body:  localized("Devices go offline when leaving the LAN or sleeping and reconnect automatically on return, without replaying missed items."),
		},
	}

	renderRule := func(r syncRule) {
		ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(8).AlignItems(ui.Start).Children(func() {
			ui.Row(c).Size(18, 18).Shrink(0).Radius(5).Center().Background(p.surfaceMeta).
				MarginTop(1).AccessHidden(true).Children(func() {
				ui.Icon(c, r.icon).Size(12, 12).TextColor(p.textSecondary)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, r.title).FontSize(12).FontWeight(600).TextColor(p.textPrimary).Wrap()
				ui.Text(c, r.body).FontSize(dsTypeCaption).TextColor(p.textSecondary).Wrap()
			})
		})
	}

	ui.Column(c.Key("rules-group")).Gap(settingsSectionGap).Children(func() {
		settingsSectionTitle(c, localized("How Sync Works")).Padding(0, settingsSectionHeaderInset)
		width, _ := c.Size()
		ui.Column(c).Padding(11, 14).Gap(10).Radius(dsRadiusMD).Background(p.surfaceCard).Border(1, p.hairline).Children(func() {
			if width < 660 {
				for _, r := range rules {
					renderRule(r)
				}
				return
			}
			for i := 0; i < len(rules); i += 2 {
				ui.Row(c.Key(i)).Gap(16).AlignItems(ui.Start).Children(func() {
					renderRule(rules[i])
					if i+1 < len(rules) {
						renderRule(rules[i+1])
					}
				})
			}
		})
	})
}
