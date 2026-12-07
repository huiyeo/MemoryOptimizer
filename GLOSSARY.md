# GLOSSARY

MemoryOptimizer 的领域词汇。Issue、refactor 提案、测试名在命名领域概念时使用这里的术语，不要漂移到下列标记为“避免”的说法。

## OptimizeResult

一次 `RunMemoryOptimization` 的完整结果：`Before` / `After` 两份 `MemorySnapshot`、`FreedBytes`、`Elevated`、`TrimmedProcs`、`SkippedProcs`、`Tier`（`清理档位`）、`Trigger`（触发来源），以及内核清理部分的 `Kernel`。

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

通过冷却期、低收益指数退避与全屏/演示状态检测，阻止自动优化在内存刚需或专注场景下反复空转的保护机制。
