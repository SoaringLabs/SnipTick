<div align="center">

**English** · [简体中文](README.zh-CN.md)

<img src="assets/logo.png" width="96" height="96" alt="SnipTick app icon">

# SnipTick

**Fast, lightweight screenshots for Mac.**

Press <kbd>⌥⇧4</kbd> to freeze the screen and capture a region or window. Annotate with shapes or text, redact sensitive details, revisit today’s captures, pin a preview, or extract text. Press Return to copy the full-resolution image.

[**Download for Mac**](https://github.com/SoaringLabs/SnipTick/releases/latest) · [Website](https://sniptick.soaring-labs.com/) · [Quick start](#quick-start) · [Changelog](CHANGELOG.en.md)

<sub>macOS 13.0+ · Apple silicon and Intel · [MIT License](LICENSE)</sub>

</div>

<p align="center">
  <img src="docs/images/readme-cover-en.png" width="780" alt="SnipTick capturing a region on macOS with a dimmed overlay, pixel dimension badge, crosshair, and floating markup and copy toolbar">
</p>

## Quick start

1. **Install.** Download the DMG for your Mac (Apple silicon or Intel) from [GitHub Releases](https://github.com/SoaringLabs/SnipTick/releases/latest), open it, and drag `SnipTick.app` into Applications. Use the DMG on macOS 13 Ventura. On macOS 14 Sonoma or later, you can also install with [Homebrew](https://github.com/SoaringLabs/homebrew-tap).

   ```sh
   brew install --cask soaringlabs/tap/sniptick
   ```

   Open SnipTick from Applications and grant Screen Recording access when prompted on your first capture.
2. **Select.** Press `⌥⇧4`, then drag over a region or click a highlighted window. You can also choose **Screenshot** from the menu bar.
3. **Paste.** Press `Return` or click the checkmark to copy the full-resolution PNG. Use `⌘V` to paste it into a chat, document, or issue.

## Markup, redaction, previews, recent captures, and OCR

- **Mark up with shapes and text.** Draw rectangles or ellipses, or add inline text directly inside the selection with searchable local fonts and adjustable size and color. Each tool remembers its last style.
- **Hide sensitive details.** Choose **Redact** in the capture toolbar, select a mosaic or solid mask, and drag over the details you want to hide. On-device text recognition can suggest areas to cover. Review the masks, then press Return to copy the result. [How AI-assisted redaction handles your selection](https://sniptick.soaring-labs.com/guide/#redact)
- **Work from the preview.** The preview appears on the display you captured. Copy the image again, save a full-resolution PNG, or drag the thumbnail into an app that accepts images. Hover to pause the timer or click the thumbnail to zoom in.
- **Pin screenshots for comparison.** Pin from the selection toolbar, preview card, or Recent Captures. Hover and drag the top handle to move a pin. Drag the image itself to export it. Resize with a corner, scroll wheel, or pinch. Double-click to switch between actual pixels and the default size. Hold <kbd>⌥</kbd> while moving to disable snapping.
- **Drag images as files.** Screenshot settings enable **Allow Dragging Images as Files** by default for previews, pins, Recent Captures, and large image views. When a zoomed image can pan, hold <kbd>⌘</kbd> to drag it as a file. Turn the setting off to move a pin by dragging anywhere on the image or swipe a preview thumbnail to dismiss it.
- **Manage pins.** Hide, show, or close all pins from the menu bar. Screenshot settings let you assign a visibility shortcut and choose whether to hide pins during capture. Pins survive midnight history cleanup and close when you quit.
- **Reopen today’s captures.** Open **Recent Captures** from the menu bar to inspect, copy, save, or delete screenshots taken earlier today. History stays on your Mac and clears automatically at local midnight.
- **Copy text from an image.** Choose **Recognize Text** in the capture toolbar to review and edit the result beside the screenshot. Choose **Copy Text** in the preview menu to copy it directly. Recognition for English and Simplified Chinese runs on your Mac. [Read the screenshot OCR guide](https://sniptick.soaring-labs.com/guide/#ocr)

<details>
<summary>See the preview card and text recognition window</summary>

<p align="center">
  <img src="docs/images/webhook-preview.png" width="360" alt="SnipTick preview card with an annotated example and pin, copy, and save controls">
</p>

<p align="center">
  <img src="docs/images/webhook-text.png" width="640" alt="SnipTick showing the original capture beside editable English and Simplified Chinese recognition results">
</p>

</details>

## Tips

- SnipTick freezes the screen when capture starts, so open menus and dynamic content stay in place while you select. Hold `Space` while dragging to move the selection.
- Press `⌘Z` to undo the last mark. Press `Esc` or right-click to cancel the capture.
- Open the preview card’s More menu to open the image in macOS Preview or show the system share menu.
- In Settings, you can change the capture shortcut (key combination or double-tap modifier), default save folder, interface language, and appearance (System, Light, or Dark), switch verified AI models manually, toggle capture sound and launch at login, and check for updates.
- If macOS asks you to reopen SnipTick after granting permission, quit it from the menu bar and open it again.

## Build from source

Requires Go 1.27.3 or later and the Xcode command-line tools.

```sh
go test ./...
./scripts/run-dev.sh
```

The script builds from your checkout, verifies the signature, and restarts `~/Applications/SnipTick Dev.app`. The Dev app keeps its own settings and Screen Recording permission. Its default shortcut is `⌃⌥⇧4`.

<details>
<summary>Build outputs and signing</summary>

- Run `./scripts/build.sh` to build the app bundle in `dist/Builds.noindex`.
- The script uses the sole valid Apple Development signing identity in your keychain. Override it with `SNIPTICK_SIGN_IDENTITY` or a local `.sniptick-signing-identity` file.
- Without a development certificate, run `SNIPTICK_SIGN_IDENTITY=- ./scripts/build.sh` to make an ad hoc build. macOS may ask for Screen Recording permission again after a rebuild.
- Run `./scripts/build.sh prod arm64` or `./scripts/build.sh prod amd64` to build `SnipTick.app` signed with Developer ID Application. Override the release identity with `SNIPTICK_RELEASE_SIGN_IDENTITY`.
- After the production build, run `uv run --script scripts/build-dmg.py dist/Builds.noindex/<arch>/SnipTick.app` to create and verify a drag-to-install DMG in `dist/`. Sign and notarize the DMG before distributing it.

</details>

## License

Licensed under the [MIT License](LICENSE). Third-party license notices are in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
