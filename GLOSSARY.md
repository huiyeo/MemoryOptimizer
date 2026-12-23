# GLOSSARY

MemoryOptimizer 的领域词汇。Issue、refactor 提案、测试名在命名领域概念时使用这里的术语，不要漂移到下列标记为“避免”的说法。

## OptimizeResult

一次 `RunMemoryOptimization` 的完整结果：`Before` / `After` 两份 `MemorySnapshot`、`FreedBytes`（可用内存增量，不等于真实持续收益）、`Elevated`、`TrimmedProcs`、`SkippedProcs`、`Tier`（`清理档位`）、`Trigger`（触发来源）、内核清理部分的 `Kernel`，以及用于闭环度量的 `PagingBefore` / `PagingAfter` 与 `ListsBefore` / `ListsAfter`。

## MemorySnapshot

一次 `GlobalMemoryStatusEx` 采样：物理内存总量、可用量、已用量、占用百分比，以及提交内存总量（Commit Charge）、提交上限（Commit Limit）与提交占用百分比。

## KernelOutcome

内核清理的总体结局，三值：

- `KernelSkipped`：进程未提权，内核清理从未被调用。
- `KernelFailed`：进程已提权，但当前清理档位的内核清理步骤全部失败。
- `KernelCleaned`：进程已提权，至少一步成功。

避免：用 `KernelCleaned bool` 表达同样的事（布尔值无法区分“没调用”与“调用了但失败”）。

## KernelFailure

一步内核清理失败的原因，按步骤顺序出现在 `OptimizeResult.KernelFails` 中；成功一步不占位。`Reason` 携带该步的系统返回码，特权被拒时是 `ERROR_NOT_ALL_ASSIGNED`。

## 深度模式

UI 徽标，条件为 `KernelOutcome == KernelCleaned`。部分成功仍显示深度模式。

避免：“管理员模式”（提权是手段，不是用户看到的结果）。

## PrivilegeEnabler

内部 seam：为当前进程令牌申请一个特权，并返回真实授予状态。只有 `AdjustTokenPrivileges` 返回非零且 `GetLastError` 为 `ERROR_SUCCESS` 才算 Granted。

## SystemInfoSetter

内部 seam：`NtSetSystemInformation` 的一次调用，返回 NTSTATUS。

## 清理档位（CleanupTier）

单次优化的清理力度等级，分三档：`轻度`（`TierLight`）、`均衡`（`TierBalanced`）、`强力`（`TierAggressive`），与权限维度的`深度模式`正交。

避免：把最高清理档位称为“深度模式”或“深度清理”。

## 智能守护（SmartGuard）

驻留系统托盘的后台监测与调度循环，按内存压力、持续时间、冷却与专注状态决定何时静默触发哪个`清理档位`。

避免：“后台定时器”“守护线程”。

## 进程保护名单（ProcessGuardList）

工作集裁剪时必须跳过的进程集合，由内置不可覆盖的核心系统进程、本工具自身与用户自定义白名单组成。

避免：“黑名单”“排除列表”。

## 防抖动抑制（ThrashingGuard）

通过冷却期、低收益指数退避、`效果评估`回馈的`档位上限`与全屏/演示状态检测，阻止自动优化在内存刚需或专注场景下反复空转的保护机制。

## 效果评估（EffectAssessment）

一次优化完成 `rebound_window_sec` 后复测得到的闭环结论，包含净保留字节数（`RetainedBytes`）、`回弹`比例（`ReboundPct`）、额外硬缺页读回字节数（`ExtraHardFaultBytes`）及四值结论（`unknown` / `useful` / `rebounded` / `harmful`）。

## 回弹

复测时可用内存相比清理刚结束时回落的比例（相对于 `FreedBytes`）；达到 `rebound_pct` 阈值时判定为 `rebounded`。

## 有害清理

复测窗口内`回弹`比例达到 `15%`（`harmfulMinReboundPct`）且扣除基线速率后的额外硬缺页读回字节数达到 `FreedBytes` 的 `harmful_refault_pct` 比例时，判定该次清理为 `harmful`（避免并发磁盘 I/O 在低`回弹`时误触，见 ADR-0011）。

## 档位上限（tierCap）

`ThrashingGuard` 动态维护的后台自动优化最高允许`清理档位`，默认`强力档`；遇到`有害清理`时下调，在`有效`运行或负载回落后恢复。

## 优化历史

保存在配置目录旁 `history.jsonl` 中的滚动记录，保存每次优化的结果与`效果评估`摘要，供托盘菜单展示当日统计与阈值调优参考。

## 闲置裁剪（ActivityTracker）

通过 `SetWinEventHook(EVENT_SYSTEM_FOREGROUND)` 追踪各进程最近一次位于前台的时间，并在后台自动优化时跳过距上次前台不足 `idle_trim_min_sec` 秒的进程；从未到过前台的进程视为闲置。

## 提交压力告警（CommitAlert）

当提交内存占比持续达到 `commit_warn_pct` 或 `commit_critical_pct` 时弹出的托盘气泡告警，列出私有提交量最高的 3 个进程；不触发`清理档位`执行。

## 泄漏观察（LeakWatch）

周期性跟踪非核心进程私有提交量（`PagefileUsage`）的历史趋势，当覆盖时长、增长量、当前总量与单调性同时满足阈值时弹出疑似内存泄漏气泡的监测机制。

## 趋势预测

基于最近 `trend_window_samples` 个可用物理内存样本做线性回归，在内存持续下滑时前推 `trend_horizon_sec` 秒预测压力并提前进入持续计数。

## 自适应采样

`SmartGuard` 在低负载或电池模式下使用慢档 `idle_sample_interval_sec` 轮询，在接近阈值、持续计数、提交告警或系统低内存事件唤醒时切至快档 `sample_interval_sec` 轮询的机制。
