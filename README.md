<div align="center">
  <img src="assets/logo.png" width="112" height="112" alt="SnipTick 图标">
  <h1>SnipTick</h1>
  <p>Mac 菜单栏截图工具。截取区域或窗口，随手标注，直接粘贴。</p>
  <p><a href="https://github.com/SoaringLabs/SnipTick/releases/latest">下载 SnipTick</a> · <a href="README.en.md">English</a> · <a href="CHANGELOG.md">更新记录</a></p>
</div>

## 核心功能

### 区域与窗口截图

按 `⌥⇧4` 或点击菜单栏的「截图」。拖动鼠标框选区域，点击高亮的窗口则截取整个窗口。拖动时按住空格可移动选区，按 Esc 或右键取消。截图会复制为 PNG，并在截图所在屏幕显示预览。

### 截图时直接标注

框选后可以用矩形和椭圆标记重点，自选描边颜色、粗细和填充，也可以用 `⌘Z` 逐步撤销。确认后，标注会随原尺寸图片一起复制和保存。

![SnipTick 在示例区域内用矩形标注内容，底部显示标注工具栏](docs/images/capture-markup.png)

### 从预览复制、保存或拖出

从预览卡片重新复制图片、另存为原尺寸 PNG，或直接拖入其他应用。点击图片可放大查看，固定卡片可以让它留在屏幕上。

### 在 Mac 上识别文字

从截图工具栏识别文字，在独立窗口里对照原图查看、编辑和复制文字。支持中文和英文，识别由 macOS 在本机完成。

![SnipTick 的文字识别窗口并排显示原图和可编辑的识别结果](docs/images/screenshot-text.png)

配图使用 SnipTick 的原生界面和演示内容。

## 安装

需要 **macOS 14.2 或更新版本**，当前安装包支持 **Apple 芯片（arm64）**。

1. 从 [GitHub Releases](https://github.com/SoaringLabs/SnipTick/releases/latest) 下载 macOS ZIP。
2. 解压，将 `SnipTick.app` 移到「应用程序」并打开。
3. 第一次截图时，根据提示授予屏幕录制权限。如果系统要求重新打开应用，从菜单栏退出 SnipTick 后再启动。

可在设置里修改快捷键、截图提示音、登录时启动和界面语言。支持简体中文和英文。

## 从源码构建

需要 Go 1.27.3 或更新版本，以及 Xcode 命令行工具。

```sh
go test ./...
./scripts/run-dev.sh
```

启动脚本从当前 worktree 构建，验证签名后替换并启动 `~/Applications/SnipTick Dev.app`。开发版使用独立的设置和录屏授权，默认快捷键是 `⌃⌥⇧4`，通过重新构建更新。只构建时可运行 `./scripts/build.sh`，产物位于 `dist/Builds.noindex`。

构建脚本会选用钥匙串中唯一有效的 Apple Development 签名身份。也可以用 `SNIPTICK_SIGN_IDENTITY` 或本地的 `.sniptick-signing-identity` 指定身份。没有开发证书时，可显式用 `SNIPTICK_SIGN_IDENTITY=- ./scripts/build.sh` 做临时签名构建，每次重建后可能需要重新授予录屏权限。

`./scripts/build.sh prod` 生成使用 Developer ID Application 签名的 `SnipTick.app`。可用 `SNIPTICK_RELEASE_SIGN_IDENTITY` 指定发行签名身份。

## 许可证

采用 [MIT 许可证](LICENSE)。第三方依赖的许可声明见 [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md)。
