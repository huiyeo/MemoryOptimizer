# GLOSSARY

MemoryOptimizer 的领域词汇。Issue、refactor 提案、测试名在命名领域概念时使用这里的术语，不要漂移到下列标记为“避免”的说法。

## OptimizeResult

一次 `RunMemoryOptimization` 的完整结果：`Before` / `After` 两份 `MemorySnapshot`、`FreedBytes`、`Elevated`、`TrimmedProcs`，以及内核清理部分的 `Kernel`。

## MemorySnapshot

一次 `GlobalMemoryStatusEx` 采样：物理内存总量、可用量、已用量与占用百分比。

## KernelOutcome

内核清理的总体结局，三值：

- `KernelSkipped`：进程未提权，内核清理从未被调用。
- `KernelFailed`：进程已提权，但六步全部失败。
- `KernelCleaned`：进程已提权，至少一步成功。

避免：用 `KernelCleaned bool` 表达同样的事（布尔值无法区分“没调用”与“调用了但失败”）。

## KernelFailure

一步内核清理失败的原因，按步骤顺序出现在 `OptimizeResult.KernelFails` 中；成功一步不占位。`Reason` 携带该步的系统返回码，特权被拒时是 `ERROR_NOT_ALL_ASSIGNED`。

## 深度模式

UI 徽标，条件为 `KernelOutcome == KernelCleaned`。部分成功仍显示深度模式，失败明细只出现在 `--cli` 输出。

避免：“管理员模式”（提权是手段，不是用户看到的结果）。

## PrivilegeEnabler

内部 seam：为当前进程令牌申请一个特权，并返回真实授予状态。只有 `AdjustTokenPrivileges` 返回非零且 `GetLastError` 为 `ERROR_SUCCESS` 才算 Granted。

## SystemInfoSetter

内部 seam：`NtSetSystemInformation` 的一次调用，返回 NTSTATUS。