<div align="center">
  <h1><img src="docs/images/readme-cover-en.png" width="760" alt="SnipTick. Fast, lightweight screenshots for Mac."></h1>
  <p>An open-source tool for the Mac menu bar. Press <kbd>⌥⇧4</kbd>, select a region or window, and confirm to copy a full-resolution screenshot.</p>
  <p><strong><a href="https://github.com/SoaringLabs/SnipTick/releases/latest">Download for Mac</a></strong> · macOS 14.2+ (Apple silicon) · <a href="README.md">简体中文</a> · <a href="CHANGELOG.en.md">Changelog</a></p>
</div>

## Capture the problem and mark what matters

Say a webhook in staging returns a 504. Capture the diagnostic panel, mark the status and latency, and paste the screenshot into an issue so the next person can see what happened.

| Stage | Action |
| --- | --- |
| **Capture** | Press `⌥⇧4`, then drag to select a region or click a highlighted window. Use the shortcut while a menu is open to capture the menu too. |
| **Mark up** | Highlight details with rectangles or ellipses. Each shape remembers its last stroke color and width. |
| **Confirm** | Press `Return` or click the checkmark. SnipTick copies the annotated PNG at full resolution and shows a preview on the display you captured. |

<p align="center">
  <img src="docs/images/webhook-capture.png" width="640" alt="SnipTick capturing a Billing Webhook card with a blue ellipse around 504 Timeout, a red rectangle around the latency row, and the floating markup and style toolbars below">
</p>

## Work from the preview

<p align="center">
  <img src="docs/images/webhook-preview.png" width="360" alt="SnipTick floating preview card showing the annotated Billing Webhook screenshot, pin and countdown close controls, pixel dimensions, and Copy, Save, and More buttons">
</p>

- Copy again, save a full-resolution PNG, or drag the thumbnail into an issue, chat, or document that accepts images.
- Hover to pause the timer, pin the card to keep it on screen, or click the thumbnail to open the full-size viewer, where you can zoom and pan.
- Open the `•••` menu for **Copy Text**, **Open in Preview**, or **Share…**.

## Local text recognition

Need the request ID to search your logs? Copy it from the screenshot. macOS recognizes Simplified Chinese and English on your device.

- Click **Recognize Text** in the capture toolbar to review the result beside the screenshot. Edit the text and copy a selection, or click **Copy All**.
- Choose **Copy Text** from the preview card's `•••` menu to place recognized text directly onto the clipboard.

![SnipTick Screenshot Text window showing the Billing Webhook capture on the left and editable English and Simplified Chinese recognized text with a Copy All button on the right](docs/images/webhook-text.png)

## Install

1. Download the Apple silicon (`arm64`) ZIP from [GitHub Releases](https://github.com/SoaringLabs/SnipTick/releases/latest).
2. Unzip it, move `SnipTick.app` to Applications, and open it. Press `⌥⇧4` or choose **Screenshot** from the menu bar.
3. Grant Screen Recording access in System Settings on your first capture. Quit SnipTick from the menu bar and reopen it if macOS asks.

Settings let you change the capture shortcut, toggle the capture sound and launch at login, switch between English, Simplified Chinese, or the system language, and check for updates manually.

<details>
<summary>Shortcuts reference</summary>

| Input | Action |
| --- | --- |
| `⌥⇧4` | Start window or region capture (Dev app uses `⌃⌥⇧4`) |
| Hold `Space` while dragging | Reposition the selection |
| `⌘Z` | Undo the last rectangle or ellipse |
| `Return` | Confirm and copy a full-resolution PNG |
| `Esc` or right-click | Cancel capture |

</details>

## Build from source

Requires Go 1.27.3 or later and the Xcode command-line tools.

```sh
go test ./...
./scripts/run-dev.sh
```

`./scripts/run-dev.sh` builds from the current checkout, verifies its signature, and restarts `~/Applications/SnipTick Dev.app`. The Dev app keeps separate settings and Screen Recording permission, with `⌃⌥⇧4` as its default shortcut. Run the script again to update the Dev app.

<details>
<summary>Build outputs and signing</summary>

- Run `./scripts/build.sh` to write the app bundle directly to `dist/Builds.noindex`.
- The build script selects the sole valid `Apple Development` signing identity in your keychain. Override it with `SNIPTICK_SIGN_IDENTITY` or a local `.sniptick-signing-identity` file.
- Run `SNIPTICK_SIGN_IDENTITY=- ./scripts/build.sh` for an ad hoc build on machines that lack a development certificate. macOS may ask for Screen Recording permission again after each rebuild.
- Run `./scripts/build.sh prod` to build `SnipTick.app` signed with `Developer ID Application`. Override the release identity with `SNIPTICK_RELEASE_SIGN_IDENTITY`.

</details>

## License

Licensed under the [MIT License](LICENSE). Third-party license notices are in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
