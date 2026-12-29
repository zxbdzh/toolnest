# ToolNest

**装完开发工具，原来能用的命令突然找不到了？** 先把 Windows 的 PATH 和上次快照对一下，看看哪一项被删了、哪一项换了顺序。

[![GitHub release](https://img.shields.io/github/v/release/zxbdzh/toolnest?color=3572A5)](https://github.com/zxbdzh/toolnest/releases/latest) [![MITNC-1.0](https://img.shields.io/badge/license-MITNC--1.0-3572A5)](LICENSE) [![GitHub stars](https://img.shields.io/github/stars/zxbdzh/toolnest?color=3572A5)](https://github.com/zxbdzh/toolnest/stargazers)

[下载与安装](#下载与安装) · [第一次备份](#第一次备份) · [常见问题](#常见问题) · [反馈与贡献](#反馈与贡献)

## 下载与安装

从 [GitHub Releases](https://github.com/zxbdzh/toolnest/releases/latest) 下载 `ToolNest-Setup-0.0.14-windows-amd64.exe`，支持 Windows 11 x64。

安装前正常退出旧版 ToolNest，包括托盘；覆盖安装保留原配置、快照、自动备份计划和执行记录，无需先卸载。安装完成后，从桌面或开始菜单打开 ToolNest。安装器不修改 PATH，不自动启用自启或备份计划，也不会自动打开软件；卸载保留快照、设置和执行记录。

如果旧版双击报「必须以普通权限启动」，请用新安装包覆盖安装。新版会尝试以同一账户的普通权限重新启动一次，不需要关闭 Windows 用户账户控制。

这是公开体验版，安装器尚未做 Windows 代码签名，系统可能显示“未知发布者”。应用更新包另有独立签名验证。公开更新入口与源码使用本仓库，后续新版本发布后会按设置检查更新。

此前的本地 0.1.x 版本用于开发验收，不属于公开版本序列。请先退出再手动覆盖安装当前公开版本；软件不会自动将更高版本号降级。

## 第一次备份

1. **先留一份原样。** 在概览核对用户 PATH 和系统 PATH，手动保存快照。只查看、复制和备份不会写入 PATH。
2. **装完工具再比较。** 从「可用快照」打开旧记录。先看缺失的目录，再看顺序；同名程序可能来自不同位置。
3. **确实需要才恢复。** 在差异预览里核对范围。恢复会改写选中的 PATH；程序会先创建保护快照，系统范围可能请求管理员授权。

## 功能

使用 Go 和 [MyGo](https://github.com/egoist/mygo) 原生界面，支持浅色、深色主题和可选的滚轮切换虚拟桌面。

- 查看、搜索和完整复制用户与系统 PATH，保留顺序、重复项、空项和变量。
- 手动保存快照、比较历史变化，备份后直接查看本次快照。
- 恢复前预览并确认范围，先创建保护快照，再写入与读回校验。
- 查看各范围的恢复结果，通过保护快照重新预览并确认撤回。
- 设置应用内间隔或每日自动备份，无变化只记录检查结果。
- 隐藏到托盘后继续计划，退出后停止；开机自启默认关闭。
- 公共代理支持跟随系统、直连、自定义 HTTP／SOCKS5，代理凭据由 Windows 保存。
- 签名更新包下载后由用户决定重启或下次打开生效，失败保留恢复入口。
- 明暗主题、中文安装向导、统一产品图标，以及桌面和开始菜单入口。
- 在概览查看备份状态和当前 PATH，点击「可用快照」进入列表。
- 在「应用设置」调整外观、启动、代理和存储；在「关于与更新」检查版本和设置自动更新。
- 隐藏后保持后台状态，托盘短暂不可用不会主动弹窗；手动再次启动仍可唤回。
- 软件自绘顶栏，保留拖动、最大化、边缘缩放与关闭确认。
- 内置 MiSans，提供三档字号；减少透明度时，磨砂区域改用实色背景。
- 「桌面切换」默认关闭。启用后，在屏幕顶部 8 像素内向上滚动切到上一个虚拟桌面，向下滚动切到下一个。顶部提示线可以单独关闭。
- 「浏览器显隐」默认关闭。启用后在 Edge 或 Chrome 中按 **Alt+Q** 收起当前窗口，再按恢复整批；可改快捷键、勾选 Firefox / Brave，或收起当前桌面上同款、所选浏览器的全部非最小化窗口。
  - 在其他应用中按键，若没有待恢复窗口，默认唤回本次运行最近使用的已选浏览器（包括无痕或已最小化窗口），可关闭。不会启动浏览器或切换虚拟桌面。
  - 从工具页「全部恢复」或托盘「恢复浏览器」也能找回窗口。不会定时弹回；异常退出后重新打开 ToolNest 再恢复。仅收起窗口，不是应用锁，不保存网址、标题或页面内容。
  - 静音默认关闭。只处理能确认归属的独立音频会话，多窗口共享或浏览器使用独立音频进程时跳过。

### 输入法同步（预览）

按 `Ctrl+7` 进入「输入法同步」，按需安装终末地与万象 Base 全拼。无需登录即可安装，不会更改 Windows 默认输入法。组件下载支持断点续传和低速换源。输入法安装器未签名，运行前会校验文件，并由 Windows 请求管理员确认。

首次安装万象时，如果提示「自动部署未能启动（0xc0000142），万象文件已就位」，请保持 ToolNest 运行，按 `Win` 搜索并打开「【终末地】重新部署」。等维护结束后回到工具箱，点击「检查部署结果」。检查不会再次启动部署器；只有检测到已生成的万象方案、词典和启用配置后才继续验证组件。

已有受支持的独立版时，**不要先卸载**。在原用户账户中填写专用私有仓库的数字 ID，验证、备份并确认接管后，再检查最近同步结果。隐藏到托盘后继续同步，完全退出 ToolNest 后停止。个人词库不进入 PATH 快照或 ToolNest 的公开仓库。

通过「验证组件」后，可开启「空闲时更新万象」或点击「检查更新」。工具箱只安装已验证的兼容方案和模型，检测到本机修改会暂停，升级终末地需单独确认。

#### 在多台电脑同步个人词库

1. 第一次使用时，准备一个本人名下的私有仓库并添加 README。给 [ToolNest Dictionary Sync](https://github.com/apps/toolnest-dictionary-sync/installations/new) 选择 **Only select repositories**，只勾选这个仓库。已有词库请用原仓库，已安装此应用可跳过。
2. 在「个人词库」点「开启同步」。复制设备码，在 GitHub 核对应用名后授权，再回到工具箱确认仓库。设备码只在本人发起登录时使用，不要发给他人。
3. 首台设备设置至少 16 个字符的词库加密口令，保管好原口令。第二台电脑使用同一账号、原仓库和原口令，授权文件不能跨设备复制。若云端和本机都没有词条，请用万象输入几个常用词后点「立即同步」。

工具箱只向这个仓库写入加密的 `wanxiang.bin`。设备授权及词库密钥受 Windows 当前用户保护。每 15 分钟检查一次，空闲 60 秒后同步；「最近同步」显示上次成功时间。暂停会保留授权与数据。详见[输入法同步说明](docs/specs/input-sync.md)。

## 常见问题

<details>
<summary>保存之后能撤回恢复操作吗？</summary>

找到恢复前创建的保护快照，重新预览差异并确认要写回的范围。不要在没核对差异时反复恢复。

</details>

<details>
<summary>为什么计划执行了却没有新快照？</summary>

PATH 没有变化时只记检查结果。隐藏到托盘后计划继续，彻底退出后会停止。

</details>

<details>
<summary>滚动鼠标会切换桌面吗？</summary>

默认关闭。只在启用「桌面切换」后，屏幕顶部 8 像素以内的滚轮动作才用于切换。

</details>

## 反馈与贡献

[反馈问题](https://github.com/zxbdzh/toolnest/issues/new?template=bug_report.yml) · [提出建议](https://github.com/zxbdzh/toolnest/issues/new?template=feature_request.yml) · [贡献指南](CONTRIBUTING.md)

请用虚构目录名说明顺序，例如「工具甲排在工具乙之前」 变成 `C:\B;C:\A`，不要上传自己的 PATH、快照或代理信息。

## 开发与验证

需要 Go 1.27.4、Windows 11 x64；依赖锁在 `go.mod/go.sum`。主程序是纯 Go 原生 UI，不需要 Node 或 WebView 前端。

```powershell
go test ./...
go vet ./...
go run .
```

`go run .` 会显示应用窗口。普通测试不显示窗口；真窗口验收需要明确授权后独立执行，不在用户使用电脑时抢焦点。发布、安装或恢复真实 PATH 与自动测试分开。

```powershell
pwsh -File .\scripts\build.ps1 -Task test -Go '<Go 1.27.4 的 go.exe>'
pwsh -File .\scripts\build.ps1 -Task format -Go '<Go 1.27.4 的 go.exe>'
```

默认数据根 `%LOCALAPPDATA%\ToolNest`，程序安装根 `%LOCALAPPDATA%\Programs\ToolNest`。备份只保存注册表原始类型／字节，不修改 PATH；恢复必须经过差异预览、范围确认与保护快照。自启和自动备份默认关闭。

发布构建会生成多尺寸图标、验证 GUI 子系统、构建 NSIS 安装器并校验签名更新资产。签名私钥始终保存在仓库外。

- [正式规格](docs/specs/toolnest-v1.md)：产品范围、实现决定、工程默认值、测试与发布待配置项。
- [领域词表](GLOSSARY.md)：统一产品内概念。
- [框架与产品方向决定](docs/adr/0001-mygo-toolbox.md)。
- [应用内计划与运行状态决定](docs/adr/0002-in-app-scheduling.md)。
- [液态玻璃材质与 Apple 式动效重构决定](docs/adr/0004-liquid-glass-apple-motion.md)。
- [滚轮切换虚拟桌面](docs/adr/0005-desktop-switch-tool.md)与[顶部提示](docs/adr/0006-trigger-zone-band.md)。
- [系统设置式界面与清晰蓝配色](docs/adr/0007-system-settings-interface.md)。
- [Magpie 与 MyGo 的安装更新调研](docs/research/installation-and-updates.md)。
- [安装与发布](packaging/README.md)：测试签名、Authenticode、发布门禁与数据保留。
- [发布说明](docs/releases/0.0.14.md)。
- [第三方许可](THIRD_PARTY_NOTICES.md)。

当前版本面向 Windows 11 x64，采用应用内磨砂、清晰的内容层次和跟随系统的明暗主题；具备软件内部备份计划、托盘与关闭记忆、安装包和自动更新，网络使用工具箱公共代理配置。安装、代理下载与跨版本更新均属于验收范围。

已有回归覆盖原始 PATH 保真、保护快照、失败回滚、计划、代理和更新验证；独立测试安装链已验证首次使用、备份恢复、跨版本更新、卸载和重装保留数据。真实 Explorer 托盘、登录自启、UAC 和物理多显示器 DPI 仍需不同设备继续验证。

旧 PathGuard 快照通过应用内确认复制导入；旧程序、自启与计划任务不自动迁移或停用，归属不明的入口保持原状。

## 许可

[MITNC-1.0](LICENSE)。
