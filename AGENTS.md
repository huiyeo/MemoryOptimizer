# MemoryOptimizer

Windows 内存优化工具，使用 Go 编写，直接调用 Windows API 完成工作集裁剪与内核内存清理。

## 构建

`go` 不在 PATH，工具链在 `D:\DEVtools\go-toolchain\go\bin`。构建、检查与推送的具体命令见 `docs/agents/build.md`。

## Agent skills

### Issue tracker

Issues 存放在 GitHub Issues（`huiyeo/MemoryOptimizer`），通过 `gh` CLI 操作。见 `docs/agents/issue-tracker.md`。

### Triage labels

使用五个默认 triage roles：`needs-triage`、`needs-info`、`ready-for-agent`、`ready-for-human`、`wontfix`。见 `docs/agents/triage-labels.md`。

### Domain docs

Single-context：repo 根目录 `GLOSSARY.md` + `docs/adr/`。见 `docs/agents/domain.md`。
