---
name: batch-ci-release
description: >-
  Guides staged GitHub Actions verification and tag-based releases for
  MemoryOptimizer. Use when the user asks to push changes in batches for
  windows-latest CI validation or cut a new v* release tag.
---

# 分批推送 CI 验证与自动发版

借助 `windows-latest` CI 分批实测 Win32 代码并完成 tag 发版。

## 步骤

1. **本地门禁**：在推送前先运行 `./scripts/check.sh`，确保 `gofmt`、禁令检查、Linux `-race` 与 Windows 交叉编译全部通过。若在 WSL2 下（注意受限沙箱会隐藏 `/mnt/c`，须在非沙箱下运行），可先按 `docs/agents/build.md` 分支 2 在本机实测 `memopt_test.exe`。
2. **检查 Win32 实测覆盖**：若本批改动新增或修改了 `*_windows.go` 中的系统调用或内核结构体偏移，确认 `memopt_windows_test.go` 已有对应的只读实测用例。
3. **分批推送与实时跟踪**（Git 写操作与 `gh` 命令需具备凭据与网络权限）：
   - 按功能阶段逐批推送到 `origin/main`。
   - 推送后获取最新 Run ID：`gh run list --workflow ci.yml --limit 3 --json databaseId,headSha,status,conclusion,url`。
   - 等待两个 Job（`linux-race` 与 `check` 含 `--once` 冒烟）全部通过：`gh run watch <id> --exit-status`。
   - 任意批次失败时先执行 `gh run view <id> --log-failed` 定位根因，修复后再继续下一批。
4. **打标签发版（仅在用户确认发版时执行）**：
   - 查看已有版本：`git tag -l --sort=-v:refname | head -5`。
   - 打标签并推送：`git tag vX.Y.Z && git push origin vX.Y.Z`。
   - 跟踪发版流水线：`gh run list --workflow release.yml --limit 3` + `gh run watch <id> --exit-status`。
   - 核验发布产物：`gh release view vX.Y.Z --json url,isDraft,isPrerelease,assets`，确认 `MemoryOptimizer.exe` 与 `MemoryOptimizer.exe.sha256` 均已上传且非草稿。
