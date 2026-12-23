package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const (
	thresholdModeAuto  = "auto"
	thresholdModeFixed = "fixed"
)

// Config holds SmartGuard, ThrashingGuard, and ProcessGuardList settings persisted as JSON.
type Config struct {
	SmartEnabled           bool     `json:"smart_enabled"`
	SampleIntervalSec      int      `json:"sample_interval_sec"`
	IdleSampleIntervalSec  int      `json:"idle_sample_interval_sec"`
	SustainSamples         int      `json:"sustain_samples"`
	TrendWindowSamples     int      `json:"trend_window_samples"`
	TrendHorizonSec        int      `json:"trend_horizon_sec"`
	ThresholdMode          string   `json:"threshold_mode"`
	LightLoadPct           uint32   `json:"light_load_pct"`
	LightMaxAvailMB        uint64   `json:"light_max_avail_mb"`
	BalancedLoadPct        uint32   `json:"balanced_load_pct"`
	BalancedMaxAvailMB     uint64   `json:"balanced_max_avail_mb"`
	BalancedFloorAvailMB   uint64   `json:"balanced_floor_avail_mb"`
	AggressiveLoadPct      uint32   `json:"aggressive_load_pct"`
	AggressiveMaxAvailMB   uint64   `json:"aggressive_max_avail_mb"`
	CommitWarnPct          uint32   `json:"commit_warn_pct"`
	CommitCriticalPct      uint32   `json:"commit_critical_pct"`
	CommitAlertCooldownSec int      `json:"commit_alert_cooldown_sec"`
	LeakWatchEnabled       bool     `json:"leak_watch_enabled"`
	LeakSampleIntervalSec  int      `json:"leak_sample_interval_sec"`
	LeakWindowMin          int      `json:"leak_window_min"`
	LeakMinGrowthMB        uint64   `json:"leak_min_growth_mb"`
	LeakMinPrivateMB       uint64   `json:"leak_min_private_mb"`
	LeakAlertCooldownSec   int      `json:"leak_alert_cooldown_sec"`
	MinDiskFreeMB          uint64   `json:"min_disk_free_mb"`
	MinDiskFreePct         uint32   `json:"min_disk_free_pct"`
	CooldownSec            int      `json:"cooldown_sec"`
	AggressiveCooldownSec  int      `json:"aggressive_cooldown_sec"`
	MaxBackoffSec          int      `json:"max_backoff_sec"`
	LowYieldMinFreedMB     uint64   `json:"low_yield_min_freed_mb"`
	LowYieldMinDropPct     uint32   `json:"low_yield_min_drop_pct"`
	ResetLoadPct           uint32   `json:"reset_load_pct"`
	ReboundWindowSec       int      `json:"rebound_window_sec"`
	ReboundPct             uint32   `json:"rebound_pct"`
	HarmfulRefaultPct      uint32   `json:"harmful_refault_pct"`
	HistoryMaxEntries      int      `json:"history_max_entries"`
	IdleTrimMinSec         int      `json:"idle_trim_min_sec"`
	MinWorkingSetMB        uint64   `json:"min_working_set_mb"`
	TrimWorkers            int      `json:"trim_workers"`
	RespectFullscreen      bool     `json:"respect_fullscreen"`
	RespectBattery         bool     `json:"respect_battery"`
	ProtectedProcesses     []string `json:"protected_processes"`
}

// DefaultConfig returns the recommended defaults for SmartGuard and safety limits.
func DefaultConfig() Config {
	return Config{
		SmartEnabled:           true,
		SampleIntervalSec:      5,
		IdleSampleIntervalSec:  30,
		SustainSamples:         3,
		TrendWindowSamples:     10,
		TrendHorizonSec:        15,
		ThresholdMode:          thresholdModeAuto,
		LightLoadPct:           75,
		LightMaxAvailMB:        4096,
		BalancedLoadPct:        85,
		BalancedMaxAvailMB:     2048,
		BalancedFloorAvailMB:   1536,
		AggressiveLoadPct:      92,
		AggressiveMaxAvailMB:   1024,
		CommitWarnPct:          82,
		CommitCriticalPct:      90,
		CommitAlertCooldownSec: 1800,
		LeakWatchEnabled:       true,
		LeakSampleIntervalSec:  60,
		LeakWindowMin:          30,
		LeakMinGrowthMB:        1024,
		LeakMinPrivateMB:       512,
		LeakAlertCooldownSec:   3600,
		MinDiskFreeMB:          2048,
		MinDiskFreePct:         5,
		CooldownSec:            300,
		AggressiveCooldownSec:  600,
		MaxBackoffSec:          1800,
		LowYieldMinFreedMB:     128,
		LowYieldMinDropPct:     2,
		ResetLoadPct:           70,
		ReboundWindowSec:       60,
		ReboundPct:             80,
		HarmfulRefaultPct:      50,
		HistoryMaxEntries:      2000,
		IdleTrimMinSec:         600,
		MinWorkingSetMB:        16,
		TrimWorkers:            8,
		RespectFullscreen:      true,
		RespectBattery:         true,
		ProtectedProcesses:     []string{},
	}
}

// Normalize clamps invalid or out-of-range fields back to safe defaults.
func (c Config) Normalize() Config {
	def := DefaultConfig()
	if c.SampleIntervalSec < 1 {
		c.SampleIntervalSec = def.SampleIntervalSec
	}
	if c.IdleSampleIntervalSec < c.SampleIntervalSec {
		if def.IdleSampleIntervalSec >= c.SampleIntervalSec {
			c.IdleSampleIntervalSec = def.IdleSampleIntervalSec
		} else {
			c.IdleSampleIntervalSec = c.SampleIntervalSec
		}
	} else if c.IdleSampleIntervalSec > 300 {
		c.IdleSampleIntervalSec = 300
	}
	if c.SustainSamples < 1 {
		c.SustainSamples = def.SustainSamples
	}
	if c.TrendWindowSamples < 3 {
		c.TrendWindowSamples = def.TrendWindowSamples
	} else if c.TrendWindowSamples > 30 {
		c.TrendWindowSamples = 30
	}
	if c.TrendHorizonSec < 5 {
		c.TrendHorizonSec = def.TrendHorizonSec
	} else if c.TrendHorizonSec > 300 {
		c.TrendHorizonSec = 300
	}
	if strings.ToLower(strings.TrimSpace(c.ThresholdMode)) == thresholdModeFixed {
		c.ThresholdMode = thresholdModeFixed
	} else {
		c.ThresholdMode = thresholdModeAuto
	}
	if c.LightLoadPct == 0 || c.LightLoadPct > 100 {
		c.LightLoadPct = def.LightLoadPct
	}
	if c.LightMaxAvailMB == 0 {
		c.LightMaxAvailMB = def.LightMaxAvailMB
	}
	if c.BalancedLoadPct == 0 || c.BalancedLoadPct > 100 {
		c.BalancedLoadPct = def.BalancedLoadPct
	}
	if c.BalancedMaxAvailMB == 0 {
		c.BalancedMaxAvailMB = def.BalancedMaxAvailMB
	}
	if c.BalancedFloorAvailMB == 0 {
		c.BalancedFloorAvailMB = def.BalancedFloorAvailMB
	}
	if c.AggressiveLoadPct == 0 || c.AggressiveLoadPct > 100 {
		c.AggressiveLoadPct = def.AggressiveLoadPct
	}
	if c.AggressiveMaxAvailMB == 0 {
		c.AggressiveMaxAvailMB = def.AggressiveMaxAvailMB
	}
	if c.CommitWarnPct == 0 || c.CommitWarnPct > 100 {
		c.CommitWarnPct = def.CommitWarnPct
	}
	if c.CommitCriticalPct == 0 || c.CommitCriticalPct > 100 {
		c.CommitCriticalPct = def.CommitCriticalPct
	}
	if c.CommitCriticalPct < c.CommitWarnPct {
		c.CommitCriticalPct = c.CommitWarnPct
	}
	if c.CommitAlertCooldownSec < 60 {
		c.CommitAlertCooldownSec = def.CommitAlertCooldownSec
	}
	if c.LeakSampleIntervalSec < 10 {
		c.LeakSampleIntervalSec = def.LeakSampleIntervalSec
	}
	if c.LeakWindowMin < 5 {
		c.LeakWindowMin = def.LeakWindowMin
	}
	if c.LeakMinGrowthMB == 0 {
		c.LeakMinGrowthMB = def.LeakMinGrowthMB
	}
	if c.LeakMinPrivateMB == 0 {
		c.LeakMinPrivateMB = def.LeakMinPrivateMB
	}
	if c.LeakAlertCooldownSec < 300 {
		c.LeakAlertCooldownSec = def.LeakAlertCooldownSec
	}
	if c.MinDiskFreePct > 50 {
		c.MinDiskFreePct = def.MinDiskFreePct
	}
	if c.CooldownSec < 30 {
		c.CooldownSec = def.CooldownSec
	}
	if c.AggressiveCooldownSec < c.CooldownSec {
		if def.AggressiveCooldownSec >= c.CooldownSec {
			c.AggressiveCooldownSec = def.AggressiveCooldownSec
		} else {
			c.AggressiveCooldownSec = c.CooldownSec
		}
	}
	if c.MaxBackoffSec < c.CooldownSec {
		if def.MaxBackoffSec >= c.CooldownSec {
			c.MaxBackoffSec = def.MaxBackoffSec
		} else {
			c.MaxBackoffSec = c.CooldownSec
		}
	}
	if c.LowYieldMinFreedMB == 0 {
		c.LowYieldMinFreedMB = def.LowYieldMinFreedMB
	}
	if c.LowYieldMinDropPct == 0 || c.LowYieldMinDropPct > 100 {
		c.LowYieldMinDropPct = def.LowYieldMinDropPct
	}
	if c.ResetLoadPct == 0 || c.ResetLoadPct > 100 {
		c.ResetLoadPct = def.ResetLoadPct
	}
	if c.ReboundWindowSec < 15 {
		c.ReboundWindowSec = def.ReboundWindowSec
	}
	if c.ReboundPct == 0 || c.ReboundPct > 100 {
		c.ReboundPct = def.ReboundPct
	}
	if c.HarmfulRefaultPct == 0 || c.HarmfulRefaultPct > 1000 {
		c.HarmfulRefaultPct = def.HarmfulRefaultPct
	}
	if c.HistoryMaxEntries < 100 {
		c.HistoryMaxEntries = def.HistoryMaxEntries
	} else if c.HistoryMaxEntries > 20000 {
		c.HistoryMaxEntries = 20000
	}
	if c.IdleTrimMinSec < 0 {
		c.IdleTrimMinSec = def.IdleTrimMinSec
	} else if c.IdleTrimMinSec > 86400 {
		c.IdleTrimMinSec = 86400
	}
	if c.MinWorkingSetMB == 0 {
		c.MinWorkingSetMB = def.MinWorkingSetMB
	}
	c.TrimWorkers = clampWorkers(c.TrimWorkers)
	if c.ProtectedProcesses == nil {
		c.ProtectedProcesses = []string{}
	}
	return c
}

// DefaultConfigPath returns %APPDATA%\MemoryOptimizer\config.json on Windows or the OS config dir.
func DefaultConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		exe, exeErr := os.Executable()
		if exeErr == nil {
			return filepath.Join(filepath.Dir(exe), "config.json")
		}
		return "config.json"
	}
	return filepath.Join(dir, "MemoryOptimizer", "config.json")
}

// LoadConfig reads JSON configuration from path, overlaying defaults and normalizing values.
// Missing files return DefaultConfig() with nil error.
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if len(data) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig(), err
	}
	migrateLegacyCommitKeys(data, &cfg)
	return cfg.Normalize(), nil
}

func migrateLegacyCommitKeys(data []byte, cfg *Config) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return
	}
	var legacy struct {
		CommitBalancedPct   *uint32 `json:"commit_balanced_pct"`
		CommitAggressivePct *uint32 `json:"commit_aggressive_pct"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return
	}
	if _, hasNew := raw["commit_warn_pct"]; !hasNew && legacy.CommitBalancedPct != nil {
		cfg.CommitWarnPct = *legacy.CommitBalancedPct
	}
	if _, hasNew := raw["commit_critical_pct"]; !hasNew && legacy.CommitAggressivePct != nil {
		cfg.CommitCriticalPct = *legacy.CommitAggressivePct
	}
}

// writeFileAtomic writes data via a temporary sibling file and renames it into place.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".write-*.tmp")
	if err != nil {
		return os.WriteFile(path, data, 0o644)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return os.WriteFile(path, data, 0o644)
	}
	return nil
}

// SaveConfig writes cfg atomically as formatted JSON to path.
func SaveConfig(path string, cfg Config) error {
	data, err := json.MarshalIndent(cfg.Normalize(), "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}
