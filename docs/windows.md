# SnipTick for Windows

[简体中文](#简体中文) · [Build and test](#build-and-test)

## Install

Use Windows 11 or Windows 10 version 2004 or newer. In **Settings → System → About**, look for **System type**. Choose **x64** for Intel and AMD PCs, or **ARM64** for Windows on Arm.

- Run the matching `SnipTick-v<version>-windows-<arch>-setup.exe` to install for the current user. Open **SnipTick** from Start. To remove it, use **Settings → Apps**.
- For the ZIP, extract the whole folder before running `SnipTick.exe`. Keep the adjacent `OCR` folder. Both builds use the same settings and history in your Windows profile.
- Windows v0.8.0 has no Authenticode signature. Windows may display an unknown publisher warning. Verify the package source and checksum before running it. From the package directory, use `Get-FileHash -Algorithm SHA256 .\SnipTick-*.exe` in PowerShell and compare the result with the trusted copy of `SHA256SUMS.txt`.

The installed edition checks the signed installer metadata before running an in-app update. The ZIP edition opens the GitHub release page for manual updates. Finish capturing, exporting and saving before updating.

## Capture

Press **Alt + Shift + 4**. Drag to select an area or click a highlighted window. Hold **Space** while dragging to move the selection. Press **Enter** or **Ctrl + Enter** to copy at the original resolution, then **Ctrl + V** to paste. **Esc** cancels the capture.

Left-click the notification area icon to capture. Right-click for settings, recent captures, pin controls and Quit. If the shortcut is taken, open **Settings → Capture** and record a different one. Closing settings leaves SnipTick running.

| While capturing | Action |
| --- | --- |
| Tab, then C, before selecting | Cycle HEX, RGB and HSL, then copy the current color. The copy key is configurable. |
| Ctrl + A | Select the current display when editing an area. |
| Shift while drawing | Constrain rectangles, ellipses, lines and arrows. |
| Ctrl + Z, Ctrl + Shift + Z or Ctrl + Y | Undo or redo an edit. |
| Delete | Remove the selected annotation. |
| Ctrl + T | Translate the selection with a verified AI connection. |

For a long screenshot, select a scrollable area before drawing, choose **Scrolling Screenshot**, then scroll down in short steps. Leave the control bar outside the document where possible. Choose **Annotate** to pan, zoom or use the minimap. Press **Enter** to finish. If the preview stops extending, scroll back to the last match.

Use the floating preview to pin, save, drag or share an image. Drag a pin by its top edge, resize from a corner or zoom with the wheel. Hold **Alt** while dragging to skip snapping. Double-click the image to switch between actual size and the default size. In **Recent Captures**, use **Ctrl + F** to search today's captures and **Ctrl + S** to export. Pick PNG, JPEG, TIFF or WebP in the save dialog. Select the format before editing the name so the dialog can supply the extension.

## Paste a Mac screenshot on Windows

1. Connect both computers to the same local network. In SnipTick on each, open **Settings → Device Sync** and turn on **LAN Device Sync**.
2. On either computer, choose **Pair** next to the trusted device. Check that both show the same six digits and confirm on both. Wait for **Online**.
3. Take a new screenshot with SnipTick on the Mac and finish copying it. In Paint on Windows, press **Ctrl + V**. The image goes straight to the clipboard without a preview or a new entry in Recent Captures. To send it again, copy it from SnipTick’s Recent Captures on the Mac.

If the device is missing, check SnipTick’s local network permission on the Mac and whether the network allows devices to communicate. Choose **Rescan**. If the Mac sees the PC but pairing times out, Windows Firewall may be blocking incoming connections to SnipTick. Close the request on the Mac and start pairing from Windows. Once paired, either computer can send screenshots.

If you copy something locally during a transfer, your newer copy wins. Offline captures are not sent on reconnect.

## Local data and network use

Capture, annotation, OCR and history search work offline. The bundled OCR models focus on Chinese and English. If OCR fails, check the `OCR` directory and install the matching [Microsoft Visual C++ v14 runtime](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist) required by [ONNX Runtime](https://onnxruntime.ai/docs/install/). When the bundled engine cannot load, SnipTick tries the Windows OCR engine with installed language packs.

Settings and recent images are in `%LOCALAPPDATA%\SnipTick`. Recent captures expire at local midnight. Pins remain until closed or the app quits. API keys and the device identity use Windows Credential Manager. Uninstalling leaves your data and exports in place.

Translation and AI redaction require a verified provider. **Send Text Only** prevents translation from falling back to sending the selected image. Turn off **AI Redaction** for local-only detection. Review every mask before sharing. Device Sync is off by default. Paired devices share SnipTick screenshots, re-copies, OCR text and colors in both directions. SnipTick never forwards ordinary clipboard copies.

## 简体中文

**安装**　适用于 Windows 11 和 Windows 10 2004 及以上版本。在「设置 → 系统 → 系统信息」查看系统类型。Intel、AMD 电脑选 x64，Windows on Arm 设备选 ARM64。

运行对应的安装程序，完成后从开始菜单打开 SnipTick。安装只面向当前用户，无需管理员权限。使用 ZIP 版时请先完整解压，保留与 `SnipTick.exe` 同级的 `OCR` 文件夹。两个版本共用当前用户的设置和历史。Windows v0.8.0 暂无 Authenticode 签名，系统可能提示发布者未知。运行前请核对来源和 SHA-256 校验值。安装版会在应用内更新前验证安装包的签名信息，ZIP 版会打开 GitHub 发布页供手动下载。更新前请完成当前截图、导出和保存操作。

**截图**　按 **Alt + Shift + 4**，拖动框选或单击高亮窗口。拖动时按住空格可平移选区。按回车或 **Ctrl + Enter** 复制原尺寸图片，按 **Ctrl + V** 粘贴，Esc 取消。托盘图标左键截图、右键打开菜单。快捷键冲突时，可从开始菜单进入「截图」设置重新录制。关闭设置后，应用会留在托盘。

| 操作 | 用法 |
| --- | --- |
| 取色 | 框选前按 Tab 切换 HEX、RGB 和 HSL，按 C 复制。复制键可以修改。 |
| 标注 | 按住 Shift 画正方形、圆或限定角度的线条。Ctrl + Z 撤销，Ctrl + Y 重做，Delete 删除选中标注。 |
| 滚动截图 | 先框选滚动区域，再点「滚动截图」。缓慢向下滚动，预览停止增长时回到上一处匹配位置。点「标注」进入长图编辑器，点击缩略图定位，按回车完成。 |
| 文字和翻译 | 点「识别文字」在原图旁校对文字。验证 AI 连接后，按 Ctrl + T 打开翻译卡，可对照原文和固定译文。 |
| 贴图 | 从预览或最近截图固定图片。拖动顶部移动，按住 Alt 可临时关闭吸附。拖动四角或使用滚轮缩放，双击图片切换原图尺寸和默认尺寸。 |
| 历史与导出 | 在「最近截图」按 Ctrl + F 搜索当天截图，按 Ctrl + S 保存。先选择 PNG、JPEG、TIFF 或 WebP，再输入文件名，系统会补上扩展名。 |

**在 Mac 截图，在 Windows 粘贴**

1. 将两台电脑连到同一局域网，在两端的 SnipTick「设置 → 设备同步」中开启「局域网设备同步」。
2. 在任一端找到你信任的另一台电脑，点击「配对」。核对两端六位数字一致后，分别确认，等双方显示「在线」。
3. 在 Mac 上用 SnipTick 截图并完成复制。在 Windows 上打开画图，按 **Ctrl + V** 粘贴。图片直接写入剪贴板，不会弹出预览或加入「最近截图」。如果需要重发，可在 Mac 的 SnipTick「最近截图」中重新复制。

找不到设备时，请检查 Mac 上 SnipTick 的本地网络权限，确认网络允许设备互访，再点击「重新搜索」。如果 Mac 能看到 Windows 电脑但配对超时，可能是 Windows 防火墙阻止了 SnipTick 的入站连接。请在 Mac 上关闭本次请求，改从 Windows 发起配对。配对后两端都能发送截图。

传输期间在本机新复制的内容会保留，离线时的截图不会在重连后补发。

**隐私与排错**　截图、标注、文字识别和历史搜索可以离线使用。内置模型以中英文为主。若无法识别，请检查 `OCR` 目录，并按架构安装 [微软 Visual C++ v14 运行库](https://learn.microsoft.com/zh-cn/cpp/windows/latest-supported-vc-redist)。内置引擎无法加载时，应用会尝试使用系统已安装的 OCR 语言包。

应用设置与最近截图保存在 `%LOCALAPPDATA%\SnipTick`，最近截图按本地午夜清理。贴图保留到关闭或退出应用为止。API 密钥和设备身份保存在 Windows 凭据管理器。卸载时会保留个人数据和已导出的文件。

翻译和 AI 打码会使用你验证过的服务。翻译时开启「仅发送文字」可以避免识别失败后发送选区原图。若只希望在本机识别敏感信息，请关闭 AI 打码。分享前请逐处检查遮罩。设备同步默认关闭。配对后会双向同步 SnipTick 截图、重新复制的截图、识别文字和色值。SnipTick 不会同步普通剪贴板内容。

## Build and test

Use Go 1.27.3 or newer, Python 3.10+, `go-winres` 0.3.3 and NSIS 3 with Modern UI 2. Make sure `go`, `go-winres` and `makensis` are on PATH. The build works from macOS or Windows. On Windows, substitute `py -3` for `python3` if needed.

```sh
go install github.com/tc-hib/go-winres@v0.3.3
python3 scripts/build-windows.py --arch all
```

The script reads the version from `Info.plist`, cross-compiles without CGo, embeds the icon and per-monitor DPI manifest, and verifies the PE resources and ZIP integrity. It downloads pinned dependencies to `dist/windows-cache`, checking SHA-256 before use. The output in `dist/windows` contains one installer and one ZIP per architecture, `SHA256SUMS.txt` and `update-windows.json`. Use `--arch x64` or `--arch arm64` to build only one target. Pass `--portable-only` to skip NSIS and the update feed.

On Windows, run the tests from the repository root. The example extracts the matching package for OCR. The separate integration option verifies preview placement and pin gestures on hidden windows, captures a synthetic offscreen window, exercises a randomly named test credential and tests text, PNG and bitmap clipboard transfers. The clipboard test runs in a child process on a new private window station. It fails if it cannot confirm isolation.

```powershell
go vet ./...
go test ./...
$arch = if ((go env GOARCH) -eq 'arm64') { 'arm64' } else { 'x64' }
$zip = Get-ChildItem ".\dist\windows\SnipTick-*-windows-$arch.zip" | Sort-Object LastWriteTime -Descending | Select-Object -First 1
$unpacked = Join-Path $env:TEMP ("SnipTick-" + [guid]::NewGuid())
Expand-Archive -LiteralPath $zip.FullName -DestinationPath $unpacked
$env:SNIPTICK_OCR_TEST_DIR = Join-Path $unpacked 'SnipTick\OCR'
$env:SNIPTICK_WINDOWS_INTEGRATION = '1'
go test -count=1 -timeout 10m ./...
go test -run '^$' -bench . -benchmem ./internal/capture ./internal/markup
```

A checkout built with `go build -o SnipTickDev.exe .` uses a separate development profile and **Ctrl + Alt + Shift + 4**. Copy the extracted `OCR` directory alongside that executable to exercise the bundled engine. Use the packager for production resources. The executable accepts `--settings`, `--capture`, `--quit` and `--version`. A second launch signals the existing process in the same user session. A quit request during a capture or save leaves the process running.

### Distribution

The Windows feed is independent of the macOS updater. With no pinned update key, or when running from a ZIP, an available update opens the release page. Only an installed build with a trusted key may run a downloaded installer. For official releases use the matching public key in `scripts/windows-update-public.txt`. Set `--update-key` to an external Ed25519 private PEM file and `--notes` to the finished release body to sign the installer metadata using OpenSSL 3. Keep the private key outside the repository and build output. This does not sign the Windows binaries with Authenticode. Verify package hashes and signatures against the exact bytes distributed.

For an update test, use a separate Windows account with synthetic screenshots. Install, launch, save a capture, upgrade, then uninstall. Verify the Start entry, launch at login, preserved preferences and unrelated files. Exercise every target architecture on its own system, including 100%, 125%, 150% and 200% scaling, monitors with negative origins, GPU and software rendering, lock and resume, clipboard contention, Explorer drag-out, the share sheet and pairing with a Mac.

To regenerate the private fallback font, obtain the exact source fonts recorded in `THIRD_PARTY_LICENSES.md` and run `uv run scripts/subset-windows-font.py /path/to/NotoSansSC.ttf /path/to/NotoSansKR.ttf`. The resulting font is embedded, with no system-wide font installation.

See `THIRD_PARTY_LICENSES.md` and the packaged `licenses` directory for notices. This software is based in part on the work of the FreeType Team.
