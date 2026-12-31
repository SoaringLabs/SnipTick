<div align="center">

**简体中文** · [English](README.md)

<img src="assets/logo.png" width="96" height="96" alt="SnipTick 应用图标">

# SnipTick

**轻巧、顺手的 Mac 和 Windows 截图工具。**

在 Mac 上按 <kbd>⌥⇧4</kbd>，在 Windows 上按 <kbd>Alt + Shift + 4</kbd>，即可定格屏幕，截取窗口、滚动截长图，或画个箭头指出重点。遇到选不中的外文，可以框选翻译。需要来回对照时，把几张截图贴在屏幕上。

[**下载 Mac 版**](https://github.com/SoaringLabs/SnipTick/releases/latest) · [**下载 Windows 版**](https://github.com/SoaringLabs/SnipTick/releases/latest) · [Windows 安装指南](docs/windows.md#简体中文) · [官网](https://sniptick.soaring-labs.com/zh-CN/) · [使用指南](https://sniptick.soaring-labs.com/zh-CN/guide/) · [更新记录](CHANGELOG.md)

<sub>macOS 13 及以上 · Windows 10 版本 2004 及以上 · [MIT 许可证](LICENSE)</sub>

</div>

<p align="center">
  <img src="docs/images/readme-cover-zh.png" width="780" alt="建筑海报选区中，一支可拖动端点的箭头指向屋顶，下方是 SnipTick 截图工具栏">
</p>

## Windows 版快速上手

Intel 和 AMD 电脑使用 **x64** 安装包，Arm 电脑使用 **ARM64** 安装包。从「开始」菜单打开 SnipTick，按 `Alt + Shift + 4` 拖动框选，按回车复制，再按 `Ctrl + V` 粘贴。右键单击系统托盘图标即可打开设置。[查看安装与 ZIP 解压说明](docs/windows.md#简体中文)

## Mac 版快速上手

1. **安装。** 打开苹果菜单 →「关于本机」。在 [GitHub Releases](https://github.com/SoaringLabs/SnipTick/releases/latest) 中，选择标有 **Apple-Silicon** 或 **Intel** 的 DMG，分别对应 Apple M 系列芯片和 Intel 处理器。打开 DMG，将 SnipTick 拖入「应用程序」。带 Update 的 ZIP 供应用内更新使用，无需手动下载。
2. **截图。** 打开 SnipTick，按 `⌥⇧4`。首次使用时授予屏幕录制权限，若系统提示，请重新打开应用。拖动框选区域，或点击高亮的窗口。
3. **粘贴。** 按回车复制原尺寸 PNG，再按 `⌘V` 粘贴。需要保存文件时，可从[悬浮预览](https://sniptick.soaring-labs.com/zh-CN/guide/#save)选择 PNG、JPEG、TIFF 或 WebP。

macOS 14 及以上版本也可以通过 [Homebrew](https://github.com/SoaringLabs/homebrew-tap) 安装。macOS 13 请使用 DMG。

```sh
brew install --cask soaringlabs/tap/sniptick
```

## 截图与标注

- **[滚动长截图](https://sniptick.soaring-labs.com/zh-CN/guide/#scroll)**。框选区域后，在添加标注前点击「滚动截图」。在选区内向下滚动，查看拼接预览，拼接后可以继续标注，再导出长图。
- **[可编辑标注](https://sniptick.soaring-labs.com/zh-CN/guide/#capture)**。画直线、单向或双向箭头、矩形和椭圆，也可以用画笔圈出重点，或选用本机字体添加文字。选中标注即可移动、缩放或修改样式。箭头指偏了，拖动端点就能改。
- **[隐私打码](https://sniptick.soaring-labs.com/zh-CN/guide/#redact)**。用纯色或马赛克遮挡敏感信息。分享前检查建议遮挡的区域，漏掉的地方可以手动补上。
- **屏幕取色**。框选前将指针移到目标像素，按 Tab 切换 HEX、RGB 和 HSL，再按放大镜提示的按键复制色值。

## 提取文字与对照阅读

- **[截图翻译](https://sniptick.soaring-labs.com/zh-CN/guide/#translate)**。先在设置中连接并验证 AI 服务。框选后按 `⌘T`（Mac）或 `Ctrl + T`（Windows）翻译，选择目标语言，逐段对照原文和译文。可以复制译文，也可以固定译文卡。
- **[本机文字识别](https://sniptick.soaring-labs.com/zh-CN/guide/#ocr)**。点击「识别文字」，对照原图编辑识别结果。只想复制文字时，从预览的「更多」菜单选择「复制文字」即可。
- **[贴图](https://sniptick.soaring-labs.com/zh-CN/guide/#pins)**。在悬浮预览或「最近截图」里点击图钉。拖动顶部横条移动贴图，拖动四角缩放，也可以从菜单栏或系统托盘隐藏全部贴图。
- **[最近截图](https://sniptick.soaring-labs.com/zh-CN/guide/#recents)**。输入图中文字找回当天的截图，可逐条删除或确认后清空全部。记录在每天零点自动清理，贴图会保留到手动关闭或退出应用。

## 在 Mac 截图，在 Windows 粘贴

两台电脑连到同一局域网，在 SnipTick「设置 → 设备同步」中分别开启同步。在任一端选中另一台电脑，点击「配对」。核对六位数字一致后，在两端确认。等双方显示「在线」，用 SnipTick 在 Mac 上截图，切到 Windows 的画图等应用按 **Ctrl + V** 即可粘贴。反过来也可以，在 Mac 上按 **⌘V** 粘贴。

[配对与排错](docs/windows.md#简体中文)

## 隐私与数据处理

截图、标注、文字识别和历史搜索均在本机完成，无需注册 SnipTick 账号。

- **截图翻译**优先将本机识别出的文字发送给你配置的 AI 服务商。识别失败时可能会发送选区图像。开启「仅发送文字」后，识别失败就停止翻译，不发送图片。
- **AI 自动打码**默认开启，需要已验证的 AI 连接。生效时，点击「打码」会将尚未遮挡的选区图像发送给服务商。如需仅在本机检测，请先在设置中关闭此选项。

[查看隐私政策](https://sniptick.soaring-labs.com/zh-CN/privacy/)

## 常用快捷键

| 操作 | Mac | Windows |
| --- | --- | --- |
| 开始截图，可在设置中修改 | `⌥⇧4` | `Alt + Shift + 4` |
| 拖动时平移选区 | 按住 `Space` | 按住 `Space` |
| 撤销上一步标注编辑 | `⌘Z` | `Ctrl + Z` |
| 翻译选区 | `⌘T` | `Ctrl + T` |
| 复制截图 | `Return` | `Enter` |
| 取消截图 | `Esc` | `Esc` |

可在设置中单独指定翻译快捷键，直接框选翻译。[更多快捷键设置](https://sniptick.soaring-labs.com/zh-CN/guide/#shortcut)

## 从源码构建

Windows 版请参阅 [x64 和 ARM64 构建与测试说明](docs/windows.md#build-and-test)。

Mac 版需要 Go 1.27.3 或更新版本，以及 Xcode 命令行工具。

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
- 运行 `./scripts/build.sh prod arm64` 或 `./scripts/build.sh prod amd64` 生成用 Developer ID Application 签名的 `SnipTick.app`。可通过 `SNIPTICK_RELEASE_SIGN_IDENTITY` 指定发行签名身份。
- 构建发行版后，运行 `uv run --script scripts/build-dmg.py dist/Builds.noindex/<arch>/SnipTick.app`，在 `dist/` 生成并验证可拖拽安装的 DMG。正式分发请按[发布流程](docs/releasing.md)完成应用与 DMG 的公证并准备更新包。

</details>

## 许可证

采用 [MIT 许可证](LICENSE)。第三方依赖许可声明见 [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md)。
