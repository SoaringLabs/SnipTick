<div align="center">

**English** · [简体中文](README.zh-CN.md)

<img src="assets/logo.png" width="96" height="96" alt="SnipTick app icon">

# SnipTick

**Fast, lightweight screenshots for Mac and Windows.**

Press <kbd>⌥⇧4</kbd> on Mac or <kbd>Alt + Shift + 4</kbd> on Windows to freeze the screen. Capture a window, scroll through a long page, or draw an arrow and paste the result. Translate text you can’t select and pin screenshots side by side.

[**Download for Mac**](https://github.com/SoaringLabs/SnipTick/releases/latest) · [**Download for Windows**](https://github.com/SoaringLabs/SnipTick/releases/latest) · [Windows setup](docs/windows.md) · [Website](https://sniptick.soaring-labs.com/) · [User guide](https://sniptick.soaring-labs.com/guide/) · [Changelog](CHANGELOG.en.md)

<sub>macOS 13+ · Windows 10 (2004) and later · [MIT License](LICENSE)</sub>

</div>

<p align="center">
  <img src="docs/images/readme-cover-en.png" width="780" alt="A selected arrow points to the roofline in an architectural poster, with the SnipTick capture toolbar below">
</p>

## Quick start on Windows

Run the **x64** installer for Intel or AMD PCs, or **ARM64** for Windows on Arm. Open SnipTick from Start, press `Alt + Shift + 4` and drag to select a region. Press `Enter` to copy and `Ctrl + V` to paste. Right-click the notification area icon for settings. [Windows installation and ZIP instructions](docs/windows.md#install)

## Quick start on Mac

1. **Install.** Open Apple menu → About This Mac. In [Releases](https://github.com/SoaringLabs/SnipTick/releases/latest), choose the DMG labeled **Apple-Silicon** for an Apple M-series chip or **Intel** for an Intel processor. Drag SnipTick to Applications. The Update ZIPs are for the in-app updater.
2. **Capture.** Open SnipTick and press `⌥⇧4`. Grant Screen Recording access when prompted and reopen the app if macOS asks. Drag to select a region or click a highlighted window.
3. **Paste.** Press Return to copy a full-resolution PNG, then `⌘V` to paste. To save a file, choose PNG, JPEG, TIFF or WebP from the [floating preview](https://sniptick.soaring-labs.com/guide/#save).

On macOS 14 or later, you can also install with [Homebrew](https://github.com/SoaringLabs/homebrew-tap). On macOS 13, use the DMG.

```sh
brew install --cask soaringlabs/tap/sniptick
```

## Capture and annotate

- **[Scrolling screenshots](https://sniptick.soaring-labs.com/guide/#scroll).** Select a region and choose Scrolling Screenshot before adding marks. Scroll down inside the frame, then annotate the stitched image or finish to copy it.
- **[Editable markup](https://sniptick.soaring-labs.com/guide/#capture).** Draw a line, a single or double-headed arrow, a rectangle or an ellipse. Sketch with the pen or add text in a local font. Select a mark to move, resize or restyle it. Drag an arrow’s endpoint to change its direction.
- **[Redaction](https://sniptick.soaring-labs.com/guide/#redact).** Cover sensitive details with solid blocks or mosaic. Check suggested masks and drag over anything missed before sharing.
- **Color picker.** Before selecting a region, point at a pixel. Press Tab to cycle through HEX, RGB and HSL, then press the key shown in the magnifier to copy the value.

## Read and compare

- **[Screenshot translation](https://sniptick.soaring-labs.com/guide/#translate).** Connect and verify an AI provider in Settings. Select a region and press `⌘T` on Mac or `Ctrl + T` on Windows. Choose a target language, compare paragraphs, copy the translation or pin the window.
- **[Local OCR](https://sniptick.soaring-labs.com/guide/#ocr).** Choose Recognize Text to review and edit the result beside the image. For a quick copy, choose Copy Text from the preview’s More menu.
- **[Pins](https://sniptick.soaring-labs.com/guide/#pins).** Click the pin in the floating preview or Recent Captures. Drag the top bar to move a pin, resize it from a corner or hide all pins from the menu bar or notification area.
- **[Recent Captures](https://sniptick.soaring-labs.com/guide/#recents).** Search today’s screenshots by words in the image. Delete one capture or confirm Clear All. History clears at local midnight. Pins stay until closed or until you quit.

## Paste a screenshot on another computer

Connect both computers to the same local network. In SnipTick, open **Settings → Device Sync** on both computers and turn on LAN sync. On either computer, choose the other device and click **Pair**. Confirm on both computers only if the six-digit codes match. Once both show **Online**, take a SnipTick screenshot on your Mac and press **Ctrl + V** in a Windows app that accepts images. For the reverse direction, paste with **⌘V** on your Mac.

[Pairing and troubleshooting](docs/windows.md#paste-a-mac-screenshot-on-windows)

## Privacy

Capture, annotation, OCR and history search run on your computer without a SnipTick account.

- **Translation** sends locally recognized text to your AI provider. If recognition fails, SnipTick may send the selected image. Turn on **Send Text Only** to stop translation instead.
- **AI Redaction** is on by default and requires a verified connection. When active, choosing Redact sends the selected image to your provider before masking. Turn it off in Settings for local detection only.

[Privacy policy](https://sniptick.soaring-labs.com/privacy/)

## Shortcuts

| Action | Mac | Windows |
| --- | --- | --- |
| Start a capture (customizable in Settings) | `⌥⇧4` | `Alt + Shift + 4` |
| Move the selection while dragging | Hold `Space` | Hold `Space` |
| Undo a markup edit | `⌘Z` | `Ctrl + Z` |
| Translate the selection | `⌘T` | `Ctrl + T` |
| Copy the screenshot | `Return` | `Enter` |
| Cancel the capture | `Esc` | `Esc` |

To start a translation directly, assign a separate [translation shortcut](https://sniptick.soaring-labs.com/guide/#shortcut) in Settings.

## Build from source

For Windows, follow the [x64 and ARM64 build and test instructions](docs/windows.md#build-and-test).

On Mac, install Go 1.27.3 or later and the Xcode command-line tools.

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
- After the production build, run `uv run --script scripts/build-dmg.py dist/Builds.noindex/<arch>/SnipTick.app` to create and verify a drag-to-install DMG in `dist/`. For distribution, follow the [release procedure](docs/releasing.md) to notarize the app and DMG and prepare the updater ZIP.

</details>

## License

Licensed under the [MIT License](LICENSE). Third-party license notices are in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
