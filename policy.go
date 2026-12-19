package main

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// CleanupTier is the closed set of memory optimization intensity levels.
// It is orthogonal to 深度模式 (which reflects KernelOutcome == KernelCleaned).
type CleanupTier uint8

const (
	TierLight CleanupTier = iota
	TierBalanced
	TierAggressive
)

// String returns the canonical CLI/config identifier for the tier.
func (t CleanupTier) String() string {
	switch t {
	case TierLight:
		return "light"
	case TierBalanced:
		return "balanced"
	case TierAggressive:
		return "aggressive"
	}
	return "unknown"
}

// Label returns the human-readable Chinese display label for the tier.
func (t CleanupTier) Label() string {
	switch t {
	case TierLight:
		return "轻度档"
	case TierBalanced:
		return "均衡档"
	case TierAggressive:
		return "强力档"
	}
	return "未知档"
}

// ParseCleanupTier parses a case-insensitive tier name.
func ParseCleanupTier(s string) (CleanupTier, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "light":
		return TierLight, true
	case "balanced":
		return TierBalanced, true
	case "aggressive":
		return TierAggressive, true
	default:
		return TierBalanced, false
	}
}

// TriggerSource distinguishes manual invocations from SmartGuard background runs.
type TriggerSource uint8

const (
	TriggerManual TriggerSource = iota
	TriggerAuto
)

// String returns the canonical identifier for the trigger source.
func (s TriggerSource) String() string {
	switch s {
	case TriggerManual:
		return "manual"
	case TriggerAuto:
		return "auto"
	}
	return "unknown"
}

// ProcessInfo describes a candidate process for working-set trimming.
type ProcessInfo struct {
	PID             uint32
	Name            string
	WorkingSetBytes uint64
	PrivateBytes    uint64 // PagefileUsage = private commit bytes
	HardFaults      uint32
	CreateTime      int64 // paired with PID to detect PID reuse
}

// coreProtectedProcesses cannot be overridden by user configuration.
var coreProtectedProcesses = map[string]struct{}{
	"system":                    {},
	"registry":                  {},
	"memory compression":        {},
	"smss.exe":                  {},
	"csrss.exe":                 {},
	"wininit.exe":               {},
	"services.exe":              {},
	"lsass.exe":                 {},
	"lsaiso.exe":                {},
	"winlogon.exe":              {},
	"dwm.exe":                   {},
	"fontdrvhost.exe":           {},
	"audiodg.exe":               {},
	"msmpeng.exe":               {},
	"nissrv.exe":                {},
	"securityhealthservice.exe": {},
	"sgrmbroker.exe":            {},
	"dashost.exe":               {},
	"sihost.exe":                {},
	"ctfmon.exe":                {},
	"taskhostw.exe":             {},
}

// ProcessGuardList decides which processes must never be trimmed.
type ProcessGuardList struct {
	user map[string]struct{}
}

// NewProcessGuardList builds a ProcessGuardList combining immutable OS protections and user entries.
func NewProcessGuardList(userWhitelist []string) *ProcessGuardList {
	user := make(map[string]struct{}, len(userWhitelist)*2)
	for _, raw := range userWhitelist {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" {
			continue
		}
		user[norm] = struct{}{}
		if strings.HasSuffix(norm, ".exe") {
			user[strings.TrimSuffix(norm, ".exe")] = struct{}{}
		} else {
			user[norm+".exe"] = struct{}{}
		}
	}
	return &ProcessGuardList{user: user}
}

// IsCoreProtected reports whether name is in the immutable Windows core protection list.
func (g *ProcessGuardList) IsCoreProtected(name string) bool {
	norm := strings.ToLower(strings.TrimSpace(name))
	_, ok := coreProtectedProcesses[norm]
	return ok
}

// IsProtected reports whether proc must be skipped during working-set trimming.
func (g *ProcessGuardList) IsProtected(proc ProcessInfo, selfPID uint32, foregroundPID uint32, skipForeground bool) bool {
	if proc.PID <= 4 {
		return true
	}
	if selfPID != 0 && proc.PID == selfPID {
		return true
	}
	if skipForeground && foregroundPID != 0 && proc.PID == foregroundPID {
		return true
	}
	name := strings.ToLower(strings.TrimSpace(proc.Name))
	if _, ok := coreProtectedProcesses[name]; ok {
		return true
	}
	if g != nil {
		if _, ok := g.user[name]; ok {
			return true
		}
	}
	return false
}

// ShouldSkipForeground protects the active foreground window during automatic background runs,
// while manual triggers include the foreground process for maximum reclamation (ADR-0006).
func ShouldSkipForeground(tier CleanupTier, trigger TriggerSource) bool {
	return trigger == TriggerAuto
}

// EnforceMinWorkingSet avoids trimming small background processes in Light and Balanced tiers.
func EnforceMinWorkingSet(tier CleanupTier) bool {
	return tier != TierAggressive
}

// clampWorkers bounds concurrent working-set trim workers to [1, 16], defaulting to 8.
func clampWorkers(n int) int {
	if n < 1 {
		return 8
	}
	if n > 16 {
		return 16
	}
	return n
}

// TrimOptions configures bounded concurrent process working-set trimming.
type TrimOptions struct {
	Tier               CleanupTier
	Trigger            TriggerSource
	SelfPID            uint32
	ForegroundPID      uint32
	MinWorkingSetBytes uint64
	Workers            int
	Guard              *ProcessGuardList
	Activity           *ActivityTracker
	MinIdle            time.Duration
	Now                time.Time
}

func isRecentlyActive(p ProcessInfo, opts TrimOptions) bool {
	if opts.Trigger != TriggerAuto || opts.Activity == nil || opts.MinIdle <= 0 {
		return false
	}
	idle, known := opts.Activity.IdleFor(p, opts.Now)
	return known && idle < opts.MinIdle
}

// TrimProcessesConcurrently filters processes against guard/threshold policies and trims eligible PIDs
// using a bounded worker pool. trimOne receives (pid, minWorkingSetBytes) where minWorkingSetBytes is 0
// when threshold filtering is disabled, and returns (trimmed, skippedSmall).
func TrimProcessesConcurrently(procs []ProcessInfo, opts TrimOptions, trimOne func(pid uint32, minWS uint64) (bool, bool)) (int, int) {
	guard := opts.Guard
	if guard == nil {
		guard = NewProcessGuardList(nil)
	}
	skipFg := ShouldSkipForeground(opts.Tier, opts.Trigger)
	enforceMinWS := EnforceMinWorkingSet(opts.Tier)
	minWS := uint64(0)
	if enforceMinWS {
		minWS = opts.MinWorkingSetBytes
	}

	eligible := make([]ProcessInfo, 0, len(procs))
	skipped := 0
	for _, p := range procs {
		if guard.IsProtected(p, opts.SelfPID, opts.ForegroundPID, skipFg) {
			skipped++
			continue
		}
		if isRecentlyActive(p, opts) {
			skipped++
			continue
		}
		if minWS > 0 && p.WorkingSetBytes > 0 && p.WorkingSetBytes < minWS {
			skipped++
			continue
		}
		eligible = append(eligible, p)
	}
	if len(eligible) == 0 || trimOne == nil {
		return 0, skipped
	}

	slices.SortFunc(eligible, func(a, b ProcessInfo) int {
		return cmp.Compare(b.WorkingSetBytes, a.WorkingSetBytes)
	})

	workers := clampWorkers(opts.Workers)
	if workers > len(eligible) {
		workers = len(eligible)
	}

	jobs := make(chan ProcessInfo, len(eligible))
	for _, p := range eligible {
		jobs <- p
	}
	close(jobs)

	var trimmed atomic.Int64
	var workerSkipped atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for p := range jobs {
				threshold := minWS
				if p.WorkingSetBytes > 0 {
					threshold = 0
				}
				didTrim, didSkip := trimOne(p.PID, threshold)
				if didSkip {
					workerSkipped.Add(1)
				} else if didTrim {
					trimmed.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	return int(trimmed.Load()), skipped + int(workerSkipped.Load())
}
