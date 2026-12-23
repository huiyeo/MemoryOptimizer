#!/usr/bin/env python3
"""Analyze MemoryOptimizer history.jsonl logs with optional config.json context."""

import argparse
from collections import Counter, defaultdict
import datetime
import json
import math
from pathlib import Path
import statistics
import sys

DEFAULT_CONFIG = {
    "threshold_mode": "auto",
    "light_load_pct": 75,
    "light_max_avail_mb": 4096,
    "balanced_load_pct": 85,
    "balanced_max_avail_mb": 2048,
    "balanced_floor_avail_mb": 1536,
    "aggressive_load_pct": 92,
    "aggressive_max_avail_mb": 1024,
    "cooldown_sec": 300,
    "low_yield_min_freed_mb": 128,
    "harmful_refault_pct": 50,
    "rebound_pct": 80,
}

REFERENCE_RAM_BYTES = 16 * 1024 * 1024 * 1024
THRESHOLD_SCALE_MIN = 0.5
THRESHOLD_SCALE_MAX = 2.5
HARMFUL_MIN_REBOUND_PCT = 15
SHORT_GAP_SEC = 1200


def parse_ts(raw: str) -> datetime.datetime:
    # Python < 3.11 or strict parsers can choke on Go's 7-digit fractional seconds.
    if raw.endswith("Z"):
        raw = raw[:-1] + "+00:00"
    if len(raw) >= 6 and raw[-3] == ":" and raw[-6] in ("+", "-"):
        base, tz = raw[:-6], raw[-6:]
    else:
        base, tz = raw, ""
    if "." in base:
        dt_part, frac = base.split(".", 1)
        frac = (frac + "000000")[:6]
        raw = f"{dt_part}.{frac}{tz}"
    return datetime.datetime.fromisoformat(raw)


def p90(vals):
    if not vals:
        return 0.0
    ordered = sorted(vals)
    idx = (len(ordered) - 1) * 0.9
    lo = int(idx)
    hi = min(lo + 1, len(ordered) - 1)
    return ordered[lo] + (ordered[hi] - ordered[lo]) * (idx - lo)


def mb(num_bytes: float) -> float:
    return num_bytes / (1024 * 1024)


def load_config(path: str | None) -> dict:
    cfg = dict(DEFAULT_CONFIG)
    if not path:
        return cfg
    data = json.loads(Path(path).read_text(encoding="utf-8"))
    if isinstance(data, dict):
        for k in cfg:
            if k in data and data[k] is not None:
                cfg[k] = data[k]
    return cfg


def scaled_light_avail_mb(cfg: dict, total_bytes: float) -> float:
    base = float(cfg["light_max_avail_mb"])
    if str(cfg.get("threshold_mode", "auto")).strip().lower() == "fixed" or total_bytes <= 0:
        return base
    scale = math.sqrt(total_bytes / float(REFERENCE_RAM_BYTES))
    scale = max(THRESHOLD_SCALE_MIN, min(THRESHOLD_SCALE_MAX, scale))
    return max(1.0, round(base * scale))


def load_entries(source: str):
    if source == "-":
        lines = sys.stdin.read().splitlines()
    else:
        lines = Path(source).read_text(encoding="utf-8").splitlines()
    entries = []
    malformed = 0
    for line in lines:
        text = line.strip()
        if not text:
            continue
        try:
            obj = json.loads(text)
            ts = parse_ts(obj["at"])
        except Exception:
            malformed += 1
            continue
        entries.append((ts, obj))
    entries.sort(key=lambda item: item[0])
    return entries, malformed


def render_stats_table(title: str, rows: list[dict]) -> list[str]:
    lines = [f"### 关键指标：{title}（n={len(rows)}）", ""]
    if not rows:
        lines.append("_无记录_")
        lines.append("")
        return lines
    lines.extend([
        "| 指标 | 最小 | 中位数 | P90 | 最大 |",
        "| --- | ---: | ---: | ---: | ---: |",
    ])
    metrics = [
        ("freed (MB)", [mb(r.get("freed", 0)) for r in rows]),
        ("retained (MB)", [mb(r.get("retained", 0)) for r in rows]),
        ("rebound_pct (%)", [r.get("rebound_pct", 0) for r in rows]),
        ("extra_fault_bytes (MB)", [mb(r.get("extra_fault_bytes", 0)) for r in rows]),
        (
            "refault/freed (%)",
            [(r.get("extra_fault_bytes", 0) / r["freed"] * 100) if r.get("freed", 0) > 0 else 0 for r in rows],
        ),
        ("trimmed", [r.get("trimmed", 0) for r in rows]),
        ("skipped", [r.get("skipped", 0) for r in rows]),
        ("before_load (%)", [r.get("before_load", 0) for r in rows]),
        ("after_load (%)", [r.get("after_load", 0) for r in rows]),
        ("before_avail (MB)", [mb(r.get("before_avail", 0)) for r in rows]),
        ("commit_pct (%)", [r.get("commit_pct", 0) for r in rows]),
    ]
    for label, vals in metrics:
        lines.append(
            f"| {label} | {min(vals):.1f} | {statistics.median(vals):.1f} | {p90(vals):.1f} | {max(vals):.1f} |"
        )
    lines.append("")
    return lines


def main() -> int:
    parser = argparse.ArgumentParser(description="Analyze MemoryOptimizer history.jsonl")
    parser.add_argument("history", help="Path to history.jsonl, or '-' for stdin")
    parser.add_argument("--config", help="Optional path to config.json", default=None)
    args = parser.parse_args()

    cfg = load_config(args.config)
    entries, malformed = load_entries(args.history)
    if not entries:
        print(f"无有效记录（损坏行：{malformed}）")
        return 0

    rows = [r for _, r in entries]
    times = [t for t, _ in entries]
    span_hours = (times[-1] - times[0]).total_seconds() / 3600.0
    days = sorted({t.date() for t in times})
    day_count = len(days)

    est_totals = [
        r["before_avail"] / (1.0 - r["before_load"] / 100.0)
        for r in rows
        if 0 < r.get("before_load", 0) < 100 and r.get("before_avail", 0) > 0
    ]
    est_total_bytes = statistics.median(est_totals) if est_totals else float(REFERENCE_RAM_BYTES)
    est_total_gb = est_total_bytes / (1024 ** 3)
    light_avail_th = scaled_light_avail_mb(cfg, est_total_bytes)

    out = [
        "## 运行日志分析汇总",
        "",
        f"- **有效记录 / 损坏行**：{len(rows)} / {malformed}",
        f"- **时间跨度**：{times[0].isoformat()} → {times[-1].isoformat()}（{span_hours:.1f} h，跨 {day_count} 个自然日）",
        f"- **日均触发**：{len(rows) / day_count:.1f} 次/天（auto {sum(r.get('trigger') == 'auto' for r in rows) / day_count:.1f}，manual {sum(r.get('trigger') == 'manual' for r in rows) / day_count:.1f}）",
        f"- **估算物理内存**：~{est_total_gb:.2f} GB（当前有效 light 阈值：load ≥ {cfg['light_load_pct']}% 且 avail < {light_avail_th:.0f} MB，mode={cfg['threshold_mode']}）",
        "",
        "### 按日统计",
        "",
        "| 日期 | 合计 | auto | manual |",
        "| --- | ---: | ---: | ---: |",
    ]
    by_day = defaultdict(Counter)
    for t, r in entries:
        by_day[str(t.date())][r.get("trigger", "unknown")] += 1
    for d in sorted(by_day):
        c = by_day[d]
        out.append(f"| {d} | {sum(c.values())} | {c['auto']} | {c['manual']} |")

    out.extend(["", "### 档位 × 结论分布（tier × verdict）", "", "| tier | 合计 | useful | rebounded | harmful | unknown |", "| --- | ---: | ---: | ---: | ---: | ---: |"])
    tv = defaultdict(Counter)
    for r in rows:
        tv[r.get("tier", "unknown")][r.get("verdict", "unknown")] += 1
    for tier in ["light", "balanced", "aggressive", *sorted(k for k in tv if k not in {"light", "balanced", "aggressive"})]:
        if tier not in tv:
            continue
        c = tv[tier]
        out.append(f"| {tier} | {sum(c.values())} | {c['useful']} | {c['rebounded']} | {c['harmful']} | {c['unknown']} |")

    out.extend(["", "### 触发源 × 档位 × 结论", "", "| trigger | tier | 合计 | useful | rebounded | harmful | unknown |", "| --- | --- | ---: | ---: | ---: | ---: | ---: |"])
    ttv = defaultdict(Counter)
    for r in rows:
        ttv[(r.get("trigger", "unknown"), r.get("tier", "unknown"))][r.get("verdict", "unknown")] += 1
    for (trig, tier) in sorted(ttv):
        c = ttv[(trig, tier)]
        out.append(f"| {trig} | {tier} | {sum(c.values())} | {c['useful']} | {c['rebounded']} | {c['harmful']} | {c['unknown']} |")

    out.append("")
    out.extend(render_stats_table("ALL", rows))
    out.extend(render_stats_table("AUTO", [r for r in rows if r.get("trigger") == "auto"]))
    out.extend(render_stats_table("MANUAL", [r for r in rows if r.get("trigger") == "manual"]))

    high_commit_reb = [r for r in rows if r.get("commit_pct", 0) >= 70]
    high_commit_ge20 = sum(r.get("rebound_pct", 0) >= 20 for r in high_commit_reb)
    out.extend([
        "### commit_pct 与回弹对照",
        "",
        f"- `commit_pct >= 70%`：{len(high_commit_reb)} 次，其中 `rebound_pct >= 20%`：{high_commit_ge20} 次",
        "",
    ])

    auto_entries = [(i, t, r) for i, (t, r) in enumerate(entries, 1) if r.get("trigger") == "auto"]
    early_triggers = [
        (i, t, r)
        for i, t, r in auto_entries
        if r.get("before_load", 0) < cfg["light_load_pct"] or mb(r.get("before_avail", 0)) >= light_avail_th
    ]
    out.append(f"### 低于瞬时 light 阈值的 auto 记录（趋势预测抢跑候选：{len(early_triggers)} / {len(auto_entries)}）")
    out.append("")
    if early_triggers:
        out.append("| # | 时间 | tier | load | before_avail | freed | retained | rebound | extra_fault | verdict |")
        out.append("| ---: | --- | --- | --- | ---: | ---: | ---: | ---: | ---: | --- |")
        for i, t, r in early_triggers:
            ratio = (r.get("extra_fault_bytes", 0) / r["freed"] * 100) if r.get("freed", 0) > 0 else 0
            out.append(
                f"| #{i} | {t.strftime('%m-%d %H:%M:%S')} | {r.get('tier')} | {r.get('before_load')}→{r.get('after_load')}% | "
                f"{mb(r.get('before_avail', 0)):.0f} MB | {mb(r.get('freed', 0)):.0f} MB | {mb(r.get('retained', 0)):.0f} MB | "
                f"{r.get('rebound_pct', 0)}% | {mb(r.get('extra_fault_bytes', 0)):.0f} MB ({ratio:.0f}%) | {r.get('verdict')} |"
            )
    else:
        out.append("_无_")
    out.append("")

    short_gaps = []
    for k in range(1, len(auto_entries)):
        i0, t0, r0 = auto_entries[k - 1]
        i1, t1, r1 = auto_entries[k]
        dt = (t1 - t0).total_seconds()
        if dt < SHORT_GAP_SEC:
            short_gaps.append((i0, i1, t0, t1, dt, r0, r1))
    out.append(f"### 短间隔连续 auto（< 20 分钟：{len(short_gaps)} 对）")
    out.append("")
    if short_gaps:
        for i0, i1, t0, t1, dt, r0, r1 in short_gaps:
            out.append(
                f"- `#{i0} → #{i1}` 间隔 **{dt / 60:.1f} 分钟**："
                f"{t0.strftime('%m-%d %H:%M:%S')} ({r0.get('before_load')}→{r0.get('after_load')}%, {r0.get('verdict')}) → "
                f"{t1.strftime('%H:%M:%S')} ({r1.get('before_load')}→{r1.get('after_load')}%, avail={mb(r1.get('before_avail', 0)):.0f} MB, freed={mb(r1.get('freed', 0)):.0f} MB, {r1.get('verdict')})"
            )
    else:
        out.append("_无_")
    out.append("")

    anomalies = [(i, t, r) for i, (t, r) in enumerate(entries, 1) if r.get("verdict") != "useful"]
    out.append(f"### 非 useful 明细（harmful / rebounded / unknown：{len(anomalies)} 条）")
    out.append("")
    if anomalies:
        out.append("| # | 时间 | trigger | tier | verdict | load | avail | freed | retained | rebound | extra_fault | 归因提示 |")
        out.append("| ---: | --- | --- | --- | --- | --- | ---: | ---: | ---: | ---: | ---: | --- |")
        for i, t, r in anomalies:
            ratio = (r.get("extra_fault_bytes", 0) / r["freed"] * 100) if r.get("freed", 0) > 0 else 0
            reb = r.get("rebound_pct", 0)
            if r.get("verdict") == "harmful" and reb < HARMFUL_MIN_REBOUND_PCT:
                hint = "低回弹疑似并发 I/O"
            elif r.get("verdict") == "harmful":
                hint = "高回弹真实有害"
            elif r.get("verdict") == "rebounded":
                hint = "高回弹"
            else:
                hint = "窗口中断/缺失"
            out.append(
                f"| #{i} | {t.strftime('%m-%d %H:%M:%S')} | {r.get('trigger')} | {r.get('tier')} | {r.get('verdict')} | "
                f"{r.get('before_load')}→{r.get('after_load')}% | {mb(r.get('before_avail', 0)):.0f} MB | "
                f"{mb(r.get('freed', 0)):.0f} MB | {mb(r.get('retained', 0)):.0f} MB | {reb}% | "
                f"{mb(r.get('extra_fault_bytes', 0)):.0f} MB ({ratio:.0f}%) | {hint} |"
            )
    else:
        out.append("_无_")

    print("\n".join(out))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
