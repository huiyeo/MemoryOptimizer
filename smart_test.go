package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const testMB = 1024 * 1024
const testGB = 1024 * testMB

func TestSmartGuardDesiredTierBoundaries(t *testing.T) {
	guard := NewSmartGuard(DefaultConfig())

	// 64 GB @ 76% -> ~15.3 GB avail -> must NOT trigger TierLight (< 4 GB required).
	if tier, ok := guard.DesiredTier(MemorySnapshot{
		TotalBytes: 64 * testGB,
		AvailBytes: 15 * testGB,
		LoadPct:    76,
	}, EvalContext{}); ok {
		t.Fatalf("64GB at 76%% unexpectedly triggered tier %s", tier)
	}

	// 16 GB @ 78% with 3.5 GB avail -> TierLight.
	if tier, ok := guard.DesiredTier(MemorySnapshot{
		TotalBytes: 16 * testGB,
		AvailBytes: 3584 * testMB,
		LoadPct:    78,
	}, EvalContext{}); !ok || tier != TierLight {
		t.Fatalf("got (%s, %v), want (light, true)", tier, ok)
	}

	// Floor rule on 16 GB reference RAM: avail < 1.5 GB triggers TierBalanced even when load < 85%.
	if tier, ok := guard.DesiredTier(MemorySnapshot{
		TotalBytes: 16 * testGB,
		AvailBytes: 1200 * testMB,
		LoadPct:    80,
	}, EvalContext{}); !ok || tier != TierBalanced {
		t.Fatalf("got (%s, %v), want (balanced, true)", tier, ok)
	}

	// Emergency: >= 92% && < 1 GB -> TierAggressive normally.
	if tier, ok := guard.DesiredTier(MemorySnapshot{
		TotalBytes: 16 * testGB,
		AvailBytes: 800 * testMB,
		LoadPct:    94,
	}, EvalContext{}); !ok || tier != TierAggressive {
		t.Fatalf("got (%s, %v), want (aggressive, true)", tier, ok)
	}

	// Fullscreen suppresses Light/Balanced, downgrades emergency to TierLight.
	if _, ok := guard.DesiredTier(MemorySnapshot{
		TotalBytes: 16 * testGB,
		AvailBytes: 1800 * testMB,
		LoadPct:    87,
	}, EvalContext{Fullscreen: true}); ok {
		t.Fatalf("fullscreen must suppress TierBalanced")
	}
	if tier, ok := guard.DesiredTier(MemorySnapshot{
		TotalBytes: 16 * testGB,
		AvailBytes: 800 * testMB,
		LoadPct:    94,
	}, EvalContext{Fullscreen: true}); !ok || tier != TierLight {
		t.Fatalf("fullscreen emergency got (%s, %v), want (light, true)", tier, ok)
	}

	// High Commit Charge must NOT trigger cleanup tiers (decoupled to EvaluateCommit alerts).
	if tier, ok := guard.DesiredTier(MemorySnapshot{
		TotalBytes:       16 * testGB,
		AvailBytes:       8 * testGB,
		LoadPct:          50,
		CommitTotalBytes: 19 * testGB,
		CommitLimitBytes: 20 * testGB,
		CommitPct:        95,
	}, EvalContext{}); ok {
		t.Fatalf("high commit pressure with healthy RAM must not trigger cleanup tier, got %s", tier)
	}
	// Moderate commit pressure must not escalate a physical TierLight snapshot to TierBalanced.
	if tier, ok := guard.DesiredTier(MemorySnapshot{
		TotalBytes:       16 * testGB,
		AvailBytes:       1900 * testMB,
		LoadPct:          80,
		CommitTotalBytes: 17 * testGB,
		CommitLimitBytes: 20 * testGB,
		CommitPct:        85,
	}, EvalContext{}); !ok || tier != TierLight {
		t.Fatalf("moderate commit pressure must not escalate TierLight, got (%s, %v)", tier, ok)
	}
}

func TestSmartGuardEvaluateCommitSustainCooldownAndEscalation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SustainSamples = 2
	cfg.CommitWarnPct = 82
	cfg.CommitCriticalPct = 90
	cfg.CommitAlertCooldownSec = 1800
	guard := NewSmartGuard(cfg)

	t0 := time.Date(2026, 12, 19, 14, 0, 0, 0, time.UTC)
	warnSnap := MemorySnapshot{CommitTotalBytes: 17 * testGB, CommitLimitBytes: 20 * testGB, CommitPct: 85}
	critSnap := MemorySnapshot{CommitTotalBytes: 19 * testGB, CommitLimitBytes: 20 * testGB, CommitPct: 95}
	okSnap := MemorySnapshot{CommitTotalBytes: 10 * testGB, CommitLimitBytes: 20 * testGB, CommitPct: 50}

	// Zero CommitLimitBytes never alerts.
	if lvl, ok := guard.EvaluateCommit(t0, MemorySnapshot{CommitPct: 99}); ok || lvl != CommitOK {
		t.Fatalf("zero commit limit got (%d, %v), want (OK, false)", lvl, ok)
	}

	// Sustain requirement: first warn sample does not fire, second fires.
	if lvl, ok := guard.EvaluateCommit(t0, warnSnap); ok || lvl != CommitWarn {
		t.Fatalf("warn sample 1 got (%d, %v), want (Warn, false)", lvl, ok)
	}
	if lvl, ok := guard.EvaluateCommit(t0.Add(5*time.Second), warnSnap); !ok || lvl != CommitWarn {
		t.Fatalf("warn sample 2 got (%d, %v), want (Warn, true)", lvl, ok)
	}

	// Repeated warn inside cooldown is suppressed.
	_, _ = guard.EvaluateCommit(t0.Add(10*time.Second), warnSnap)
	if _, ok := guard.EvaluateCommit(t0.Add(15*time.Second), warnSnap); ok {
		t.Fatalf("warn inside cooldown must be suppressed")
	}

	// Escalation from Warn to Critical bypasses cooldown.
	if _, ok := guard.EvaluateCommit(t0.Add(20*time.Second), critSnap); ok {
		t.Fatalf("critical sample 1 must wait for sustain")
	}
	if lvl, ok := guard.EvaluateCommit(t0.Add(25*time.Second), critSnap); !ok || lvl != CommitCritical {
		t.Fatalf("warn->critical escalation got (%d, %v), want (Critical, true)", lvl, ok)
	}

	// Critical inside cooldown is suppressed.
	_, _ = guard.EvaluateCommit(t0.Add(30*time.Second), critSnap)
	if _, ok := guard.EvaluateCommit(t0.Add(35*time.Second), critSnap); ok {
		t.Fatalf("repeated critical inside cooldown must be suppressed")
	}

	// After cooldown expires, critical alerts again.
	tLater := t0.Add(31 * time.Minute)
	_, _ = guard.EvaluateCommit(tLater, critSnap)
	if lvl, ok := guard.EvaluateCommit(tLater.Add(5*time.Second), critSnap); !ok || lvl != CommitCritical {
		t.Fatalf("post-cooldown critical got (%d, %v), want (Critical, true)", lvl, ok)
	}

	// Healthy sample resets sustain and last level.
	if lvl, ok := guard.EvaluateCommit(tLater.Add(10*time.Second), okSnap); ok || lvl != CommitOK {
		t.Fatalf("healthy commit got (%d, %v), want (OK, false)", lvl, ok)
	}
}

func TestSmartGuardSustainedSamplesAndSpikeRejection(t *testing.T) {
	guard := NewSmartGuard(DefaultConfig())
	t0 := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
	high := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 3 * testGB, LoadPct: 80}
	normal := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 8 * testGB, LoadPct: 50}

	// 2 spikes followed by normal must reset sustain counter.
	if _, ok := guard.Evaluate(t0, high, EvalContext{}); ok {
		t.Fatalf("sample 1 should not trigger")
	}
	if _, ok := guard.Evaluate(t0.Add(5*time.Second), high, EvalContext{}); ok {
		t.Fatalf("sample 2 should not trigger")
	}
	if _, ok := guard.Evaluate(t0.Add(10*time.Second), normal, EvalContext{}); ok {
		t.Fatalf("normal sample should not trigger")
	}
	if _, ok := guard.Evaluate(t0.Add(15*time.Second), high, EvalContext{}); ok {
		t.Fatalf("counter should have reset after normal sample")
	}
	if _, ok := guard.Evaluate(t0.Add(20*time.Second), high, EvalContext{}); ok {
		t.Fatalf("sample 2 after reset should not trigger")
	}
	tier, ok := guard.Evaluate(t0.Add(25*time.Second), high, EvalContext{})
	if !ok || tier != TierLight {
		t.Fatalf("sample 3 got (%s, %v), want (light, true)", tier, ok)
	}
}

func TestSmartGuardCooldownAndExponentialBackoff(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SustainSamples = 1
	guard := NewSmartGuard(cfg)

	now := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
	high := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 3 * testGB, LoadPct: 80}
	lowYieldRes := OptimizeResult{
		Tier:       TierLight,
		Trigger:    TriggerAuto,
		Before:     MemorySnapshot{LoadPct: 80},
		After:      MemorySnapshot{LoadPct: 79},
		FreedBytes: 20 * testMB,
	}

	// First low-yield auto run -> 5m * 3 = 15m cooldown.
	guard.RecordResult(now, lowYieldRes)
	if _, ok := guard.Evaluate(now.Add(14*time.Minute), high, EvalContext{}); ok {
		t.Fatalf("expected 15m backoff cooldown at +14m")
	}
	if tier, ok := guard.Evaluate(now.Add(15*time.Minute), high, EvalContext{}); !ok || tier != TierLight {
		t.Fatalf("expected trigger after 15m backoff, got (%s, %v)", tier, ok)
	}

	// Second consecutive low-yield auto run -> 5m * 6 = 30m (capped at MaxBackoffSec).
	t2 := now.Add(15 * time.Minute)
	guard.RecordResult(t2, lowYieldRes)
	if _, ok := guard.Evaluate(t2.Add(29*time.Minute), high, EvalContext{}); ok {
		t.Fatalf("expected 30m backoff cooldown at +29m")
	}
	if _, ok := guard.Evaluate(t2.Add(30*time.Minute), high, EvalContext{}); !ok {
		t.Fatalf("expected trigger after 30m backoff")
	}

	// Load dropping below ResetLoadPct (< 70%) resets backoffLevel:
	// verify via Evaluate that a subsequent low-yield auto run uses 15m (level 1), not 30m (level 2).
	t3 := t2.Add(30 * time.Minute)
	guard.Evaluate(t3, MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 10 * testGB, LoadPct: 60}, EvalContext{})
	guard.RecordResult(t3, lowYieldRes)
	if _, ok := guard.Evaluate(t3.Add(14*time.Minute), high, EvalContext{}); ok {
		t.Fatalf("expected 15m level-1 backoff after reset, not immediate")
	}
	if _, ok := guard.Evaluate(t3.Add(15*time.Minute), high, EvalContext{}); !ok {
		t.Fatalf("expected trigger at 15m (level-1 backoff), confirming backoff reset")
	}

	// Manual run also resets backoffLevel and applies standard CooldownSec (5m),
	// and a subsequent low-yield auto run restarts at 15m (level 1).
	tManual := t3.Add(15 * time.Minute)
	guard.RecordResult(tManual, lowYieldRes) // escalates level if not reset
	guard.RecordResult(tManual.Add(time.Minute), OptimizeResult{Tier: TierBalanced, Trigger: TriggerManual})
	if _, ok := guard.Evaluate(tManual.Add(5*time.Minute), high, EvalContext{}); ok {
		t.Fatalf("expected 5m manual cooldown")
	}
	if _, ok := guard.Evaluate(tManual.Add(6*time.Minute), high, EvalContext{}); !ok {
		t.Fatalf("expected trigger after 5m manual cooldown")
	}
	guard.RecordResult(tManual.Add(6*time.Minute), lowYieldRes)
	if _, ok := guard.Evaluate(tManual.Add(20*time.Minute), high, EvalContext{}); ok {
		t.Fatalf("expected 15m level-1 backoff after manual reset")
	}
	if _, ok := guard.Evaluate(tManual.Add(21*time.Minute), high, EvalContext{}); !ok {
		t.Fatalf("expected trigger at 15m after manual reset")
	}

	// Aggressive auto run has 10m base cooldown.
	t4 := tManual.Add(25 * time.Minute)
	guard.RecordResult(t4, OptimizeResult{
		Tier:       TierAggressive,
		Trigger:    TriggerAuto,
		Before:     MemorySnapshot{LoadPct: 93},
		After:      MemorySnapshot{LoadPct: 75},
		FreedBytes: 2 * testGB,
	})
	if _, ok := guard.Evaluate(t4.Add(9*time.Minute), high, EvalContext{}); ok {
		t.Fatalf("expected 10m aggressive cooldown")
	}
	if _, ok := guard.Evaluate(t4.Add(10*time.Minute), high, EvalContext{}); !ok {
		t.Fatalf("expected trigger after 10m aggressive cooldown")
	}
}

func TestSmartGuardTooltipLengthLimit(t *testing.T) {
	guard := NewSmartGuard(DefaultConfig())
	guard.RecordResult(time.Now(), OptimizeResult{
		Tier:       TierBalanced,
		Kernel:     KernelCleaned,
		FreedBytes: 512 * testMB,
	})
	tip := guard.FormatTooltip(MemorySnapshot{LoadPct: 68, AvailBytes: 5 * testGB})
	if !strings.Contains(tip, "深度模式") || !strings.Contains(tip, "智能:开启") {
		t.Fatalf("unexpected tooltip: %q", tip)
	}
	if utf8.RuneCountInString(tip) > 127 {
		t.Fatalf("tooltip rune length %d exceeds Windows 127-char limit", utf8.RuneCountInString(tip))
	}
}

func TestSmartGuardTooltipModeFollowsKernelOutcome(t *testing.T) {
	snap := MemorySnapshot{LoadPct: 50, AvailBytes: 8 * testGB}
	guard := NewSmartGuard(DefaultConfig())

	// Before any optimization run, tooltip must not claim 深度模式.
	if tip := guard.FormatTooltip(snap); strings.Contains(tip, "深度模式") {
		t.Fatalf("initial tooltip %q must not display 深度模式", tip)
	}

	// Elevated=true but KernelFailed must display 标准模式, never 深度模式.
	guard.RecordResult(time.Now(), OptimizeResult{
		Tier:     TierBalanced,
		Elevated: true,
		Kernel:   KernelFailed,
	})
	tipFailed := guard.FormatTooltip(snap)
	if !strings.Contains(tipFailed, "标准模式") || strings.Contains(tipFailed, "深度模式") {
		t.Fatalf("KernelFailed tooltip = %q, want 标准模式 without 深度模式", tipFailed)
	}

	// KernelCleaned displays 深度模式.
	guard.RecordResult(time.Now(), OptimizeResult{
		Tier:     TierBalanced,
		Elevated: true,
		Kernel:   KernelCleaned,
	})
	if tipCleaned := guard.FormatTooltip(snap); !strings.Contains(tipCleaned, "深度模式") {
		t.Fatalf("KernelCleaned tooltip = %q, want 深度模式", tipCleaned)
	}
}

func TestSmartGuardRecordAssessmentFeedbackAndTierCap(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SustainSamples = 1
	guard := NewSmartGuard(cfg)
	t0 := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	emergency := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 800 * testMB, LoadPct: 94}
	normal := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 10 * testGB, LoadPct: 50}

	// Manual assessment is displayed in tooltip but must not alter backoff or tierCap.
	manualRes := OptimizeResult{Tier: TierAggressive, Trigger: TriggerManual, FreedBytes: 512 * testMB}
	guard.RecordResult(t0, manualRes)
	guard.RecordAssessment(t0.Add(time.Minute), manualRes, EffectAssessment{Verdict: EffectHarmful})
	if tip := guard.FormatTooltip(emergency); !strings.Contains(tip, "有害") {
		t.Fatalf("tooltip = %q, want verdict label 有害", tip)
	}
	if tier, ok := guard.Evaluate(t0.Add(6*time.Minute), emergency, EvalContext{}); !ok || tier != TierAggressive {
		t.Fatalf("manual harmful assessment must not cap tier or extend cooldown, got (%s, %v)", tier, ok)
	}

	// Auto harmful assessment on TierAggressive caps auto triggers at TierBalanced and backs off.
	autoAgg := OptimizeResult{Tier: TierAggressive, Trigger: TriggerAuto, Before: emergency, After: normal, FreedBytes: 1 * testGB}
	guard.RecordResult(t0.Add(6*time.Minute), autoAgg)
	guard.RecordAssessment(t0.Add(7*time.Minute), autoAgg, EffectAssessment{Verdict: EffectHarmful})
	if _, ok := guard.Evaluate(t0.Add(30*time.Minute), emergency, EvalContext{}); ok {
		t.Fatalf("expected extended backoff cooldown after harmful auto aggressive run")
	}
	tier, ok := guard.Evaluate(t0.Add(37*time.Minute), emergency, EvalContext{})
	if !ok || tier != TierBalanced {
		t.Fatalf("after harmful aggressive, got (%s, %v), want capped (balanced, true)", tier, ok)
	}

	// Useful auto run at the current cap steps tierCap back up to TierAggressive.
	autoBal := OptimizeResult{Tier: TierBalanced, Trigger: TriggerAuto, Before: emergency, After: normal, FreedBytes: 512 * testMB}
	guard.RecordResult(t0.Add(37*time.Minute), autoBal)
	guard.RecordAssessment(t0.Add(38*time.Minute), autoBal, EffectAssessment{Verdict: EffectUseful})
	if tier, ok := guard.Evaluate(t0.Add(43*time.Minute), emergency, EvalContext{}); !ok || tier != TierAggressive {
		t.Fatalf("after useful run at cap, got (%s, %v), want restored (aggressive, true)", tier, ok)
	}

	// Rebounded extends cooldown without lowering tierCap.
	guard.RecordResult(t0.Add(43*time.Minute), autoAgg)
	guard.RecordAssessment(t0.Add(44*time.Minute), autoAgg, EffectAssessment{Verdict: EffectRebounded})
	if _, ok := guard.Evaluate(t0.Add(70*time.Minute), emergency, EvalContext{}); ok {
		t.Fatalf("expected extended backoff cooldown after rebounded auto run")
	}
	if tier, ok := guard.Evaluate(t0.Add(74*time.Minute), emergency, EvalContext{}); !ok || tier != TierAggressive {
		t.Fatalf("rebounded must not cap tier, got (%s, %v)", tier, ok)
	}

	// Harmful again, then load drops below ResetLoadPct -> tierCap resets to TierAggressive.
	guard.RecordResult(t0.Add(74*time.Minute), autoAgg)
	guard.RecordAssessment(t0.Add(75*time.Minute), autoAgg, EffectAssessment{Verdict: EffectHarmful})
	guard.Evaluate(t0.Add(110*time.Minute), normal, EvalContext{})
	if tier, ok := guard.Evaluate(t0.Add(111*time.Minute), emergency, EvalContext{}); !ok || tier != TierAggressive {
		t.Fatalf("after load reset, got (%s, %v), want reset (aggressive, true)", tier, ok)
	}
}

func TestSmartGuardScaledThresholds(t *testing.T) {
	cfg := DefaultConfig()

	// 16 GB reference RAM -> scale 1.0 (unchanged).
	th16 := scaledThresholds(cfg, 16*testGB)
	if th16.lightMaxAvailMB != 4096 || th16.balancedMaxAvailMB != 2048 || th16.balancedFloorAvailMB != 1536 || th16.aggressiveMaxAvailMB != 1024 {
		t.Fatalf("16GB scaled thresholds = %+v, want reference defaults", th16)
	}

	// 64 GB -> scale 2.0.
	guard := NewSmartGuard(cfg)
	th64 := scaledThresholds(cfg, 64*testGB)
	if th64.lightMaxAvailMB != 8192 {
		t.Fatalf("64GB lightMaxAvailMB = %d, want 8192", th64.lightMaxAvailMB)
	}
	if _, ok := guard.DesiredTier(MemorySnapshot{TotalBytes: 64 * testGB, AvailBytes: 15 * testGB, LoadPct: 76}, EvalContext{}); ok {
		t.Fatalf("64GB @ 15GB avail must not trigger")
	}
	if tier, ok := guard.DesiredTier(MemorySnapshot{TotalBytes: 64 * testGB, AvailBytes: 7 * testGB, LoadPct: 76}, EvalContext{}); !ok || tier != TierLight {
		t.Fatalf("64GB @ 7GB avail got (%s, %v), want (light, true)", tier, ok)
	}

	// 8 GB -> scale ~0.707, BalancedFloorAvailMB ~1086.
	if tier, ok := guard.DesiredTier(MemorySnapshot{TotalBytes: 8 * testGB, AvailBytes: 1200 * testMB, LoadPct: 80}, EvalContext{}); !ok || tier != TierLight {
		t.Fatalf("8GB auto @ 1200MB got (%s, %v), want (light, true)", tier, ok)
	}
	if tier, ok := guard.DesiredTier(MemorySnapshot{TotalBytes: 8 * testGB, AvailBytes: 1000 * testMB, LoadPct: 80}, EvalContext{}); !ok || tier != TierBalanced {
		t.Fatalf("8GB auto @ 1000MB got (%s, %v), want (balanced, true)", tier, ok)
	}

	// Fixed mode preserves unscaled MB thresholds.
	fixedCfg := DefaultConfig()
	fixedCfg.ThresholdMode = thresholdModeFixed
	fixedGuard := NewSmartGuard(fixedCfg)
	if tier, ok := fixedGuard.DesiredTier(MemorySnapshot{TotalBytes: 8 * testGB, AvailBytes: 1200 * testMB, LoadPct: 80}, EvalContext{}); !ok || tier != TierBalanced {
		t.Fatalf("8GB fixed @ 1200MB got (%s, %v), want (balanced, true)", tier, ok)
	}

	// Extreme RAM sizes clamp to [0.5, 2.5].
	thSmall := scaledThresholds(cfg, 2*testGB)
	if thSmall.lightMaxAvailMB != 2048 {
		t.Fatalf("2GB clamped lightMaxAvailMB = %d, want 2048 (0.5x)", thSmall.lightMaxAvailMB)
	}
	thHuge := scaledThresholds(cfg, 256*testGB)
	if thHuge.lightMaxAvailMB != 10240 {
		t.Fatalf("256GB clamped lightMaxAvailMB = %d, want 10240 (2.5x)", thHuge.lightMaxAvailMB)
	}
}

func TestLinearSlope(t *testing.T) {
	t0 := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)

	if _, ok := linearSlope([]availSample{{at: t0, availBytes: 100}}); ok {
		t.Fatalf("single sample must return ok=false")
	}
	// Constant timestamp -> zero variance -> ok=false.
	if _, ok := linearSlope([]availSample{{at: t0, availBytes: 100}, {at: t0, availBytes: 50}}); ok {
		t.Fatalf("zero time span must return ok=false")
	}
	// Steady drop of 10 MB/s.
	drop := []availSample{
		{at: t0, availBytes: 5000 * testMB},
		{at: t0.Add(5 * time.Second), availBytes: 4950 * testMB},
		{at: t0.Add(10 * time.Second), availBytes: 4900 * testMB},
	}
	s, ok := linearSlope(drop)
	if !ok || s != float64(-10*testMB) {
		t.Fatalf("drop slope = (%v, %v), want (%v, true)", s, ok, float64(-10*testMB))
	}
	// Flat -> slope == 0.
	flat := []availSample{
		{at: t0, availBytes: 4000 * testMB},
		{at: t0.Add(5 * time.Second), availBytes: 4000 * testMB},
	}
	sFlat, ok := linearSlope(flat)
	if !ok || sFlat != 0 {
		t.Fatalf("flat slope = (%v, %v), want (0, true)", sFlat, ok)
	}
}

func TestSmartGuardTrendPredictionTriggersEarlier(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SustainSamples = 2
	cfg.TrendWindowSamples = 4
	cfg.TrendHorizonSec = 30
	guard := NewSmartGuard(cfg)

	t0 := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)
	// Avail drops 150 MB every 5s (30 MB/s). At 5000 -> 4850 -> 4700 -> 4550 MB,
	// physical load is still below 75% (< 4096 MB), yet +30s predicts 3650 MB (~77% load -> TierLight).
	avails := []uint64{5000, 4850, 4700, 4550, 4400}
	triggeredAt := -1
	for i, mb := range avails {
		avail := mb * testMB
		total := uint64(16 * testGB)
		snap := MemorySnapshot{
			TotalBytes: total,
			AvailBytes: avail,
			UsedBytes:  total - avail,
			LoadPct:    computePercent(total-avail, total),
		}
		tier, ok := guard.Evaluate(t0.Add(time.Duration(i*5)*time.Second), snap, EvalContext{})
		if ok {
			if tier != TierLight {
				t.Fatalf("trend trigger tier = %s, want light", tier)
			}
			triggeredAt = i
			break
		}
	}
	if triggeredAt != 4 {
		t.Fatalf("expected trend prediction to trigger at sample 4 (before raw threshold), got %d", triggeredAt)
	}

	// Steady healthy RAM never triggers via trend prediction.
	guardFlat := NewSmartGuard(cfg)
	flatSnap := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 4500 * testMB, UsedBytes: 16*testGB - 4500*testMB, LoadPct: 72}
	for i := 0; i < 8; i++ {
		if _, ok := guardFlat.Evaluate(t0.Add(time.Duration(i*5)*time.Second), flatSnap, EvalContext{}); ok {
			t.Fatalf("steady snapshot below threshold must not trigger at i=%d", i)
		}
	}
}

func TestSmartGuardNextSampleInterval(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SampleIntervalSec = 5
	cfg.IdleSampleIntervalSec = 30
	cfg.LightLoadPct = 75
	cfg.SustainSamples = 2
	guard := NewSmartGuard(cfg)

	fast := 5 * time.Second
	idle := 30 * time.Second

	// Low load -> idle interval.
	low := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 10 * testGB, LoadPct: 40}
	if got := guard.NextSampleInterval(low, PowerState{}); got != idle {
		t.Fatalf("low load interval = %v, want %v", got, idle)
	}

	// Within samplingMarginPct (75 - 5 = 70%) -> fast interval.
	near := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 5 * testGB, LoadPct: 70}
	if got := guard.NextSampleInterval(near, PowerState{}); got != fast {
		t.Fatalf("near-threshold interval = %v, want %v", got, fast)
	}

	// Active sustain counter -> fast interval even if snapshot drops briefly.
	guard.sustainCount = 1
	if got := guard.NextSampleInterval(low, PowerState{}); got != fast {
		t.Fatalf("sustain active interval = %v, want %v", got, fast)
	}
	guard.sustainCount = 0

	// Active commit alert level -> fast interval.
	guard.lastCommitLevel = CommitWarn
	if got := guard.NextSampleInterval(low, PowerState{}); got != fast {
		t.Fatalf("commit warn interval = %v, want %v", got, fast)
	}
}

func TestSmartGuardPowerAwareness(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SustainSamples = 1
	cfg.RespectBattery = true
	guard := NewSmartGuard(cfg)

	t0 := time.Date(2026, 12, 19, 16, 0, 0, 0, time.UTC)
	bal := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 1800 * testMB, LoadPct: 87}
	emg := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 800 * testMB, LoadPct: 94}

	// OnBattery forces idle polling interval even near threshold.
	if got := guard.NextSampleInterval(bal, PowerState{OnBattery: true}); got != 30*time.Second {
		t.Fatalf("on-battery sample interval = %v, want 30s", got)
	}

	// Battery Saver suppresses Balanced and downgrades emergency to TierLight.
	if _, ok := guard.DesiredTier(bal, EvalContext{Power: PowerState{Saver: true}}); ok {
		t.Fatalf("battery saver must suppress TierBalanced")
	}
	if tier, ok := guard.DesiredTier(emg, EvalContext{Power: PowerState{Saver: true}}); !ok || tier != TierLight {
		t.Fatalf("battery saver emergency got (%s, %v), want (light, true)", tier, ok)
	}

	// OnBattery doubles base cooldown (5m -> 10m; aggressive 10m -> 20m).
	guard.Evaluate(t0, bal, EvalContext{Power: PowerState{OnBattery: true}})
	guard.RecordResult(t0, OptimizeResult{Tier: TierLight, Trigger: TriggerAuto, Before: bal, After: bal, FreedBytes: 128 * testMB})
	if _, ok := guard.Evaluate(t0.Add(9*time.Minute), bal, EvalContext{Power: PowerState{OnBattery: true}}); ok {
		t.Fatalf("expected 10m doubled cooldown on battery")
	}
	if _, ok := guard.Evaluate(t0.Add(10*time.Minute), bal, EvalContext{Power: PowerState{OnBattery: true}}); !ok {
		t.Fatalf("expected trigger after 10m battery cooldown")
	}

	tAgg := t0.Add(15 * time.Minute)
	guard.RecordResult(tAgg, OptimizeResult{Tier: TierAggressive, Trigger: TriggerAuto, Before: emg, After: bal, FreedBytes: 1 * testGB})
	if _, ok := guard.Evaluate(tAgg.Add(19*time.Minute), bal, EvalContext{Power: PowerState{OnBattery: true}}); ok {
		t.Fatalf("expected 20m doubled aggressive cooldown on battery")
	}
	if _, ok := guard.Evaluate(tAgg.Add(20*time.Minute), bal, EvalContext{Power: PowerState{OnBattery: true}}); !ok {
		t.Fatalf("expected trigger after 20m battery aggressive cooldown")
	}

	// RespectBattery=false disables all battery/saver restrictions.
	noBatCfg := DefaultConfig()
	noBatCfg.RespectBattery = false
	noBatGuard := NewSmartGuard(noBatCfg)
	if got := noBatGuard.NextSampleInterval(bal, PowerState{OnBattery: true}); got != 5*time.Second {
		t.Fatalf("RespectBattery=false sample interval = %v, want 5s", got)
	}
	if tier, ok := noBatGuard.DesiredTier(emg, EvalContext{Power: PowerState{Saver: true}}); !ok || tier != TierAggressive {
		t.Fatalf("RespectBattery=false saver emergency got (%s, %v), want (aggressive, true)", tier, ok)
	}
}

func TestSmartGuardLowYieldDefaultBoundary(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SustainSamples = 1
	guard := NewSmartGuard(cfg)

	now := time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC)
	high := MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 3 * testGB, LoadPct: 80}

	// 100 MB freed with 1% drop is below LowYieldMinFreedMB (128) and LowYieldMinDropPct (2) -> 15m backoff.
	guard.RecordResult(now, OptimizeResult{
		Tier:       TierLight,
		Trigger:    TriggerAuto,
		Before:     MemorySnapshot{LoadPct: 80},
		After:      MemorySnapshot{LoadPct: 79},
		FreedBytes: 100 * testMB,
	})
	if _, ok := guard.Evaluate(now.Add(14*time.Minute), high, EvalContext{}); ok {
		t.Fatalf("expected 15m backoff for 100MB/1%% low-yield run under default config")
	}
	if _, ok := guard.Evaluate(now.Add(15*time.Minute), high, EvalContext{}); !ok {
		t.Fatalf("expected trigger after 15m backoff")
	}

	// 128 MB freed with 1% drop meets LowYieldMinFreedMB -> no backoff (5m base cooldown).
	t2 := now.Add(15 * time.Minute)
	guard.RecordResult(t2, OptimizeResult{
		Tier:       TierLight,
		Trigger:    TriggerAuto,
		Before:     MemorySnapshot{LoadPct: 80},
		After:      MemorySnapshot{LoadPct: 79},
		FreedBytes: 128 * testMB,
	})
	if _, ok := guard.Evaluate(t2.Add(4*time.Minute), high, EvalContext{}); ok {
		t.Fatalf("expected 5m base cooldown at +4m")
	}
	if _, ok := guard.Evaluate(t2.Add(5*time.Minute), high, EvalContext{}); !ok {
		t.Fatalf("expected no backoff (trigger at 5m) for 128MB freed under default config")
	}
}
