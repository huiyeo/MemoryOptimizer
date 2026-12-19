package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const (
	// Windows NOTIFYICONDATAW limits (excluding trailing NUL).
	balloonTitleMaxRunes = 63
	balloonBodyMaxRunes  = 255
	commitAlertTopProcs  = 3
)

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

func topCommitProcesses(procs []ProcessInfo, limit int) []ProcessInfo {
	if limit <= 0 {
		return nil
	}
	candidates := make([]ProcessInfo, 0, len(procs))
	for _, p := range procs {
		if p.PrivateBytes > 0 {
			candidates = append(candidates, p)
		}
	}
	slices.SortFunc(candidates, func(a, b ProcessInfo) int {
		return cmp.Compare(b.PrivateBytes, a.PrivateBytes)
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

func formatCommitAlert(level CommitLevel, snap MemorySnapshot, top []ProcessInfo) (title, body string) {
	prefix := "提交内存"
	if level == CommitCritical {
		prefix = "提交内存严重偏高"
	}
	title = truncateRunes(fmt.Sprintf("%s %d%%", prefix, snap.CommitPct), balloonTitleMaxRunes)

	parts := []string{fmt.Sprintf("%s / %s", formatBytes(snap.CommitTotalBytes), formatBytes(snap.CommitLimitBytes))}
	if len(top) > 0 {
		items := make([]string, 0, len(top))
		for _, p := range top {
			name := p.Name
			if name == "" {
				name = fmt.Sprintf("PID %d", p.PID)
			}
			items = append(items, fmt.Sprintf("%s %s", name, formatBytes(p.PrivateBytes)))
		}
		parts = append(parts, "占用最多："+strings.Join(items, "、"))
	}
	parts = append(parts, "建议关闭不用的程序")
	body = truncateRunes(strings.Join(parts, " · "), balloonBodyMaxRunes)
	return title, body
}

func formatLeakAlert(s LeakSuspect) (title, body string) {
	name := s.Name
	if name == "" {
		name = fmt.Sprintf("PID %d", s.PID)
	}
	title = truncateRunes("疑似内存泄漏："+name, balloonTitleMaxRunes)
	mins := int(s.Window.Minutes())
	if mins < 1 {
		mins = 1
	}
	body = truncateRunes(
		fmt.Sprintf("%d 分钟内私有内存增长 %s，当前 %s", mins, formatBytes(s.GrowthBytes), formatBytes(s.PrivateBytes)),
		balloonBodyMaxRunes,
	)
	return title, body
}
