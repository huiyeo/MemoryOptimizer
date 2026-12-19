package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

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

func TestFormatCommitAndLeakAlerts(t *testing.T) {
	gb := uint64(1024 * 1024 * 1024)
	procs := []ProcessInfo{
		{PID: 1, Name: "small.exe", PrivateBytes: 200 * 1024 * 1024},
		{PID: 2, Name: "chrome.exe", PrivateBytes: 12 * gb},
		{PID: 3, Name: "code.exe", PrivateBytes: 4 * gb},
		{PID: 4, Name: "java.exe", PrivateBytes: 3 * gb},
		{PID: 5, Name: "zero.exe", PrivateBytes: 0},
	}
	top := topCommitProcesses(procs, commitAlertTopProcs)
	if len(top) != 3 || top[0].Name != "chrome.exe" || top[1].Name != "code.exe" || top[2].Name != "java.exe" {
		t.Fatalf("topCommitProcesses = %+v", top)
	}

	title, body := formatCommitAlert(CommitCritical, MemorySnapshot{
		CommitTotalBytes: 58 * gb,
		CommitLimitBytes: 64 * gb,
		CommitPct:        91,
	}, top)
	if !strings.Contains(title, "91%") || !strings.Contains(body, "chrome.exe 12.00 GB") || !strings.Contains(body, "建议关闭") {
		t.Fatalf("commit alert = (%q, %q)", title, body)
	}
	if utf8.RuneCountInString(title) > balloonTitleMaxRunes || utf8.RuneCountInString(body) > balloonBodyMaxRunes {
		t.Fatalf("commit alert exceeds balloon limits")
	}

	longName := strings.Repeat("a", 120) + ".exe"
	lt, lb := formatLeakAlert(LeakSuspect{
		Name:         longName,
		PID:          88,
		PrivateBytes: 5 * gb,
		GrowthBytes:  3 * gb,
		Window:       30 * time.Minute,
	})
	if utf8.RuneCountInString(lt) > balloonTitleMaxRunes || utf8.RuneCountInString(lb) > balloonBodyMaxRunes {
		t.Fatalf("leak alert exceeds balloon limits: title=%d body=%d", utf8.RuneCountInString(lt), utf8.RuneCountInString(lb))
	}
	if !strings.Contains(lb, "30 分钟") || !strings.Contains(lb, "3.00 GB") {
		t.Fatalf("leak alert body = %q", lb)
	}
}
