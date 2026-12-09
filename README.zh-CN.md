<div align="center">

**简体中文** · [English](README.md)

<img src="assets/logo.png" width="96" height="96" alt="SnipTick 应用图标">

# SnipTick

**轻巧、顺手的 Mac 截图工具。**

按 <kbd>⌥⇧4</kbd> 框选区域或点选窗口，顺手标注、打码、悬浮对照或提取文字。按回车复制原图，到需要的地方粘贴。

[**下载 Mac 版**](https://github.com/SoaringLabs/SnipTick/releases/latest) · [官网](https://sniptick.soaring-labs.com/zh-CN/) · [快速上手](#快速上手) · [更新记录](CHANGELOG.md)

<sub>macOS 13.0+ · Apple 芯片和 Intel · [MIT 许可证](LICENSE)</sub>

</div>

<p align="center">
  <img src="docs/images/readme-cover-zh.png" width="780" alt="SnipTick 在 macOS 上框选区域的界面示意，包含暗色遮罩、像素尺寸标签、十字准星与悬浮标注确认工具栏">
</p>

## 快速上手

1. **安装。** 从 [GitHub Releases](https://github.com/SoaringLabs/SnipTick/releases/latest) 下载并打开通用版 DMG，把 `SnipTick.app` 拖进「应用程序」。macOS 13 Ventura 请使用 DMG，macOS 14 Sonoma 或更新版本也可以通过 [Homebrew](https://github.com/SoaringLabs/homebrew-tap) 安装。

   ```sh
   brew install --cask soaringlabs/tap/sniptick
   ```

   从「应用程序」打开 SnipTick，首次截图时按提示授予屏幕录制权限。
2. **选取。** 按 `⌥⇧4`，拖动框选区域，或点击高亮的窗口。也可以从菜单栏图标选择「截图」。
3. **粘贴。** 按 `Return` 或点击勾选按钮，原尺寸 PNG 会复制到剪贴板。到聊天、文档或工单里按 `⌘V` 即可粘贴。

## 标注、打码、预览和文字识别

- **标出重点。** 确认前可用矩形或椭圆圈出细节，两种形状各自记住上次的描边颜色和粗细。
- **遮住敏感信息。** 在截图工具栏选择「打码」，选用马赛克或纯色，拖动遮住需要隐藏的内容。本机文字识别也可以找出建议遮挡的区域。检查遮挡效果后，按回车复制结果。[了解 AI 打码如何处理截图](https://sniptick.soaring-labs.com/zh-CN/guide/#redact)
- **从预览接着用。** 预览出现在截图所在的屏幕。可以再次复制、保存原尺寸 PNG，或把缩略图拖进支持图片拖放的应用。悬停会暂停倒计时，固定后可留着对照，点击缩略图可放大查看。
- **复制图里的文字。** 从截图工具栏选择「识别文字」，对照原图编辑并复制结果。也可以在预览的更多菜单里直接复制文字。简体中文和英文识别均在 Mac 本机完成。[查看截图文字识别指南](https://sniptick.soaring-labs.com/zh-CN/guide/#ocr)

<details>
<summary>查看预览卡片与文字识别实拍</summary>

<p align="center">
  <img src="docs/images/webhook-preview.png" width="360" alt="SnipTick 截图预览卡片，显示带标注的示例和固定、复制、保存按钮">
</p>

<p align="center">
  <img src="docs/images/webhook-text.png" width="640" alt="SnipTick 在左侧显示原图，右侧显示可编辑的中英文识别结果">
</p>

</details>

## 使用提示

- 拖动选区时按住 `Space` 可以移动选区。菜单展开时，按截图快捷键可以截下菜单。
- 按 `⌘Z` 撤销上一笔标注，按 `Esc` 或右键取消截图。
- 预览的更多菜单还可以用 macOS「预览」打开图片，或调出系统分享菜单。
- 在设置里可以更改快捷键和界面语言，开关截图提示音和登录时启动，或手动检查更新。界面支持简体中文、英文和跟随系统。
- 如果 macOS 在首次授权后提示重新打开应用，从菜单栏退出 SnipTick 后再打开即可。

## 从源码构建

需要 Go 1.27.3 或更新版本，以及 Xcode 命令行工具。

```sh
go test ./...
./scripts/run-dev.sh
```

脚本会从当前工作区构建、验证签名并重启 `~/Applications/SnipTick Dev.app`。开发版使用独立的设置和屏幕录制权限，默认快捷键为 `⌃⌥⇧4`。

<details>
<summary>构建产物与签名</summary>

- 运行 `./scripts/build.sh` 仅生成构建产物，输出到 `dist/Builds.noindex`。
- 脚本会选用钥匙串中唯一有效的 Apple Development 签名身份。也可以用 `SNIPTICK_SIGN_IDENTITY` 或本地 `.sniptick-signing-identity` 文件指定。
- 缺少开发证书时，可运行 `SNIPTICK_SIGN_IDENTITY=- ./scripts/build.sh` 做临时签名构建。重建后可能需要重新授予屏幕录制权限。
- 运行 `./scripts/build.sh prod` 生成用 Developer ID Application 签名的 `SnipTick.app`。可通过 `SNIPTICK_RELEASE_SIGN_IDENTITY` 指定发行签名身份。
- 构建发行版后，运行 `uv run --script scripts/build-dmg.py`，在 `dist/` 生成并验证可拖拽安装的 DMG。对外分发前需对 DMG 签名并公证。

</details>

## 许可证

采用 [MIT 许可证](LICENSE)。第三方依赖许可声明见 [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md)。
