# 鼠标滚轮切换虚拟桌面：屏幕顶部触发，模拟按键切换，读注册表循环

日期：2026-12-18。状态：用户确认设计，尚未实现。

用户希望在 ToolNest 里加入原先在 MousePlus 使用的滚轮切换桌面。Windows 没有公开的切换虚拟桌面接口，MyGo 也没有鼠标钩子和按键模拟，所以这个工具自己装低级鼠标钩子捕获滚轮，用模拟 Ctrl+Win+←/→ 切换，读注册表拿到桌面列表和当前桌面来实现循环。

## 行为

- 触发：光标在所在屏幕顶部 8 像素内滚动滚轮；每块屏幕的上边缘都算。
- 方向：上滚切到上一个桌面，下滚切到下一个桌面。
- 循环：到头回到另一端。在最后一个桌面继续下滚（或在第一个桌面继续上滚）时，反方向连按「桌面数 − 1」次。读不到桌面列表时退回不循环，页面状态标明循环不可用。
- 连续滚动：一格切一个，切换后 300 毫秒内的滚动忽略。
- 触发的那一下滚轮不传给下面的窗口；其他程序注入的滚轮事件不触发。
- 入口是侧栏工具页「桌面切换」，默认关闭；开启时若开机自启是关的，询问是否同时开启。托盘不加开关。

## 实现路线与理由

- 钩子：`SetWindowsHookEx(WH_MOUSE_LL)` 装在独立线程上，自带消息循环，功能开启时安装、关闭或退出时卸载。MyGo 把主线程锁给界面，钩子不能占用主线程。
- 切换：`SendInput` 模拟 Ctrl+Win+←/→。没有采用未公开的 `IVirtualDesktopManagerInternal`：它随 Windows 大版本变化，调用错会让 ToolNest 崩溃，公开版无法保证及时跟进。
- 循环：只读 `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\VirtualDesktops` 的 `VirtualDesktopIDs`（每 16 字节一个桌面）和 `CurrentVirtualDesktop`。PowerToys 的 `VirtualDesktopHelper` 注释写明该列表是真实顺序且始终最新。读注册表不会崩溃；顺序仍要在 3 个桌面上真机确认。
- 动画：跟随系统。Windows 11 的切换动画由资源管理器执行，并看系统的动画设置。ToolNest 不改动画设置，也不向资源管理器注入 DLL（Windhawk 的同类 mod 靠注入 explorer.exe 实现）。页面提示可在「设置 → 辅助功能 → 视觉效果」关闭动画效果。
- 范围：只做这一个动作，不做通用按键、手势或脚本平台，符合 v1 规格的内置模块边界。

## 保持不变

PATH、快照、恢复、计划、代理、更新和托盘生命周期不变。`internal/core` 没有通用工具注册表，这个工具只新增侧栏页面、设置字段和一条后台线程。

## 验收约束

- 自动测试只覆盖判定逻辑（触发区、方向、冷却、循环步数、读不到注册表时退回），不启动真实窗口，不切桌面。
- 真实切换由用户手动验收；Agent 不在用户使用电脑时切换其桌面。
- 真机必验：建 3 个桌面，确认从最后一个下滚回到第一个、从第一个上滚回到最后一个。

## 已知限制

- 管理员窗口和 UAC 弹窗上不触发：主程序拒绝以管理员身份运行。
- 触控板双指滚动在顶部也会触发，第一版不区分。
- ToolNest 未运行时没有这个功能。

依据：[正式规格的产品与模块边界](../specs/toolnest-v1.md)、[PowerToys VirtualDesktopHelper.cs](https://github.com/microsoft/PowerToys/blob/92014c81/src/modules/launcher/Wox.Plugin/Common/VirtualDesktop/VirtualDesktopHelper.cs)、[Windhawk 的 Disable Virtual Desktop Transition Animation](https://github.com/ramensoftware/windhawk-mods/blob/main/mods/disable-virtual-desktop-transition.wh.cpp)。
