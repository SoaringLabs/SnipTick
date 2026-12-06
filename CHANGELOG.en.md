# Changelog

[简体中文更新记录](CHANGELOG.md)

In the GitHub release description, put the current version's notes under the level-two headings `## English` and `## 简体中文`. SnipTick reads the section that matches its interface language. Use level-three or deeper headings inside each section.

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
