# MemoryOptimizer

Windows 内存优化工具，使用 Go 编写，直接调用 Windows API 完成工作集裁剪与内核内存清理。

## 构建

```
go build -ldflags="-H windowsgui" .
```

`rsrc` 工具生成 `resource.syso`（已列入 `.gitignore`，构建前需要重新生成）：

```
rsrc -manifest app.manifest -ico app.ico
```

## Agent skills

### Issue tracker

Issues 存放在 GitHub Issues（`huiyeo/MemoryOptimizer`），通过 `gh` CLI 操作。见 `docs/agents/issue-tracker.md`。

### Triage labels

使用五个默认 triage roles：`needs-triage`、`needs-info`、`ready-for-agent`、`ready-for-human`、`wontfix`。见 `docs/agents/triage-labels.md`。

### Domain docs

Single-context：repo 根目录 `GLOSSARY.md` + `docs/adr/`。见 `docs/agents/domain.md`。
