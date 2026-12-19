package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config holds SmartGuard, ThrashingGuard, and ProcessGuardList settings persisted as JSON.
type Config struct {
	SmartEnabled          bool     `json:"smart_enabled"`
	SampleIntervalSec     int      `json:"sample_interval_sec"`
	SustainSamples        int      `json:"sustain_samples"`
	LightLoadPct          uint32   `json:"light_load_pct"`
	LightMaxAvailMB       uint64   `json:"light_max_avail_mb"`
	BalancedLoadPct       uint32   `json:"balanced_load_pct"`
	BalancedMaxAvailMB    uint64   `json:"balanced_max_avail_mb"`
	BalancedFloorAvailMB  uint64   `json:"balanced_floor_avail_mb"`
	AggressiveLoadPct     uint32   `json:"aggressive_load_pct"`
	AggressiveMaxAvailMB  uint64   `json:"aggressive_max_avail_mb"`
	CommitBalancedPct     uint32   `json:"commit_balanced_pct"`
	CommitAggressivePct   uint32   `json:"commit_aggressive_pct"`
	MinDiskFreeMB         uint64   `json:"min_disk_free_mb"`
	MinDiskFreePct        uint32   `json:"min_disk_free_pct"`
	CooldownSec           int      `json:"cooldown_sec"`
	AggressiveCooldownSec int      `json:"aggressive_cooldown_sec"`
	MaxBackoffSec         int      `json:"max_backoff_sec"`
	LowYieldMinFreedMB    uint64   `json:"low_yield_min_freed_mb"`
	LowYieldMinDropPct    uint32   `json:"low_yield_min_drop_pct"`
	ResetLoadPct          uint32   `json:"reset_load_pct"`
	ReboundWindowSec      int      `json:"rebound_window_sec"`
	ReboundPct            uint32   `json:"rebound_pct"`
	HarmfulRefaultPct     uint32   `json:"harmful_refault_pct"`
	HistoryMaxEntries     int      `json:"history_max_entries"`
	IdleTrimMinSec        int      `json:"idle_trim_min_sec"`
	MinWorkingSetMB       uint64   `json:"min_working_set_mb"`
	TrimWorkers           int      `json:"trim_workers"`
	RespectFullscreen     bool     `json:"respect_fullscreen"`
	ProtectedProcesses    []string `json:"protected_processes"`
}

// DefaultConfig returns the recommended defaults for SmartGuard and safety limits.
func DefaultConfig() Config {
	return Config{
		SmartEnabled:          true,
		SampleIntervalSec:     5,
		SustainSamples:        3,
		LightLoadPct:          75,
		LightMaxAvailMB:       4096,
		BalancedLoadPct:       85,
		BalancedMaxAvailMB:    2048,
		BalancedFloorAvailMB:  1536,
		AggressiveLoadPct:     92,
		AggressiveMaxAvailMB:  1024,
		CommitBalancedPct:     82,
		CommitAggressivePct:   90,
		MinDiskFreeMB:         2048,
		MinDiskFreePct:        5,
		CooldownSec:           300,
		AggressiveCooldownSec: 600,
		MaxBackoffSec:         1800,
		LowYieldMinFreedMB:    64,
		LowYieldMinDropPct:    2,
		ResetLoadPct:          70,
		ReboundWindowSec:      60,
		ReboundPct:            80,
		HarmfulRefaultPct:     50,
		HistoryMaxEntries:     2000,
		IdleTrimMinSec:        600,
		MinWorkingSetMB:       16,
		TrimWorkers:           8,
		RespectFullscreen:     true,
		ProtectedProcesses:    []string{},
	}
}

// Normalize clamps invalid or out-of-range fields back to safe defaults.
func (c Config) Normalize() Config {
	def := DefaultConfig()
	if c.SampleIntervalSec < 1 {
		c.SampleIntervalSec = def.SampleIntervalSec
	}
	if c.SustainSamples < 1 {
		c.SustainSamples = def.SustainSamples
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
	if c.CommitBalancedPct == 0 || c.CommitBalancedPct > 100 {
		c.CommitBalancedPct = def.CommitBalancedPct
	}
	if c.CommitAggressivePct == 0 || c.CommitAggressivePct > 100 {
		c.CommitAggressivePct = def.CommitAggressivePct
	}
	if c.CommitAggressivePct < c.CommitBalancedPct {
		c.CommitAggressivePct = c.CommitBalancedPct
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
	return cfg.Normalize(), nil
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
