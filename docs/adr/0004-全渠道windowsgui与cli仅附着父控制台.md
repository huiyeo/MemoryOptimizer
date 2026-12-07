# ADR-0004 全渠道 windowsgui 与 cli 仅附着父控制台

## 状态

已采纳，2026-12-07。

## 背景

此前仅 Release workflow 使用 `-H=windowsgui`，本地构建说明与 CI 默认编译为控制台子系统，导致本地运行、开机自启或 UAC 提权重拉起时会弹出控制台黑框。

## 决策

1. 本地构建指南、CI 与 Release 全部统一默认使用 `-ldflags "-H=windowsgui"` 编译为 GUI 子系统，确保双击、托盘驻留、开机自启与 UAC 提权全程绝不弹出控制台窗口。
2. `--cli` 诊断模式仅在 stdout 尚未重定向时调用 `AttachConsole(ATTACH_PARENT_PROCESS)` 附着已有父控制台输出文本，绝不调用 `AllocConsole` 新建控制台窗口。

## 权衡与后果

- 无需维护双二进制文件，也避免了启动后调用 `FreeConsole` 造成瞬时黑框闪烁。
- 在无父控制台环境下直接带 `--cli` 启动不会弹出窗口显示输出，符合零控制台弹窗的底线约束。
