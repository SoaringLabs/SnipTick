<p align="center">
  <img src="assets/logo.png" width="128" height="128" alt="SnipTick Logo">
</p>

# SnipTick

SnipTick 是一个常驻菜单栏的 macOS 截图工具。截取区域或窗口后，即可将 PNG 粘贴到其他应用。

首个 GitHub Release 为 **v0.2.0（构建 2）**。历次变更见 [更新记录](CHANGELOG.md)。

## 使用

默认全局快捷键是 `⌥⇧4`，可从菜单栏打开设置修改。

SnipTick 支持简体中文和英文。打开 SnipTick 的「设置 → 语言」，可以选择跟随系统、简体中文或 English。选择后 SnipTick 会自动重新打开设置页。也可在 macOS 的「系统设置 → 通用 → 语言与地区 → 应用程序」中指定 SnipTick 的语言。

设置底部显示当前版本，可点击「检查更新」查询 GitHub 最新正式版。如果发现新版，可以打开发布页下载安装。私有仓库的内部测试版需要本机安装 GitHub CLI，并通过 `gh auth login` 登录有仓库访问权限的账号。

- 按截图快捷键或选择菜单栏的「截图」。点击高亮的窗口可截取整个窗口，保留内容和标题栏，去掉系统外阴影。按住左键拖动可框选任意区域，松开时截图。
- 开始拖动前可按空格切换选区类型。拖动时按住空格可移动选区。按 Esc 或右键取消。

每次截图都会把 PNG 复制到系统剪贴板，并在截图所在屏幕的右下角显示预览。多张预览会堆叠并自动消失，可以用触控板或滚轮查看。每张卡片都可以单独重新复制、保存为原尺寸 PNG 或移除。

点击卡片上的图片可以查看大图，按 Esc、空格或点图片外侧关闭。点击「固定」可让这张卡片一直保留，取消固定后会继续走完剩余倒计时。

大图打开时会适应窗口。捏合触控板、滚动鼠标滚轮，或使用底部的 − / + 可以缩放。放大后拖动图片或双指滑动可查看其他区域。双击图片或点击底部比例可切换查看尺寸，按 0 回到适应窗口，按 1 查看实际像素。

## 安装

需要 macOS 14.2 或更新版本。首版提供 Apple 芯片版（arm64）。从 [v0.2.0 Release](https://github.com/SoaringLabs/SnipTick/releases/tag/v0.2.0) 下载 ZIP，解压后将 `SnipTick.app` 移到「应用程序」。该构建用于内部测试，采用临时签名，未经 Apple 公证。若 macOS 阻止打开，可以按下文在本机从源码构建。

首次截图时，SnipTick 会引导你授予屏幕截图权限。点击「请求授权」，按照系统提示操作。授权后如果 macOS 提示重新打开应用，从菜单栏退出 SnipTick 再重新启动。

将 SnipTick 移到「应用程序」并首次打开后，默认在你登录 macOS 时启动。在 SnipTick 设置中可以关闭「登录时启动」。如果系统要求批准，可从该设置打开 macOS 的登录项页面。

## 从源码构建

编译需要 Go 1.27.3 或更新版本和 Xcode 命令行工具。

```sh
go test ./...
app_bundle=$(./scripts/build.sh) && open "$app_bundle"
```

构建版存放在 `dist/Builds.noindex`，避免它和「应用程序」里的安装版同时出现在 Spotlight 搜索结果中。

屏幕截图授权与应用签名关联。使用临时签名重新构建后，可能需要重新授权。本机开发可把已有的 Apple Development 签名身份（名称或指纹）写入项目根目录的 `.sniptick-signing-identity`，也可以用 `SNIPTICK_SIGN_IDENTITY` 为一次构建指定身份。

## 选区延迟

设置和预览使用 MyGo。AppKit 预建每块显示器的选区窗口。快捷键先显示覆盖层和光标，确认选区后再通过 ScreenCaptureKit 抓图。窗口列表只在进入整窗模式后读取。

以下日志记录系统快捷键事件到窗口排序及绘制开始的时间。

```sh
/usr/bin/log show --last 5m --style compact --predicate 'subsystem == "dev.sniptick.mac"'
```
