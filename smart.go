package main

import (
	"fmt"
	"math"
	"time"
	"unicode/utf8"
)

const (
	referenceRAMBytes         uint64 = 16 * 1024 * 1024 * 1024
	thresholdScaleMin                = 0.5
	thresholdScaleMax                = 2.5
	samplingMarginPct         uint32 = 5
	batteryCooldownMultiplier        = 2
)

// PowerState reflects host AC/battery and Windows Battery Saver state.
type PowerState struct {
	OnBattery bool
	Saver     bool
}

// EvalContext bundles environmental signals used when evaluating SmartGuard pressure.
type EvalContext struct {
	Fullscreen bool
	Power      PowerState
}

type thresholdSet struct {
	lightMaxAvailMB      uint64
	balancedMaxAvailMB   uint64
	balancedFloorAvailMB uint64
	aggressiveMaxAvailMB uint64
}

func scaleMB(base uint64, factor float64) uint64 {
	v := math.Round(float64(base) * factor)
	if v < 1 {
		return 1
	}
	return uint64(v)
}

func scaledThresholds(cfg Config, totalBytes uint64) thresholdSet {
	if cfg.ThresholdMode == thresholdModeFixed || totalBytes == 0 {
		return thresholdSet{
			lightMaxAvailMB:      cfg.LightMaxAvailMB,
			balancedMaxAvailMB:   cfg.BalancedMaxAvailMB,
			balancedFloorAvailMB: cfg.BalancedFloorAvailMB,
			aggressiveMaxAvailMB: cfg.AggressiveMaxAvailMB,
		}
	}
	scale := math.Sqrt(float64(totalBytes) / float64(referenceRAMBytes))
	if scale < thresholdScaleMin {
		scale = thresholdScaleMin
	} else if scale > thresholdScaleMax {
		scale = thresholdScaleMax
	}
	return thresholdSet{
		lightMaxAvailMB:      scaleMB(cfg.LightMaxAvailMB, scale),
		balancedMaxAvailMB:   scaleMB(cfg.BalancedMaxAvailMB, scale),
		balancedFloorAvailMB: scaleMB(cfg.BalancedFloorAvailMB, scale),
		aggressiveMaxAvailMB: scaleMB(cfg.AggressiveMaxAvailMB, scale),
	}
}

// CommitLevel classifies instantaneous commit-charge alert severity.
type CommitLevel uint8

const (
	CommitOK CommitLevel = iota
	CommitWarn
	CommitCritical
)

type availSample struct {
	at         time.Time
	availBytes uint64
}

// linearSlope returns the least-squares slope in bytes/sec across samples.
func linearSlope(samples []availSample) (float64, bool) {
	if len(samples) < 2 {
		return 0, false
	}
	t0 := samples[0].at
	n := float64(len(samples))
	var sumX, sumY float64
	for _, s := range samples {
		x := s.at.Sub(t0).Seconds()
		y := float64(s.availBytes)
		sumX += x
		sumY += y
	}
	meanX := sumX / n
	meanY := sumY / n
	var num, den float64
	for _, s := range samples {
		dx := s.at.Sub(t0).Seconds() - meanX
		dy := float64(s.availBytes) - meanY
		num += dx * dy
		den += dx * dx
	}
	if den <= 0 {
		return 0, false
	}
	return num / den, true
}

func predictSnapshot(snap MemorySnapshot, samples []availSample, windowSamples, horizonSec int) (MemorySnapshot, bool) {
	if snap.TotalBytes == 0 || windowSamples < 2 || len(samples) < windowSamples || horizonSec <= 0 {
		return MemorySnapshot{}, false
	}
	slope, ok := linearSlope(samples)
	if !ok || slope >= 0 {
		return MemorySnapshot{}, false
	}
	predAvailF := float64(snap.AvailBytes) + slope*float64(horizonSec)
	if predAvailF < 0 {
		predAvailF = 0
	}
	pred := snap
	pred.AvailBytes = uint64(predAvailF)
	if pred.AvailBytes > pred.TotalBytes {
		pred.AvailBytes = pred.TotalBytes
	}
	pred.UsedBytes = pred.TotalBytes - pred.AvailBytes
	pred.LoadPct = computePercent(pred.UsedBytes, pred.TotalBytes)
	return pred, true
}

// SmartGuard implements sustained pressure evaluation, commit alerting, and ThrashingGuard backoff.
type SmartGuard struct {
	cfg              Config
	sustainCount     int
	cooldownUntil    time.Time
	backoffLevel     int
	tierCap          CleanupTier
	lastResult       *OptimizeResult
	lastAssessment   *EffectAssessment
	lastRunAt        time.Time
	commitSustain    int
	commitAlertUntil time.Time
	lastCommitLevel  CommitLevel
	availHistory     []availSample
	lastPower        PowerState
}

// NewSmartGuard constructs a SmartGuard using normalized configuration.
func NewSmartGuard(cfg Config) *SmartGuard {
	return &SmartGuard{
		cfg:     cfg.Normalize(),
		tierCap: TierAggressive,
	}
}

// UpdateConfig replaces the active configuration.
func (g *SmartGuard) UpdateConfig(cfg Config) {
	g.cfg = cfg.Normalize()
	if !g.cfg.SmartEnabled {
		g.sustainCount = 0
		g.availHistory = nil
		return
	}
	if len(g.availHistory) > g.cfg.TrendWindowSamples {
		g.availHistory = append([]availSample(nil), g.availHistory[len(g.availHistory)-g.cfg.TrendWindowSamples:]...)
	}
}

// DesiredTier evaluates an instantaneous memory snapshot and evaluation context into a CleanupTier.
func (g *SmartGuard) DesiredTier(snap MemorySnapshot, ctx EvalContext) (CleanupTier, bool) {
	if snap.TotalBytes == 0 {
		return TierLight, false
	}
	availMB := snap.AvailBytes / (1024 * 1024)
	th := scaledThresholds(g.cfg, snap.TotalBytes)
	suppress := (ctx.Fullscreen && g.cfg.RespectFullscreen) || (ctx.Power.Saver && g.cfg.RespectBattery)

	if snap.LoadPct >= g.cfg.AggressiveLoadPct && availMB < th.aggressiveMaxAvailMB {
		if suppress {
			// Emergency gentle fallback while keeping fullscreen/battery-saver experiences smooth.
			return TierLight, true
		}
		return TierAggressive, true
	}

	if suppress {
		return TierLight, false
	}

	if (snap.LoadPct >= g.cfg.BalancedLoadPct && availMB < th.balancedMaxAvailMB) || availMB < th.balancedFloorAvailMB {
		return TierBalanced, true
	}

	if snap.LoadPct >= g.cfg.LightLoadPct && availMB < th.lightMaxAvailMB {
		return TierLight, true
	}

	return TierLight, false
}

// EvaluateCommit checks whether sustained commit-charge pressure should raise a balloon alert.
// Commit charge is not reduced by working-set trimming or list purges, so it is decoupled from cleanup tiers.
func (g *SmartGuard) EvaluateCommit(now time.Time, snap MemorySnapshot) (CommitLevel, bool) {
	if snap.CommitLimitBytes == 0 || snap.CommitPct < g.cfg.CommitWarnPct {
		g.commitSustain = 0
		g.lastCommitLevel = CommitOK
		return CommitOK, false
	}

	level := CommitWarn
	if snap.CommitPct >= g.cfg.CommitCriticalPct {
		level = CommitCritical
	}

	g.commitSustain++
	if g.commitSustain < g.cfg.SustainSamples {
		return level, false
	}

	g.commitSustain = 0
	inCooldown := !g.commitAlertUntil.IsZero() && now.Before(g.commitAlertUntil)
	escalated := level > g.lastCommitLevel && g.lastCommitLevel != CommitOK
	if inCooldown && !escalated {
		return level, false
	}

	g.lastCommitLevel = level
	g.commitAlertUntil = now.Add(time.Duration(g.cfg.CommitAlertCooldownSec) * time.Second)
	return level, true
}

func (g *SmartGuard) recordAvailSample(now time.Time, availBytes uint64) {
	if len(g.availHistory) > 0 && now.Before(g.availHistory[len(g.availHistory)-1].at) {
		g.availHistory = nil
	}
	g.availHistory = append(g.availHistory, availSample{at: now, availBytes: availBytes})
	if len(g.availHistory) > g.cfg.TrendWindowSamples {
		drop := len(g.availHistory) - g.cfg.TrendWindowSamples
		g.availHistory = append(g.availHistory[:0], g.availHistory[drop:]...)
	}
}

// Evaluate checks whether SmartGuard should trigger an automatic optimization at now.
func (g *SmartGuard) Evaluate(now time.Time, snap MemorySnapshot, ctx EvalContext) (CleanupTier, bool) {
	g.lastPower = ctx.Power
	if !g.cfg.SmartEnabled {
		g.sustainCount = 0
		g.availHistory = nil
		return TierLight, false
	}

	if snap.TotalBytes > 0 {
		g.recordAvailSample(now, snap.AvailBytes)
	}

	if snap.TotalBytes > 0 && snap.LoadPct < g.cfg.ResetLoadPct {
		g.backoffLevel = 0
		g.tierCap = TierAggressive
	}

	if !g.cooldownUntil.IsZero() && now.Before(g.cooldownUntil) {
		g.sustainCount = 0
		return TierLight, false
	}

	tier, needed := g.DesiredTier(snap, ctx)
	if pred, hasPred := predictSnapshot(snap, g.availHistory, g.cfg.TrendWindowSamples, g.cfg.TrendHorizonSec); hasPred {
		if predTier, predNeeded := g.DesiredTier(pred, ctx); predNeeded && (!needed || predTier > tier) {
			tier = predTier
			needed = true
		}
	}
	if !needed {
		g.sustainCount = 0
		return TierLight, false
	}

	g.sustainCount++
	if g.sustainCount < g.cfg.SustainSamples {
		return TierLight, false
	}

	g.sustainCount = 0
	if tier > g.tierCap {
		tier = g.tierCap
	}
	return tier, true
}

func nextSampleInterval(snap MemorySnapshot, sustainCount, commitSustain int, commitLevel CommitLevel, cfg Config) time.Duration {
	if sustainCount > 0 || commitSustain > 0 || commitLevel != CommitOK {
		return time.Duration(cfg.SampleIntervalSec) * time.Second
	}
	if snap.TotalBytes > 0 && snap.LoadPct+samplingMarginPct >= cfg.LightLoadPct {
		return time.Duration(cfg.SampleIntervalSec) * time.Second
	}
	return time.Duration(cfg.IdleSampleIntervalSec) * time.Second
}

// NextSampleInterval returns the adaptive fast/idle polling interval for the next tick.
func (g *SmartGuard) NextSampleInterval(snap MemorySnapshot, power PowerState) time.Duration {
	if g.cfg.RespectBattery && power.OnBattery {
		return time.Duration(g.cfg.IdleSampleIntervalSec) * time.Second
	}
	return nextSampleInterval(snap, g.sustainCount, g.commitSustain, g.lastCommitLevel, g.cfg)
}

func (g *SmartGuard) backoffCooldownSec(tier CleanupTier, level int) int {
	baseCooldown := g.cfg.CooldownSec
	if tier == TierAggressive {
		baseCooldown = g.cfg.AggressiveCooldownSec
	}
	mult := 1
	if level == 1 {
		mult = 3
	} else if level >= 2 {
		mult = 6
	}
	cooldownSec := baseCooldown * mult
	if g.cfg.RespectBattery && g.lastPower.OnBattery {
		cooldownSec *= batteryCooldownMultiplier
	}
	if cooldownSec > g.cfg.MaxBackoffSec {
		cooldownSec = g.cfg.MaxBackoffSec
	}
	return cooldownSec
}

func stepDownTier(tier CleanupTier) CleanupTier {
	if tier > TierLight {
		return tier - 1
	}
	return TierLight
}

func stepUpTier(tier CleanupTier) CleanupTier {
	if tier < TierAggressive {
		return tier + 1
	}
	return TierAggressive
}

// RecordResult updates cooldown and low-yield exponential backoff after an optimization run.
func (g *SmartGuard) RecordResult(now time.Time, res OptimizeResult) {
	copied := res
	g.lastResult = &copied
	g.lastAssessment = nil
	g.lastRunAt = now
	g.sustainCount = 0

	if res.Trigger == TriggerManual {
		g.backoffLevel = 0
		g.cooldownUntil = now.Add(time.Duration(g.cfg.CooldownSec) * time.Second)
		return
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
	if lowYield {
		g.backoffLevel++
	} else {
		g.backoffLevel = 0
	}

	cooldownSec := g.backoffCooldownSec(res.Tier, g.backoffLevel)
	g.cooldownUntil = now.Add(time.Duration(cooldownSec) * time.Second)
}

// RecordAssessment feeds the delayed EffectAssessment back into ThrashingGuard.
// Only TriggerAuto assessments adjust backoff and tierCap.
func (g *SmartGuard) RecordAssessment(now time.Time, res OptimizeResult, a EffectAssessment) {
	copied := a
	g.lastAssessment = &copied

	if res.Trigger != TriggerAuto {
		return
	}

	switch a.Verdict {
	case EffectRebounded:
		g.backoffLevel++
		until := now.Add(time.Duration(g.backoffCooldownSec(res.Tier, g.backoffLevel)) * time.Second)
		if until.After(g.cooldownUntil) {
			g.cooldownUntil = until
		}
	case EffectHarmful:
		g.backoffLevel++
		until := now.Add(time.Duration(g.backoffCooldownSec(res.Tier, g.backoffLevel)) * time.Second)
		if until.After(g.cooldownUntil) {
			g.cooldownUntil = until
		}
		if next := stepDownTier(res.Tier); next < g.tierCap {
			g.tierCap = next
		}
	case EffectUseful:
		g.backoffLevel = 0
		if res.Tier == g.tierCap && g.tierCap < TierAggressive {
			g.tierCap = stepUpTier(g.tierCap)
		}
	}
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
		if g.lastAssessment != nil {
			if label := g.lastAssessment.Verdict.Label(); label != "" {
				line3 += " · " + label
			}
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
