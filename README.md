<div align="center">
  <h1><img src="docs/images/readme-cover-zh.png" width="760" alt="SnipTick，轻量、快捷的 Mac 截图工具。"></h1>
  <p>开源的 macOS 菜单栏应用。按 <kbd>⌥⇧4</kbd> 开始截图，拖选区域或点选窗口，确认后即可粘贴原尺寸截图。</p>
  <p><strong><a href="https://github.com/SoaringLabs/SnipTick/releases/latest">下载 Mac 版</a></strong> · macOS 14.2+（Apple 芯片） · <a href="README.en.md">English</a> · <a href="CHANGELOG.md">更新记录</a></p>
</div>

## 截下问题，标出关键细节

比如测试环境的 Webhook 报了 504。截下故障面板，圈出状态码和响应耗时，就能把异常和上下文一起贴进工单。

| 阶段 | 操作与结果 |
| --- | --- |
| **截取** | 按 `⌥⇧4`，拖动框选区域或点击高亮窗口。菜单展开时也可以按快捷键截下菜单。 |
| **标注** | 用矩形或椭圆标出重点。两种形状分别记住上次使用的描边颜色和粗细。 |
| **确认** | 按 `Return` 或点击勾选按钮。SnipTick 将带标注的原尺寸 PNG 复制到剪贴板，并在截图所在的屏幕显示预览卡片。 |

<p align="center">
  <img src="docs/images/webhook-capture.png" width="640" alt="SnipTick 截取 Billing Webhook 诊断卡片，蓝色椭圆标出 504 Timeout，红色矩形标出响应耗时行，下方是标注与样式工具栏">
</p>

## 从预览卡片继续处理

<p align="center">
  <img src="docs/images/webhook-preview.png" width="360" alt="SnipTick 浮动预览卡片显示带标注的 Billing Webhook 截图、固定与倒计时关闭按钮、像素尺寸，以及复制、保存和更多菜单按钮">
</p>

- 重新复制、保存原尺寸 PNG，或将缩略图直接拖进支持图片拖放的工单、聊天窗口或文档。
- 鼠标悬停会暂停自动关闭倒计时，点击图钉可将卡片固定在屏幕上，点击缩略图可打开大图缩放并拖动查看细节。
- 点击 `•••` 菜单可选择**复制文字**、**用「预览」打开**，或打开系统**分享…**菜单。

## 本机识别中英文文字

要用截图里的请求 ID 查日志，可以直接提取文字。macOS 在本机识别简体中文和英文。

- 在截图工具栏点击**识别文字**，并排打开原图与可编辑文本窗口，核对后复制选中片段或点击**复制全文**。
- 在预览卡片的 `•••` 菜单选择**复制文字**，直接把识别出的文本复制到剪贴板。

![SnipTick 截图文字识别窗口左侧显示 Billing Webhook 截图，右侧显示可编辑的英文与简体中文识别文本及复制全文按钮](docs/images/webhook-text.png)

## 安装与首次使用

1. 前往 [GitHub Releases](https://github.com/SoaringLabs/SnipTick/releases/latest) 下载 Apple 芯片（`arm64`）版 ZIP。
2. 解压后将 `SnipTick.app` 拖入「应用程序」并打开。点击菜单栏图标选择**截图**，或直接按 `⌥⇧4`。
3. 首次截图时，在系统设置中授予 SnipTick 屏幕录制权限。若 macOS 提示重新打开应用，从菜单栏退出后再次启动。

在设置中可更改截图快捷键、开关截图提示音与登录时启动、切换界面语言（简体中文、英文或跟随系统），也可手动检查更新。

<details>
<summary>快捷键与操作速查</summary>

| 按键或操作 | 作用 |
| --- | --- |
| `⌥⇧4` | 启动窗口或区域截图（开发版默认 `⌃⌥⇧4`） |
| 拖动时按住 `Space` | 移动当前选区位置 |
| `⌘Z` | 撤销上一笔矩形或椭圆标注 |
| `Return` | 确认并将原尺寸 PNG 复制到剪贴板 |
| `Esc` 或右键 | 取消本次截图 |

</details>

## 从源码构建

需要 Go 1.27.3 或更新版本，以及 Xcode 命令行工具。

```sh
go test ./...
./scripts/run-dev.sh
```

`./scripts/run-dev.sh` 会从当前工作区构建并验证签名，随后重启 `~/Applications/SnipTick Dev.app`。开发版使用独立的偏好设置与屏幕录制权限，默认快捷键为 `⌃⌥⇧4`。再次运行脚本即可更新开发版。

<details>
<summary>构建产物与签名说明</summary>

- 仅生成产物可运行 `./scripts/build.sh`，输出的 `.app` 位于 `dist/Builds.noindex`。
- 脚本默认选用钥匙串中唯一有效的 `Apple Development` 签名身份，也可通过 `SNIPTICK_SIGN_IDENTITY` 或本地 `.sniptick-signing-identity` 文件指定。
- 缺少开发证书时，可运行 `SNIPTICK_SIGN_IDENTITY=- ./scripts/build.sh` 生成临时签名版本。重建后可能需要重新授予屏幕录制权限。
- 运行 `./scripts/build.sh prod` 可生成使用 `Developer ID Application` 签名的 `SnipTick.app`，可通过 `SNIPTICK_RELEASE_SIGN_IDENTITY` 指定发行签名身份。

</details>

## 许可证

采用 [MIT 许可证](LICENSE)，第三方依赖许可声明见 [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md)。
