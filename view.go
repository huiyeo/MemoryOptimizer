package main

import "fmt"

func formatBytes(b uint64) string {
	const (
		mb = 1024 * 1024
		gb = 1024 * 1024 * 1024
	)
	if b >= gb {
		return fmt.Sprintf("%.2f GB", float64(b)/float64(gb))
	}
	return fmt.Sprintf("%.0f MB", float64(b)/float64(mb))
}

// formatFreed renders a freed-byte delta; negative deltas clamp to 0 MB for display.
func formatFreed(freed int64) string {
	if freed < 0 {
		return formatBytes(0)
	}
	return formatBytes(uint64(freed))
}

// toastView is the pure presentation model for the completed-state toast card.
type toastView struct {
	ModeDeep   bool
	ModeLabel  string
	TierLabel  string
	Headline   string
	Released   bool
	BeforeFrac float64
	AfterFrac  float64
	Footer     string
}

func computeToastView(res OptimizeResult) toastView {
	v := toastView{
		TierLabel: res.Tier.Label(),
	}
	if res.Kernel == KernelCleaned {
		v.ModeDeep = true
		v.ModeLabel = "深度模式"
	} else {
		v.ModeLabel = "标准模式"
	}
	if res.FreedBytes >= 1024*1024 {
		v.Released = true
		v.Headline = "已释放 " + formatBytes(uint64(res.FreedBytes))
	} else {
		v.Headline = "内存已处于较佳状态"
	}
	v.BeforeFrac = clampPercent(res.Before.LoadPct)
	v.AfterFrac = clampPercent(res.After.LoadPct)
	v.Footer = fmt.Sprintf("占用 %d%% → %d%%   ·   可用 %s / %s",
		res.Before.LoadPct, res.After.LoadPct,
		formatBytes(res.After.AvailBytes), formatBytes(res.After.TotalBytes))
	return v
}

// clampPercent turns a load percentage into a 0..1 fraction, capping at 100%.
func clampPercent(p uint32) float64 {
	if p > 100 {
		p = 100
	}
	return float64(p) / 100
}

func formatHistorySummary(s HistorySummary) string {
	if s.Runs <= 0 {
		return "今日尚未优化"
	}
	return fmt.Sprintf("今日 %d 次 · 净释放 %s · 有效 %d/%d", s.Runs, formatFreed(s.Retained), s.Useful, s.Runs)
}
