# Issue tracker：GitHub

本仓库的 issues 与 specs 存放在 GitHub Issues（`huiyeo/MemoryOptimizer`），通过 `gh` CLI 操作（在 clone 内运行时自动推断仓库）。

## 常用操作

- **创建**：`gh issue create --title "..." --body "..."`（多行正文写入文件后用 `--body-file` 传入）。
- **读取**：`gh issue view <number> --json number,title,body,labels,comments`。
- **列表**：`gh issue list --state open --json number,title,body,labels,comments --jq '[.[] | {number, title, body, labels: [.labels[].name], comments: [.comments[].body]}]'`，按需加 `--label` / `--state`。
- **子任务**：`gh issue create --parent <parent> ...` 或 `gh issue edit <parent> --add-sub-issue <child>`（`gh` 2.94+；不可用时在正文顶部写 `Part of #<parent>`）。
- **阻塞依赖**：`gh issue create --blocked-by <n>,<n> ...` 或 `gh issue edit <child> --add-blocked-by <blocker>`（不可用时在正文顶部写 `Blocked by: #<n>, #<n>`）。
- **未关闭阻塞数**：`gh issue view <n> --json blockedBy --jq '[.blockedBy.nodes[] | select(.state == "OPEN")] | length'`。
- **评论 / 标签 / 关闭**：`gh issue comment <n> --body "..."`、`gh issue edit <n> --add-label/--remove-label "..."`；关闭前先发说明评论再 `gh issue close <n>`。

仅向用户自己的仓库提交 issue。**PRs as a request surface: no.**
