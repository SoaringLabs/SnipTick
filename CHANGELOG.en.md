# Changelog

[简体中文更新记录](CHANGELOG.md)

For the GitHub release description, use the [release body template](docs/release-notes-template.md) and take the English notes from the matching version below.

## v0.8.0 (Build 14)

SnipTick is now available for Windows and Mac. Both platforms share version 0.8.0.

### New

- **Windows · Capture and annotate.** Press Alt + Shift + 4 to select a region or click a highlighted window. Scroll to capture a long page, then annotate it before copying.
- **Windows · Find and reuse screenshots.** Pin images, recognize text offline and search today’s captures.
- **Device Sync.** Pair trusted devices on the same local network to share SnipTick screenshots, recognized text and color values. Sync is off by default.

### Improved

- **macOS** Move or resize a selection after adding markup. Annotate a stitched screenshot before exporting it.
- **macOS** Hovering over a Settings sidebar item now highlights just its icon.

## v0.6.2 (Build 13) · 2026-12-26

Scrolling capture now warns you more reliably when the page jumps.

### Improved

- Fixed a missed alignment warning when scrolling quickly past repeated content, such as a list of similar cards.
- Made the double-headed arrow easier to recognize in the markup toolbar.
- Smoothed the transition between appearance options in Settings.
- Refreshed the in-app update window to make release notes easier to read.

## v0.6.1 (Build 12) · 2026-12-24

Adjust arrows and other annotations without redrawing them.

### New

- **Arrows, lines and a freehand pen.** Point to a detail with a single or double-headed arrow, draw a straight line, or sketch directly on the screenshot.
- **Editable annotations.** Select a mark to move, resize or restyle it. Drag an arrow’s endpoint to change its direction, or press ⌘Z to undo an edit.

### Improved

- The selection toolbar is simpler. To pin a screenshot, use the floating preview or Recent Screenshots.
- OCR better preserves spaces before command-line options, so copied commands need fewer corrections.
- SnipTick uses less memory when handling screenshots and preparing images for AI services.
- Apple silicon and Intel Macs now get smaller, separate installers and updates. Existing users can update in the app.

## v0.6.0 (Build 11) · 2026-12-22

Translate text in images and other places where you can’t select the words directly.

### New

- **Screenshot translation.** Connect and verify an AI provider in Settings, choose a target language, then use a global shortcut to select an area of the screen.
- **Compare and pin.** Read the original and translation in the same window, copy the translation, or pin the window for reference. New windows remember your Compare setting.
- **Send Text Only.** By default, SnipTick sends locally recognized text to your AI provider and falls back to the selected image if recognition fails. Turn on Send Text Only to stop instead of sending an image.

### Improved

- Improved recognition of mixed-language text and reduced the wait for translations.
- Long translations are easier to read across displays. Controls now line up across Settings pages.

## v0.5.3 (Build 10) · 2026-12-20

Make recent screenshots safer to manage, and make the app's small moments feel a little more alive.

### New

- **Clear all recent screenshots.** Confirm before removing the complete recent-capture history.

### Improved

- Animated Kubai icons now appear consistently in Settings, recent captures, and screenshot previews.
- Region capture handles edge-triggered input more reliably, including when capture state changes near a screen edge.

## v0.5.2 (Build 9) · 2026-12-15

Keep a screenshot on top while you work, or copy a color without taking a screenshot.

### New

- **Pin screenshots.** Choose Pin and Copy to keep a screenshot in a floating window. Move and resize each pin independently, hide them all with a shortcut, or hide them automatically during capture.
- **Pick a screen color.** Before dragging a selection, hover over a pixel and press the key shown in the magnifier to copy its color. Press Tab to switch between HEX, RGB and HSL.
- **Choose a preview corner.** Pick any screen corner in Settings. Previews already on screen move there too.

### Improved

- A single setting now controls whether you can drag images out as files.
- Capture animations respect Reduce Motion. The settings window adapts to narrower widths, and the copy confirmation stays visible even when the clipboard is slow.

## v0.5.1 (Build 8) · 2026-12-14

Capture a long page in one image, then find it later by searching for words you remember.

### New

- **Scrolling screenshots.** Select a region, choose Scrolling Screenshot before adding markup, and scroll down inside the frame. Watch the live preview grow, then finish to capture one long image.
- **Search Recent Captures.** Find today’s screenshots by the text inside them. Text recognition runs on your Mac.
- **More save formats.** Choose PNG, JPEG, TIFF, or WebP in Settings, or switch formats when saving an individual screenshot.

### Improved

- Move a selected region or drag its edges and corners to resize it before adding markup. Pixel dimensions stay visible as you select, adjust, and annotate.
- Removed the instruction banner at the top of the screen and updated the capture toolbars with consistent SF Symbols.

## v0.5.0 (Build 7) · 2026-12-11

Add text to screenshots, find captures from earlier today, and capture the screen as it looked when you pressed the shortcut.

### New

- **Text annotations.** Add and edit text directly in the selection, search local fonts, and adjust the style before saving.
- **Recent Captures.** Open today's screenshots from the menu bar to view, copy, save, or delete them. The history stays on your Mac and clears at local midnight.
- **Appearance.** Follow the system appearance or choose light or dark in the redesigned Settings.

### Improved

- SnipTick freezes the screen when capture starts, so menus and other changing content stay in place while you select.
- The screenshot toolbar aligns with the selection's lower-right edge when space allows.
- PNG encoding uses less peak memory for large screenshots while preserving image quality.
- Switch AI models after verifying a connection, or return to automatic selection.
- The update window shows release notes in the app's language. Update checks use a dedicated release manifest.

## v0.4.0 (Build 6) · 2026-12-08

- **Screenshot redaction.** Add mosaic or solid masks before capture, or use on-device text recognition to find common sensitive details. If AI Auto-Redaction is enabled and an AI connection is verified, using the redaction tool also sends the current selection to that service for additional suggestions.
- **Double-tap shortcuts.** Set a double tap of a modifier key to start a capture. Existing key combinations still work.
- Set a default folder for PNGs, with the option to choose a different location when saving.
- Resize the redesigned Settings window, configure AI connections, and let SnipTick select an image-capable model. The Settings window can now be captured too.
- The Universal installer works on Apple silicon and Intel Macs. Open the redesigned DMG and drag SnipTick into Applications.

## v0.3.1 (Build 5) · 2026-12-06

- SnipTick checks for updates once at launch. You can also check manually in Settings.
- When an update is available, its release notes open in the app's language. Click Update to download and install it and restart automatically.
- Settings groups related options together and includes a link to the SnipTick website.
- Region captures preserve native window shadows on macOS 26 and later.
- Open the new DMG installer and drag SnipTick into Applications.

## v0.3.0 (Build 4) · 2026-12-05

SnipTick's first open-source release. Requires macOS 14.2 or later on Apple silicon (arm64).

- Use one shortcut to capture a region or a window. Improved the selection guide, capture performance, and pixel alignment on Retina displays.
- Draw multiple rectangles and ellipses during capture, customize their styles, and undo each annotation.
- Copy again, save as PNG, drag out, pin, and zoom in from the preview. Hovering pauses dismissal.
- Recognize English and Chinese text on your Mac, then edit and copy it alongside the original screenshot.
- Switch between English and Simplified Chinese, launch at login, play a capture sound, and check for updates manually.

## v0.2.0 (Build 2) · 2026-12-03

SnipTick's first GitHub release. Requires macOS 14.2 or later on Apple silicon (arm64). The ZIP is ad hoc signed and was not notarized by Apple.

- Capture a region or a window from the menu bar. The default shortcut is `⌥⇧4` and can be changed in Settings.
- Hold Space to move the selection. Window captures keep the title bar and omit the system shadow.
- Captures copy to the clipboard as PNG. Scroll, copy again, or remove the image in the preview.
- Check screen recording permission in Settings, and view the app version and build in About SnipTick.
