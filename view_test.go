package main

import "testing"

func TestFormatFreedClampsToZero(t *testing.T) {
	if got := formatFreed(-4096); got != "0 MB" {
		t.Fatalf("negative freed = %q, want %q", got, "0 MB")
	}
	if got := formatFreed(0); got != "0 MB" {
		t.Fatalf("zero freed = %q, want %q", got, "0 MB")
	}
	if got := formatFreed(1536 * 1024 * 1024); got != "1.50 GB" {
		t.Fatalf("1.5 GiB freed = %q, want %q", got, "1.50 GB")
	}
}

func TestComputeToastViewModeTierAndHeadline(t *testing.T) {
	deep := computeToastView(OptimizeResult{
		FreedBytes: 1536 * 1024 * 1024,
		Kernel:     KernelCleaned,
		Tier:       TierAggressive,
	})
	if !deep.ModeDeep || deep.ModeLabel != "深度模式" {
		t.Fatalf("deep mode = %q/%v, want 深度模式/true", deep.ModeLabel, deep.ModeDeep)
	}
	if deep.TierLabel != "强力档" {
		t.Fatalf("TierLabel = %q, want 强力档", deep.TierLabel)
	}
	if !deep.Released || deep.Headline != "已释放 1.50 GB" {
		t.Fatalf("headline = %q released=%v, want 已释放 1.50 GB/true", deep.Headline, deep.Released)
	}

	std := computeToastView(OptimizeResult{
		FreedBytes: 0,
		Kernel:     KernelFailed,
		Tier:       TierBalanced,
	})
	if std.ModeDeep || std.ModeLabel != "标准模式" {
		t.Fatalf("std mode = %q/%v, want 标准模式/false", std.ModeLabel, std.ModeDeep)
	}
	if std.TierLabel != "均衡档" {
		t.Fatalf("TierLabel = %q, want 均衡档", std.TierLabel)
	}
	if std.Released || std.Headline != "内存已处于较佳状态" {
		t.Fatalf("headline = %q released=%v, want 内存已处于较佳状态/false", std.Headline, std.Released)
	}
}

func TestComputeToastViewFractionsAndFooter(t *testing.T) {
	gb := uint64(1024 * 1024 * 1024)
	v := computeToastView(OptimizeResult{
		Before: MemorySnapshot{LoadPct: 48, AvailBytes: 8 * gb, TotalBytes: 16 * gb},
		After:  MemorySnapshot{LoadPct: 23, AvailBytes: 12 * gb, TotalBytes: 16 * gb},
	})
	if !approxFrac(v.BeforeFrac, 0.48) || !approxFrac(v.AfterFrac, 0.23) {
		t.Fatalf("fractions = %v/%v, want 0.48/0.23", v.BeforeFrac, v.AfterFrac)
	}
	wantFooter := "占用 48% → 23%   ·   可用 12.00 GB / 16.00 GB"
	if v.Footer != wantFooter {
		t.Fatalf("footer = %q, want %q", v.Footer, wantFooter)
	}

	c := computeToastView(OptimizeResult{
		Before: MemorySnapshot{LoadPct: 130},
		After:  MemorySnapshot{LoadPct: 0},
	})
	if c.BeforeFrac != 1.0 {
		t.Fatalf("clamped before = %v, want 1.0", c.BeforeFrac)
	}
}

func approxFrac(got, want float64) bool {
	d := got - want
	if d < 0 {
		d = -d
	}
	return d < 1e-9
}

func TestFormatHistorySummary(t *testing.T) {
	if got := formatHistorySummary(HistorySummary{}); got != "今日尚未优化" {
		t.Fatalf("empty summary = %q, want 今日尚未优化", got)
	}
	got := formatHistorySummary(HistorySummary{
		Runs:     3,
		Useful:   2,
		Retained: 1536 * 1024 * 1024,
	})
	want := "今日 3 次 · 净释放 1.50 GB · 有效 2/3"
	if got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
	neg := formatHistorySummary(HistorySummary{Runs: 1, Useful: 0, Retained: -4096})
	if neg != "今日 1 次 · 净释放 0 MB · 有效 0/1" {
		t.Fatalf("negative retained summary = %q", neg)
	}
}
