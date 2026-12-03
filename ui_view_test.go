package main

import "testing"

func TestComputeToastViewModeAndHeadline(t *testing.T) {
	deep := computeToastView(OptimizeResult{FreedBytes: 1536 * 1024 * 1024, Kernel: KernelCleaned})
	if !deep.ModeDeep || deep.ModeLabel != "深度模式" {
		t.Fatalf("deep mode = %q/%v, want 深度模式/true", deep.ModeLabel, deep.ModeDeep)
	}
	if !deep.Released || deep.Headline != "已释放 1.50 GB" {
		t.Fatalf("headline = %q released=%v, want 已释放 1.50 GB/true", deep.Headline, deep.Released)
	}

	std := computeToastView(OptimizeResult{FreedBytes: 0, Kernel: KernelFailed})
	if std.ModeDeep || std.ModeLabel != "标准模式" {
		t.Fatalf("std mode = %q/%v, want 标准模式/false", std.ModeLabel, std.ModeDeep)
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
