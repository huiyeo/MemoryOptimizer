---
name: analyze-history
description: >-
  Analyzes MemoryOptimizer history.jsonl logs to evaluate real-world cleanup
  effectiveness and recommend threshold, tier, or strategy adjustments. Use when
  the user shares history.jsonl or asks to tune SmartGuard, EffectAssessment,
  or idle-trim parameters based on runtime logs.
---

# MemoryOptimizer 运行日志分析（history.jsonl）

基于真实运行生成的 `history.jsonl` 评估当前度量标准与清理策略的有效性，产出数据驱动的调参或 ADR 建议。

## 步骤

1. **解析与汇总**：用 `python3` 读取目标 `history.jsonl`（跳过空行与损坏行），按以下维度输出结构化表格：
   - 总体次数、时间跨度、日均触发次数（拆分 `trigger: auto` vs `manual`）。
   - 各 `tier`（`light` / `balanced` / `aggressive`）的 `verdict` 分布（`useful` / `rebounded` / `harmful` / `unknown`）。
   - `freed`、`retained`、`rebound_pct`、`extra_fault_bytes`、`trimmed`、`skipped` 的中位数与 P90。
   - `commit_pct` 分布及是否频繁伴随高 `rebound_pct`。
2. **对照信号诊断**（结合当前 `config.json` 与 `GLOSSARY.md`）：
   - `harmful` 占比偏高（> 20%）：检查集中在哪个档位；若伴随低 `rebound_pct`，说明 `harmful_refault_pct` 可能被并发磁盘 I/O 误触，建议调高阈值或排查基线速率；若高回弹且高硬缺页，说明该档位过激。
   - `rebounded` 占比偏高（> 30%）：检查 `trimmed` 数量与时段，优先考虑调大 `idle_trim_min_sec` 或把高频反弹软件加入 `protected_processes`。
   - `retained` 中位数长期接近 0 或为负：评估触发阈值是否过早，或 `low_yield_min_freed_mb` 是否需要收紧。
   - `unknown` 占比偏高：排查是否存在窗口期内高频连续触发或频繁退出打断 60 秒复测。
3. **产出建议**：用表格对比“当前观测 → 根因假设 → 建议改动（仅改 `config.json` 还是需要修订代码/ADR）”，不直接修改代码，待用户确认后再落地。
