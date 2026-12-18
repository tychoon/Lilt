<div align="center">
  <img src="resources/icon.png" alt="Lilt" width="96" height="96" />
  <h1>Lilt</h1>
  <p><strong>基于 MyGo 构建的 QQ 音乐 Native UI 客户端，追求安静、轻量、流畅的原生体验。</strong></p>
  <p>
    <img src="https://img.shields.io/badge/Windows-0067C0?logo=data:image/svg%2Bxml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAxNiAxNiI%2BPHBhdGggZmlsbD0id2hpdGUiIGQ9Ik0wIDBoNy41djcuNUgwek04LjUgMEgxNnY3LjVIOC41ek0wIDguNWg3LjVWMTZIMHpNOC41IDguNUgxNlYxNkg4LjV6Ii8%2BPC9zdmc%2B" alt="Windows" />
    <img src="https://img.shields.io/badge/macOS-303030?logo=apple&amp;logoColor=white" alt="macOS" />
    <img src="https://img.shields.io/badge/Linux-FCC624?logo=linux&amp;logoColor=black" alt="Linux" />
  </p>
  <p>
    <a href="#功能">功能</a> ·
    <a href="#构建">构建</a> ·
    <a href="https://github.com/Amamiya23/Lilt/releases">下载</a> ·
    <a href="LICENSE">AGPL-3.0</a>
  </p>
</div>

<p align="center">
  <img src="assets/screenshot.png" alt="Lilt 界面预览" width="92%" />
</p>

## 功能

- QQ / 微信扫码登录
- 每日推荐、个性化歌曲、推荐歌单、歌单广场、排行榜、我的歌单
- 搜索单曲、歌手、专辑，支持搜索联想
- 在线播放受支持的音乐，支持音质切换
- 音量平衡模式，减小不同歌曲之间的音量差异
- 外部歌词：桌面歌词、Windows任务栏歌词、macOS 刘海屏歌词
- macOS Touch Bar 歌词：在 Touch Bar 上常驻显示当前歌词行，切到任何 App 都不消失，并带播放 / 暂停、下一首（快进）按钮（本分支新增，详见下节）

> 未登录可浏览和播放 QQ 允许匿名收听的歌曲。左下角「登录 QQ 音乐」可选择使用手机 QQ 或微信扫码。会员与版权权限由 QQ 音乐服务决定。

### macOS Touch Bar 歌词（`feat/touchbar-lyrics` 分支新增）

上游没有 Touch Bar 支持，本分支补上了这一层：歌词不再只是 Lilt 窗口里的一块界面，而是**常驻在 Touch Bar 上**，边听边看，不用切回播放器。适用于带 Touch Bar 的 MacBook Pro。

- **一直显示，不随 App 切换消失**：歌词条以系统级模态方式呈现，不局限于 Lilt 前台。你在浏览器、编辑器、终端里做别的事时，Touch Bar 上照样显示当前歌词；音乐暂停或没有在放歌时则收起。
- **显示形式**：Touch Bar 一行单行文本，居中显示当前时间点正在唱的那一句，约 120 毫秒刷新一次，唱到下一句自动切换（不做逐字卡拉 OK 效果）。左边是控制按钮，右边余下的宽度都留给歌词。
- **播放 / 暂停按钮**：触摸即可控制播放状态，图标随状态切换——播放中显示暂停图标 `⏸`，暂停时显示播放图标 `▶`。
- **下一首（快进）按钮**：触摸直接切到下一首，等价于播放器里的「下一首」。
- **无歌词兜底**：纯音乐、歌词未加载或还没唱到第一句时，显示「歌名 - 歌手」，不会留空。

Touch Bar 横向布局（左 → 右）：

```text
┌───────────┬────────────┬──────────────────────────────────────────┐
│  ▶ / ⏸    │  ⏭  下一首  │            当前歌词那一行                 │
└───────────┴────────────┴──────────────────────────────────────────┘
```

- **唤回方式**：若歌词条被系统收走（例如用了 Touch Bar 自带的关闭按钮），点控制条（Control Strip）里的音符图标即可重新叫回来；切回 Lilt 时也会自动恢复。
- **手动开关**：菜单「显示/隐藏 Touch Bar 歌词」可随时关闭或重新打开。
- **其他平台**：非 macOS 平台为空实现，功能自动不启用，不影响 Windows / Linux / Android 构建。

该分支的 arm64 安装包见 [Releases](https://github.com/tychoon/Lilt/releases)（`.dmg`，临时签名，首次打开需在「系统设置 → 隐私与安全性」中放行）。自行构建可用 `go tool mygo build -skip-installer`，产物在 `build/`。

> **macOS 用户提示**　Lilt 恢复登录时，系统可能会请求访问钥匙串。确认应用来源可信后，可输入 Mac 登录密码并点击「始终允许」。由于使用临时签名，更新后可能需要重新授权。

## 构建

需要 Go 1.27.3+。`vendor/` 已包含固定版本的依赖及本地补丁。桌面端无需 C 工具链。构建 Android 试用版还需要 Android SDK、NDK 和 JDK，可通过 Android Studio 安装。未配置签名时，MyGo 使用调试密钥签名。

更新依赖或运行 `go mod vendor` 后，必须在项目根目录运行 `go run ./scripts/vendor-patches apply`，重建 `vendor/` 并重新应用 MyGo 和 FLAC 补丁，否则可能编译失败。只读校验用 `go run ./scripts/vendor-patches check`。详见[本地补丁说明](patches/README.md)。

```bash
go tool mygo dev                                             # 开发模式运行
go tool mygo build                                           # 构建当前平台到 build/
go tool mygo build -skip-installer -platform windows/amd64   # Windows 仅生成可执行文件（跳过 NSIS 安装包）
go tool mygo build -platform darwin/arm64,linux/amd64        # 指定目标平台（支持 windows/darwin/linux 的 amd64/arm64）
go tool mygo build -platform android/arm64 -o build/mobile-arm64  # Android 手机，生成 APK 和 AAB
go tool mygo build -platform android/amd64 -o build/mobile-x64    # x86_64 模拟器
go test ./internal/...                                       # 运行测试
go tool mygo vet .                                           # 静态检查
```

> 说明：Windows 完整安装器需要 NSIS（Windows 上构建会自动下载，Linux 交叉构建需先安装 `nsis`）；macOS 的 `.dmg` 打包与签名需在 macOS 环境下执行。

## 致谢

- [MyGo](https://github.com/egoist/mygo)：原生 UI 与应用框架
- [mygo-cloudmusic](https://github.com/egoist/mygo-cloudmusic)：网易云原生界面与播放器
- [qq-music-api](https://github.com/Rain120/qq-music-api)：提供登陆、个人内容获取、歌曲播放等
- [Linux DO](https://linux.do/) 社区

**本项目与 QQ 音乐官方无关，音乐版权归各权利人所有。**

## 许可证

[AGPL-3.0](LICENSE)
