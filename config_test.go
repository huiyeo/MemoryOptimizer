package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigLoadMissingReturnsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig missing error = %v", err)
	}
	def := DefaultConfig()
	if def.TrimWorkers != 8 {
		t.Fatalf("DefaultConfig().TrimWorkers = %d, want 8", def.TrimWorkers)
	}
	if def.TrendWindowSamples != 10 || def.TrendHorizonSec != 15 || def.LowYieldMinFreedMB != 128 {
		t.Fatalf("DefaultConfig() calibrated fields = window:%d horizon:%d lowYield:%d, want 10/15/128",
			def.TrendWindowSamples, def.TrendHorizonSec, def.LowYieldMinFreedMB)
	}
	if !cfg.SmartEnabled || cfg.SampleIntervalSec != def.SampleIntervalSec || cfg.TrimWorkers != def.TrimWorkers {
		t.Fatalf("loaded = %+v, want %+v", cfg, def)
	}
}

func TestConfigPartialLoadAndNormalize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{
  "smart_enabled": false,
  "sample_interval_sec": 0,
  "trim_workers": 99,
  "cooldown_sec": 5,
  "protected_processes": ["obs64.exe", "code"]
}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	if cfg.SmartEnabled {
		t.Fatalf("SmartEnabled = true, want false from file")
	}
	if cfg.SampleIntervalSec != 5 || cfg.TrimWorkers != 16 || cfg.CooldownSec != 300 {
		t.Fatalf("invalid values were not normalized: %+v", cfg)
	}
	if cfg.LightLoadPct != 75 || cfg.RespectFullscreen != true {
		t.Fatalf("omitted defaults were lost: %+v", cfg)
	}
	if cfg.CommitWarnPct != 82 || cfg.CommitCriticalPct != 90 || cfg.MinDiskFreeMB != 2048 || cfg.MinDiskFreePct != 5 {
		t.Fatalf("omitted commit/disk defaults were lost: %+v", cfg)
	}
	if len(cfg.ProtectedProcesses) != 2 || cfg.ProtectedProcesses[0] != "obs64.exe" {
		t.Fatalf("ProtectedProcesses = %v", cfg.ProtectedProcesses)
	}
}

func TestConfigAllowsExplicitZeroDiskGuard(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{
  "min_disk_free_mb": 0,
  "min_disk_free_pct": 0,
  "commit_warn_pct": 88,
  "commit_critical_pct": 80
}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	if cfg.MinDiskFreeMB != 0 || cfg.MinDiskFreePct != 0 {
		t.Fatalf("explicit zero disk guard should be preserved, got MB=%d pct=%d", cfg.MinDiskFreeMB, cfg.MinDiskFreePct)
	}
	if cfg.CommitCriticalPct != cfg.CommitWarnPct {
		t.Fatalf("CommitCriticalPct (%d) must not be below CommitWarnPct (%d)", cfg.CommitCriticalPct, cfg.CommitWarnPct)
	}
}

func TestConfigMigratesLegacyCommitKeysWithoutSavingThem(t *testing.T) {
	dir := t.TempDir()

	// Legacy keys only -> migrate values.
	pLegacy := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(pLegacy, []byte(`{"commit_balanced_pct": 77, "commit_aggressive_pct": 89}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgLegacy, err := LoadConfig(pLegacy)
	if err != nil {
		t.Fatal(err)
	}
	if cfgLegacy.CommitWarnPct != 77 || cfgLegacy.CommitCriticalPct != 89 {
		t.Fatalf("legacy migration got warn=%d crit=%d, want 77/89", cfgLegacy.CommitWarnPct, cfgLegacy.CommitCriticalPct)
	}

	// Both legacy and new keys -> new keys win.
	pBoth := filepath.Join(dir, "both.json")
	if err := os.WriteFile(pBoth, []byte(`{"commit_balanced_pct": 70, "commit_warn_pct": 84, "commit_aggressive_pct": 85, "commit_critical_pct": 93}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgBoth, err := LoadConfig(pBoth)
	if err != nil {
		t.Fatal(err)
	}
	if cfgBoth.CommitWarnPct != 84 || cfgBoth.CommitCriticalPct != 93 {
		t.Fatalf("new keys must win, got warn=%d crit=%d", cfgBoth.CommitWarnPct, cfgBoth.CommitCriticalPct)
	}

	// SaveConfig writes only new keys.
	pOut := filepath.Join(dir, "out.json")
	if err := SaveConfig(pOut, cfgLegacy); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(pOut)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "commit_balanced_pct") || strings.Contains(text, "commit_aggressive_pct") {
		t.Fatalf("saved config must not emit legacy commit keys: %s", text)
	}
	if !strings.Contains(text, "commit_warn_pct") || !strings.Contains(text, "commit_critical_pct") {
		t.Fatalf("saved config missing new commit keys: %s", text)
	}
}

func TestConfigSaveAndReloadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	orig := DefaultConfig()
	orig.SmartEnabled = false
	orig.TrimWorkers = 6
	orig.ProtectedProcesses = []string{"blender.exe"}

	if err := SaveConfig(path, orig); err != nil {
		t.Fatalf("SaveConfig error = %v", err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	if got.SmartEnabled != orig.SmartEnabled || got.TrimWorkers != 6 || len(got.ProtectedProcesses) != 1 || got.ProtectedProcesses[0] != "blender.exe" {
		t.Fatalf("round-trip mismatch: got=%+v orig=%+v", got, orig)
	}
}

func TestConfigEffectAssessmentDefaultsAndNormalize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{
  "rebound_window_sec": 5,
  "rebound_pct": 150,
  "harmful_refault_pct": 0,
  "history_max_entries": 10
}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	if cfg.ReboundWindowSec != 60 || cfg.ReboundPct != 80 || cfg.HarmfulRefaultPct != 50 || cfg.HistoryMaxEntries != 2000 {
		t.Fatalf("invalid effect/history config not normalized: window=%d rebound=%d harmful=%d history=%d",
			cfg.ReboundWindowSec, cfg.ReboundPct, cfg.HarmfulRefaultPct, cfg.HistoryMaxEntries)
	}
}

func TestConfigIdleTrimMinSecNormalize(t *testing.T) {
	// Explicit 0 disables idle filtering and must be preserved.
	pZero := filepath.Join(t.TempDir(), "zero.json")
	if err := os.WriteFile(pZero, []byte(`{"idle_trim_min_sec": 0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgZero, err := LoadConfig(pZero)
	if err != nil || cfgZero.IdleTrimMinSec != 0 {
		t.Fatalf("explicit 0 idle_trim_min_sec = (%d, %v), want (0, nil)", cfgZero.IdleTrimMinSec, err)
	}

	// Negative resets to default 600; values > 86400 clamp to 86400.
	pNeg := filepath.Join(t.TempDir(), "neg.json")
	if err := os.WriteFile(pNeg, []byte(`{"idle_trim_min_sec": -10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfgNeg, err := LoadConfig(pNeg); err != nil || cfgNeg.IdleTrimMinSec != 600 {
		t.Fatalf("negative idle_trim_min_sec = (%d, %v), want (600, nil)", cfgNeg.IdleTrimMinSec, err)
	}

	pBig := filepath.Join(t.TempDir(), "big.json")
	if err := os.WriteFile(pBig, []byte(`{"idle_trim_min_sec": 999999}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfgBig, err := LoadConfig(pBig); err != nil || cfgBig.IdleTrimMinSec != 86400 {
		t.Fatalf("huge idle_trim_min_sec = (%d, %v), want (86400, nil)", cfgBig.IdleTrimMinSec, err)
	}
}

func TestConfigThresholdModeNormalize(t *testing.T) {
	if def := DefaultConfig(); def.ThresholdMode != thresholdModeAuto {
		t.Fatalf("default ThresholdMode = %q, want auto", def.ThresholdMode)
	}
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{`{"threshold_mode": "fixed"}`, thresholdModeFixed},
		{`{"threshold_mode": "FIXED"}`, thresholdModeFixed},
		{`{"threshold_mode": "bogus"}`, thresholdModeAuto},
		{`{}`, thresholdModeAuto},
	} {
		p := filepath.Join(t.TempDir(), "cfg.json")
		if err := os.WriteFile(p, []byte(tc.raw), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(p)
		if err != nil || cfg.ThresholdMode != tc.want {
			t.Fatalf("%s -> (%q, %v), want (%q, nil)", tc.raw, cfg.ThresholdMode, err, tc.want)
		}
	}
}

func TestConfigTrendNormalize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "trend.json")
	if err := os.WriteFile(p, []byte(`{"trend_window_samples": 1, "trend_horizon_sec": 999}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TrendWindowSamples != 10 || cfg.TrendHorizonSec != 300 {
		t.Fatalf("trend normalize got window=%d horizon=%d, want 10/300", cfg.TrendWindowSamples, cfg.TrendHorizonSec)
	}

	pLow := filepath.Join(t.TempDir(), "trend-low.json")
	if err := os.WriteFile(pLow, []byte(`{"trend_horizon_sec": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgLow, err := LoadConfig(pLow)
	if err != nil {
		t.Fatal(err)
	}
	if cfgLow.TrendHorizonSec != 15 {
		t.Fatalf("low trend_horizon_sec normalized to %d, want 15", cfgLow.TrendHorizonSec)
	}
}

func TestConfigIdleSampleIntervalNormalize(t *testing.T) {
	pLow := filepath.Join(t.TempDir(), "low.json")
	if err := os.WriteFile(pLow, []byte(`{"sample_interval_sec": 10, "idle_sample_interval_sec": 4}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgLow, err := LoadConfig(pLow)
	if err != nil || cfgLow.IdleSampleIntervalSec != 30 {
		t.Fatalf("low idle_sample_interval_sec = (%d, %v), want (30, nil)", cfgLow.IdleSampleIntervalSec, err)
	}

	pHigh := filepath.Join(t.TempDir(), "high.json")
	if err := os.WriteFile(pHigh, []byte(`{"idle_sample_interval_sec": 999}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgHigh, err := LoadConfig(pHigh)
	if err != nil || cfgHigh.IdleSampleIntervalSec != 300 {
		t.Fatalf("high idle_sample_interval_sec = (%d, %v), want (300, nil)", cfgHigh.IdleSampleIntervalSec, err)
	}
}
