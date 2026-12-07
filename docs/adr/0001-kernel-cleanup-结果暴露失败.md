# ADR-0001 内核清理的失败在结果中暴露

## 状态

已采纳，2026-12-03。（步骤集合已被 [ADR-0003](./0003-受保护并发裁剪与分级内核清理.md) 修订为按 `CleanupTier` 分级的 2/3/4 步；三值 `KernelOutcome`、`KernelFails` 与`深度模式`判定规则不变。）

## 背景

`runKernelMemoryCleanup` 连续调用六次 `NtSetSystemInformation`，把六步结果压成一个 `anyOK bool` 返回给 `OptimizeResult.KernelCleaned`；`enablePrivilege` 的返回值被调用方丢弃，并且只判断 `AdjustTokenPrivileges` 返回非零，没有检查 `GetLastError`。

因此两件事不可观测：哪一步失败、为什么失败；以及特权实际没有被授予（`ERROR_NOT_ALL_ASSIGNED`）。

## 决策

1. `OptimizeResult.KernelCleaned bool` 换成 `Kernel KernelOutcome` 与 `KernelFails []KernelFailure`：
   - `KernelSkipped`：未提权，内核清理未调用，`KernelFails` 为空。
   - `KernelFailed`：已提权，六步全部失败。
   - `KernelCleaned`：已提权，至少一步成功。
2. `KernelFails` 按步骤顺序记录失败步骤的 `Reason`，成功步骤不占位。
3. 特权真实授予的判定是 `AdjustTokenPrivileges` 返回非零且 `GetLastError` 等于 `ERROR_SUCCESS`；判定结果随该步失败进入 `KernelFailures`。
4. `NtSetSystemInformation` 与特权申请收进内部 seam（`SystemInfoSetter`、`PrivilegeEnabler`），`RunMemoryOptimization` 接受它们作为参数，生产使用真实 `LazyProc` 的 adapter，测试使用固定返回序列的 adapter。
5. 深度模式徽标的条件是 `KernelOutcome == KernelCleaned`。

## 后果

- 部分成功仍是深度模式；`--cli` 输出逐条失败原因。
- 新增或删除一步只改 `kernelSteps` 与 `KernelFailure.Step` 常量，`OptimizeResult` 的形状不变。
- 六步的 class 与缓冲区布局（`SystemFileCacheInformation` 的两个 `-1`、`CombinePhysicalMemoryInformation` 的 Flags=0、`SystemMemoryListInformation` 的 2/3/4/5）集中在 `runKernelMemoryCleanup` 内，不经过 seam。

## 权衡

没有采用“全部成功才算深度模式”：一步失败不应把其余五步清掉的缓存说成没清掉；失败已经通过 `KernelFails` 可见。