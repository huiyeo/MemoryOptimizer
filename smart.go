package main

import (
	"fmt"
	"time"
	"unicode/utf8"
)

// SmartGuard implements sustained pressure evaluation and ThrashingGuard backoff.
type SmartGuard struct {
	cfg           Config
	sustainCount  int
	cooldownUntil time.Time
	backoffLevel  int
	lastResult    *OptimizeResult
	lastRunAt     time.Time
}

// NewSmartGuard constructs a SmartGuard using normalized configuration.
func NewSmartGuard(cfg Config) *SmartGuard {
	return &SmartGuard{cfg: cfg.Normalize()}
}

// UpdateConfig replaces the active configuration.
func (g *SmartGuard) UpdateConfig(cfg Config) {
	g.cfg = cfg.Normalize()
	if !g.cfg.SmartEnabled {
		g.sustainCount = 0
	}
}

// DesiredTier evaluates an instantaneous memory snapshot and fullscreen state into a CleanupTier.
func (g *SmartGuard) DesiredTier(snap MemorySnapshot, fullscreen bool) (CleanupTier, bool) {
	if snap.TotalBytes == 0 {
		return TierLight, false
	}
	availMB := snap.AvailBytes / (1024 * 1024)

	commitEmergency := snap.CommitLimitBytes > 0 && snap.CommitPct >= g.cfg.CommitAggressivePct
	if (snap.LoadPct >= g.cfg.AggressiveLoadPct && availMB < g.cfg.AggressiveMaxAvailMB) || commitEmergency {
		if fullscreen && g.cfg.RespectFullscreen {
			// Emergency gentle fallback while keeping fullscreen experiences smooth.
			return TierLight, true
		}
		return TierAggressive, true
	}

	if fullscreen && g.cfg.RespectFullscreen {
		return TierLight, false
	}

	commitBalanced := snap.CommitLimitBytes > 0 && snap.CommitPct >= g.cfg.CommitBalancedPct && availMB < g.cfg.BalancedMaxAvailMB
	if (snap.LoadPct >= g.cfg.BalancedLoadPct && availMB < g.cfg.BalancedMaxAvailMB) || availMB < g.cfg.BalancedFloorAvailMB || commitBalanced {
		return TierBalanced, true
	}

	if snap.LoadPct >= g.cfg.LightLoadPct && availMB < g.cfg.LightMaxAvailMB {
		return TierLight, true
	}

	return TierLight, false
}

// Evaluate checks whether SmartGuard should trigger an automatic optimization at now.
func (g *SmartGuard) Evaluate(now time.Time, snap MemorySnapshot, fullscreen bool) (CleanupTier, bool) {
	if !g.cfg.SmartEnabled {
		g.sustainCount = 0
		return TierLight, false
	}

	commitHealthy := snap.CommitLimitBytes == 0 || snap.CommitPct < g.cfg.CommitBalancedPct
	if snap.TotalBytes > 0 && snap.LoadPct < g.cfg.ResetLoadPct && commitHealthy {
		g.backoffLevel = 0
	}

	if !g.cooldownUntil.IsZero() && now.Before(g.cooldownUntil) {
		g.sustainCount = 0
		return TierLight, false
	}

	tier, needed := g.DesiredTier(snap, fullscreen)
	if !needed {
		g.sustainCount = 0
		return TierLight, false
	}

	g.sustainCount++
	if g.sustainCount < g.cfg.SustainSamples {
		return TierLight, false
	}

	g.sustainCount = 0
	return tier, true
}

// RecordResult updates cooldown and low-yield exponential backoff after an optimization run.
func (g *SmartGuard) RecordResult(now time.Time, res OptimizeResult) {
	copied := res
	g.lastResult = &copied
	g.lastRunAt = now
	g.sustainCount = 0

	if res.Trigger == TriggerManual {
		g.backoffLevel = 0
		g.cooldownUntil = now.Add(time.Duration(g.cfg.CooldownSec) * time.Second)
		return
	}

	baseCooldown := g.cfg.CooldownSec
	if res.Tier == TierAggressive {
		baseCooldown = g.cfg.AggressiveCooldownSec
	}

	freedMB := uint64(0)
	if res.FreedBytes > 0 {
		freedMB = uint64(res.FreedBytes) / (1024 * 1024)
	}
	dropPct := uint32(0)
	if res.Before.LoadPct > res.After.LoadPct {
		dropPct = res.Before.LoadPct - res.After.LoadPct
	}

	lowYield := freedMB < g.cfg.LowYieldMinFreedMB && dropPct < g.cfg.LowYieldMinDropPct
	cooldownSec := baseCooldown
	if lowYield {
		g.backoffLevel++
		mult := 3
		if g.backoffLevel >= 2 {
			mult = 6
		}
		cooldownSec = baseCooldown * mult
		if cooldownSec > g.cfg.MaxBackoffSec {
			cooldownSec = g.cfg.MaxBackoffSec
		}
	} else {
		g.backoffLevel = 0
	}

	g.cooldownUntil = now.Add(time.Duration(cooldownSec) * time.Second)
}

// FormatTooltip builds a concise tray tooltip within Windows NOTIFYICONDATAW's 128-char limit.
// 深度模式 is reported strictly when the latest result achieved KernelCleaned (ADR-0001).
func (g *SmartGuard) FormatTooltip(snap MemorySnapshot) string {
	line1 := "MemoryOptimizer"
	if g.lastResult != nil {
		if g.lastResult.Kernel == KernelCleaned {
			line1 = "MemoryOptimizer · 深度模式"
		} else {
			line1 = "MemoryOptimizer · 标准模式"
		}
	}
	smart := "开启"
	if !g.cfg.SmartEnabled {
		smart = "暂停"
	}

	line2 := fmt.Sprintf("占用 %d%% · 可用 %s · 智能:%s", snap.LoadPct, formatBytes(snap.AvailBytes), smart)
	tip := line1 + "\n" + line2

	if g.lastResult != nil {
		var line3 string
		if g.lastResult.FreedBytes >= 1024*1024 {
			line3 = fmt.Sprintf("上次释放 %s (%s)", formatBytes(uint64(g.lastResult.FreedBytes)), g.lastResult.Tier.Label())
		} else {
			line3 = fmt.Sprintf("上次 %s: 较佳状态", g.lastResult.Tier.Label())
		}
		tip += "\n" + line3
	}

	return truncateRunes(tip, 127)
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i]
		}
		count++
	}
	return s
}
