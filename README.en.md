<div align="center">
  <img src="assets/logo.png" width="112" height="112" alt="SnipTick icon">
  <h1>SnipTick</h1>
  <p>A macOS menu bar screenshot tool. Capture a region or window, mark it up, and paste it anywhere.</p>
  <p><a href="https://github.com/SoaringLabs/SnipTick/releases/latest">Download SnipTick</a> · <a href="README.md">简体中文</a> · <a href="CHANGELOG.md">Changelog</a></p>
</div>

## Features

### Capture a region or window

Press `⌥⇧4` or choose **Screenshot** from the menu bar. Drag to capture a region or click a highlighted window to capture it. Hold Space while dragging to move the selection. Press Esc or right-click to cancel. SnipTick copies the PNG to your clipboard and shows a preview on the display you captured.

### Mark up a screenshot as you take it

Draw rectangles and ellipses in your selection. Change the stroke color, width, or fill, and press `⌘Z` to undo a mark. Your annotations are included in the full-resolution image.

![A SnipTick selection with a rectangle annotation and the markup toolbar below](docs/images/capture-markup.png)

### Copy, save, or drag from the preview

Copy again, save a full-resolution PNG, or drag the image into another app. Click the image to zoom in, or pin its preview to keep it on screen.

### Recognize text on your Mac

Use the capture toolbar to open the screenshot and its recognized text side by side. Edit and copy the result in the text window. macOS recognizes English and Chinese text on your device.

![SnipTick text recognition window with the original screenshot and editable text side by side](docs/images/screenshot-text.png)

The screenshots use SnipTick's native interface with sample content.

## Install

Requires **macOS 14.2 or later**. The current download supports **Apple silicon (arm64)**.

1. Download the macOS ZIP from [GitHub Releases](https://github.com/SoaringLabs/SnipTick/releases/latest).
2. Unzip it, move `SnipTick.app` to Applications, and open it.
3. When you take your first screenshot, follow the prompt to grant screen recording permission. If macOS asks you to reopen the app, quit SnipTick from the menu bar and launch it again.

In Settings, you can customize the shortcut, capture sound, launch at login, and interface language. SnipTick supports English and Simplified Chinese.

## Build from source

Requires Go 1.27.3 or later and the Xcode command-line tools.

```sh
go test ./...
app_bundle=$(./scripts/build.sh) && open "$app_bundle"
```

Development builds go to `dist/Builds.noindex`. macOS may ask you to grant screen recording access again after rebuilding an ad hoc signed app. You can set a local signing identity with `SNIPTICK_SIGN_IDENTITY` or put its name in the local `.sniptick-signing-identity` file.

## License

Licensed under the [MIT License](LICENSE). See the [third-party license notices](THIRD_PARTY_LICENSES.md).
