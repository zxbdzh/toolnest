# 输入法同步 · 本地开发与验收

入口：ToolNest → 桌面工具 → 输入法同步（Ctrl+7）。决策见 [ADR 0008](../adr/0008-input-method-sync.md)。仅 Windows 桌面正式启动路径创建此工具；隔离模式不连接真实输入法、GitHub、用户目录或启动项。开发版与已安装版共用 ToolNest 的单实例和用户目录，不能用来并行验收真实接管。

## 启用边界

- **安装**：按需下载已固定摘要的终末地、万象 Base 和简体模型。旧版已部署时先对照官方文件；个人补丁、短语和学习词库不归更新器管理。输入法安装需要用户明确确认，Windows 提权仅交给经校验的终末地安装器。不要用另一个管理员账号代装。
- **新设备**：引导用户自己初始化一个仅供词库使用的私有仓库，选择仅安装到该仓库。统一 GitHub App 开启设备授权，仓库 Contents 读写、Metadata 只读。账号、授权、加密口令和仓库 ID 不进入公开构建。GitHub App 还未配置时本地安装仍可用。
- **独立版迁移**：在同一 Windows 用户下填写旧仓库数字 ID（已登录的 GitHub CLI 可用 `gh api repos/OWNER/REPO --jq .id` 在本机查看）。这是旧版授权保护绑定的仓库标识，不是令牌。先验证仓库可见性、应用授权、密文与本机备份，再请求确认。只有已识别的独立版 Go 程序、自启和当前会话才允许交接。旧授权到期且公共应用不可用时，先在原应用续期。遇到未知安装不修改。交接失败尝试恢复原始自启和运行状态，不删除旧程序。不要把其他电脑的授权文件复制过来。
- **后台**：每 15 分钟到期，键鼠空闲 60 秒再合并，恢复后补查一次；隐藏到托盘继续，退出停止。应用退出时等待写入结束，待授权请求可取消。应用更新、PATH 写入和输入法操作共用互斥入口。停用个人同步不影响公共组件更新和整个工具箱的自启。

## 个人同步的构建配置

从 0.0.13 起，`internal/ime/catalog.go` 内置 [ToolNest Dictionary Sync](https://github.com/apps/toolnest-dictionary-sync) 的公开标识。GitHub App 开启设备授权和授权过期，不需要在客户端配置应用私钥或客户端密钥。设备登录和续期使用应用公开的 Client ID，账号和加密密钥由 Windows 本机保护。独立版已接管的设备仍使用原应用身份续期，主动重新授权时核对同一仓库和分支。

- `GitHubClientID`、`GitHubAppID`、`GitHubSlug` 对应 Client ID、数字应用 ID 和应用短名称。用 `TestIMEPublishedSync` 检查发布配置。设置 `TOOLNEST_IME_LIVE_DEVICE=1` 后运行 `TestIMELiveDeviceCode` 可核对 GitHub 公开资料、设备码签发和未确认设备的首次轮询，不输出设备码，不登录或访问个人仓库。
- 以终末地部署目录中各自的方案和词典为准。新版连接时确认同步范围，旧设备继续同步万象，可在「个人词库」加入雾凇。接管独立版时仍须验证和备份万象。组件更新依旧只管理万象。
- `wanxiang.bin` 沿用原格式和设备记录。雾凇使用 `rime_ice.bin`，共用仓库和加密口令，按文件名校验密文和词库标识，分别保存各设备的合并记录。已见过的远端文件消失时暂停写入。没有本地词库和云端快照的方案跳过，不生成占位文件。
- `TestIMEDeviceConnection` 和 `TestIMETwoDictionaries` 使用临时目录、模拟 GitHub 和合成词库，覆盖原授权加入雾凇、单独使用雾凇、双词库合并、错误口令、快照异常、令牌刷新、暂停和恢复。

## 万象兼容清单

从 0.0.9 起，程序内置 [独立公钥](../../internal/ime/catalog.pub)，匿名读取主分支的 [签名清单](../../components/wanxiang.json)。原始文件站点不可达时改走 GitHub Contents API；收到无效签名或过大清单直接停止。不借用软件更新公钥，也不使用词库授权。已验证的设备沿用原开关。启用后每隔 24 小时，待键鼠空闲后检查一次；也可手动检查并更新。

清单外层为 JSON `Payload`、`Signature` 两个 Base64 字段，签名覆盖载荷原始字节。载荷对应 `internal/ime/catalog.go` 的 `Bundle`，`Sequence` 从内置基线 1 递增；同序号不允许替换内容。`Installer`、`Scheme`、`Model` 分别指定 `Version`、`Path`（GitHub 项目 release 相对路径）、`Hash`（小写 SHA-256）、`Size`（字节）。只发布已做兼容性验证的组合。终末地必须单独确认升级；万象整包含 Lua 脚本，只有匹配签名清单、对应客户端版本且本地原件未改时才自动替换。匹配失败显示冲突清单，暂停自动更新。保留上版被替换的文件，部署或写入状态失败时还原并尝试重新部署。断电中断须保留现场与备份，人工核对后再恢复。

签发在 Windows 仓库根目录操作，先核对三个原件的来源、大小、SHA-256 和隔离部署结果。准备好 `Bundle` JSON 后，以原签发账户运行 `go run ./scripts/imecatalog -input <已核验组合.json> -out <仓库外全新绝对目录>`。只在首次建立信任根时加 `-init`；私钥由当前 Windows 用户的 DPAPI 保护，不进入仓库、发布包或 CI。日常签发复核已提交的公钥与上份清单，只更新 `components/wanxiang.json`。丢失密钥需通过软件更新分发新公钥，不要在线替换信任根。

发布前执行 `TestIMEPublishedCatalog`；清单上线后设置 `TOOLNEST_IME_LIVE_CATALOG=1` 执行 `TestIMELiveCatalog`，核对两条匿名线路与提交一致，不部署组件。

## 验证

`TestIME*` 覆盖合成仓库、密文与 Windows 当前用户保护、退出锁、失效回答、组件验签、文件保护和回滚、页面点击与离屏渲染。`TOOLNEST_IME_FIXTURES` 可指向带固定摘要的三份原件；仅在临时目录解包并模拟部署，不执行安装。`TOOLNEST_IME_SHOTS` 指定截图目录，画面使用合成状态。正式签名、公开应用注册、真实双机接管、UAC 安装和公开发布需要独立授权与验证。
