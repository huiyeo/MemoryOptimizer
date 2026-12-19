# Coding Standards（Review 专用）

本文件仅在代码评审阶段读取，收录 linter 无法替代的判断规则。机械检查（`gofmt`、`go vet`、`//nolint` 拦截、竞态测试与 Windows 交叉构建）由 `./scripts/check.sh` 与 CI 执行。

## 1. Win32 结构体与内存边界

- 解析 Windows 内核结构体（如 `SYSTEM_PERFORMANCE_INFORMATION`、`SYSTEM_PROCESS_INFORMATION`）时，偏移量须注明权威出处（如 phnt），并在 `amd64` 单测中用 `unsafe.Offsetof` 校验。
- 解析变长缓冲区或内嵌指针时，使用纯整数偏移（如 `ptr - base`）完成边界检查后再切片，避免 `uintptr → unsafe.Pointer` 转换。

## 2. 纯逻辑与平台 Seam 分层

- 新增策略、解析、状态机、格式化与持久化逻辑放入无平台后缀的 `.go` 文件，确保 Linux 下可直接运行 `go test -race ./...`。
- Win32 API 调用集中在 `*_windows.go`，通过函数类型 seam（如 `systemProbe`、`setSystemInformation`）注入纯逻辑层。

## 3. 配置演进与兼容

- `Config` 新增键时确保缺失键保留默认值；允许显式 `0` 关闭能力的字段（如 `idle_trim_min_sec`、`min_disk_free_mb`）不得被 `Normalize` 误覆写。
- 重命名配置键时在 `LoadConfig` 阶段完成旧键迁移（新键优先），并确保 `SaveConfig` 只写出新键。

## 4. 领域策略与 ADR 一致性

- 改动 `SmartGuard` 触发/缩放、`CleanupTier`、`ProcessGuardList` 或 `KernelOutcome` 语义时，术语对齐 `GLOSSARY.md`，并确认 16 GB 参考机基线行为无意外回归。
- 推翻或修订既有 ADR 决策时，新增 ADR 记录原因与权衡，并在旧 ADR 的“状态”行标注修订引用。

## 5. 注释信噪比

- 注释仅说明外部硬约束（Windows API/协议限制、32 位计数器回绕、不可推导的业务前提），不复述代码本身在做什么。
