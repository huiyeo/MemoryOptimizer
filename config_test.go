package main

import (
	"os"
	"path/filepath"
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
	if cfg.CommitBalancedPct != 82 || cfg.CommitAggressivePct != 90 || cfg.MinDiskFreeMB != 2048 || cfg.MinDiskFreePct != 5 {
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
  "commit_balanced_pct": 88,
  "commit_aggressive_pct": 80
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
	if cfg.CommitAggressivePct != cfg.CommitBalancedPct {
		t.Fatalf("CommitAggressivePct (%d) must not be below CommitBalancedPct (%d)", cfg.CommitAggressivePct, cfg.CommitBalancedPct)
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
