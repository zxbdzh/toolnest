# 参与 ToolNest

[README.md](README.md) · [Pull Requests](https://github.com/zxbdzh/toolnest/pulls)

在 `master` 上新建分支。先看[规格](docs/specs/toolnest-v1.md)和[开发环境](README.md#开发与验证)。

**复现 PATH 顺序问题**请用虚构目录，注明用户或系统范围，以及变量、空项、重复项是否保留。不要提交真实快照、注册表内容和代理凭据。

- 改备份或恢复时，用隔离数据覆盖无变化、确认前取消、写入失败和回滚，不修改日常使用的 PATH。
- 代码改动核对相关 Go 测试和 `go vet ./...`；界面改动注明 DPI、主题和操作步骤。真窗口、安装器及系统写入另行验收。
- PR 写明实际验证、未验证的范围，以及能否用保护快照撤回。
