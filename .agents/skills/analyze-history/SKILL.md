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

1. **解析与汇总**：运行复用脚本输出结构化表格（跳过空行与损坏行，兼容 Go 7 位小数时间戳；若日志或配置位于 `/mnt/c` 或 `/mnt/d`，须切出受限沙箱执行）：

   ```bash
   python3 scripts/analyze-history.py <history.jsonl> --config <config.json>
   ```

   脚本自动汇总总体次数/跨度/日均、`tier × verdict`、`freed`/`retained`/`rebound_pct`/`extra_fault_bytes`/`trimmed`/`skipped`/`commit_pct` 中位数与 P90、趋势预测抢跑候选、短间隔连发与非 `useful` 明细。
2. **对照信号诊断**（结合当前 `config.json`、`GLOSSARY.md` 与 ADR-0011）：
   - `harmful` 占比偏高（> 20%）：检查集中在哪个档位；若旧版日志中出现低 `rebound_pct`（< 15%），说明 `harmful_refault_pct` 受并发磁盘 I/O 干扰（ADR-0011 已增加 `harmfulMinReboundPct = 15%` 联合门控）；若高回弹且高硬缺页，说明该档位或趋势触发过激。
   - 低于瞬时 `light` 阈值的 `auto` 占比偏高：评估是否收紧 `trend_window_samples` / `trend_horizon_sec` 或提高 `cooldown_sec` / `low_yield_min_freed_mb`。
   - `rebounded` 占比偏高（> 30%）：检查 `trimmed` 数量与时段，优先考虑调大 `idle_trim_min_sec` 或把高频反弹软件加入 `protected_processes`。
   - `retained` 中位数长期接近 0 或为负：评估触发阈值是否过早，或 `low_yield_min_freed_mb` 是否需要收紧。
   - `unknown` 占比偏高：排查是否存在窗口期内高频连续触发或频繁退出打断 60 秒复测。
3. **产出建议**：用表格对比“当前观测 → 根因假设 → 建议改动（仅改 `config.json` 还是需要修订代码/ADR）”，不直接修改代码，待用户确认后再落地。
