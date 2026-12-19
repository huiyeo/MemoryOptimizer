# MemoryOptimizer

Windows 内存优化工具，使用 Go 编写，零第三方依赖，直接调用 Windows API 完成工作集裁剪与内核内存清理。

## 构建与检查

统一门禁脚本为 `./scripts/check.sh`；Linux、WSL2、Windows 原生沙箱环境与推送约束见 `docs/agents/build.md`。

## 代码分层

- 算法、解析、状态机与持久化放在无平台后缀的 `.go` 文件（Linux 可直接 `-race` 单测）。
- Win32 API 调用集中在 `*_windows.go`，经函数类型 seam 注入纯逻辑层。模块清单见 `README.md`。

## Agent skills

- **Coding standards（仅评审时读取）**：`docs/coding-standards.md`。
- **Issue tracker**：GitHub Issues（`huiyeo/MemoryOptimizer`），通过 `gh` CLI 操作。见 `docs/agents/issue-tracker.md`。
- **Triage labels**：五个默认 triage roles（`needs-triage`、`needs-info`、`ready-for-agent`、`ready-for-human`、`wontfix`）。见 `docs/agents/triage-labels.md`。
- **Domain docs**：Single-context（`GLOSSARY.md` + `docs/adr/`）。见 `docs/agents/domain.md`。
