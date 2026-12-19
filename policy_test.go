package main

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestProcessGuardListProtectsCoreSelfAndUserEntries(t *testing.T) {
	guard := NewProcessGuardList([]string{"Spotify", "OBS64.exe", "  code  "})

	coreCases := []ProcessInfo{
		{PID: 0, Name: "System Idle Process"},
		{PID: 4, Name: "System"},
		{PID: 400, Name: "smss.exe"},
		{PID: 500, Name: "csrss.exe"},
		{PID: 600, Name: "lsass.exe"},
		{PID: 700, Name: "DWM.EXE"},
		{PID: 800, Name: "audiodg.exe"},
		{PID: 900, Name: "MemoryOptimizer.exe"}, // selfPID=900
		{PID: 1000, Name: "spotify.exe"},
		{PID: 1001, Name: "obs64.exe"},
		{PID: 1002, Name: "Code.exe"},
	}
	for _, p := range coreCases {
		if !guard.IsProtected(p, 900, 0, false) {
			t.Fatalf("expected process %+v to be protected", p)
		}
	}

	normal := ProcessInfo{PID: 2000, Name: "chrome.exe"}
	if guard.IsProtected(normal, 900, 0, false) {
		t.Fatalf("expected normal process %+v not to be protected", normal)
	}
	svchost := ProcessInfo{PID: 2001, Name: "svchost.exe"}
	if guard.IsProtected(svchost, 900, 0, false) {
		t.Fatalf("expected svchost.exe not to be in immutable core protected list (ADR-0006)")
	}
}

func TestForegroundProtectionByTierAndTrigger(t *testing.T) {
	guard := NewProcessGuardList(nil)
	fg := ProcessInfo{PID: 3000, Name: "game.exe", WorkingSetBytes: 512 * 1024 * 1024}
	bg := ProcessInfo{PID: 3001, Name: "chrome.exe", WorkingSetBytes: 512 * 1024 * 1024}
	procs := []ProcessInfo{fg, bg}

	cases := []struct {
		name         string
		tier         CleanupTier
		trigger      TriggerSource
		wantFgTrimed bool
	}{
		{"auto light protects fg", TierLight, TriggerAuto, false},
		{"auto balanced protects fg", TierBalanced, TriggerAuto, false},
		{"auto aggressive protects fg", TierAggressive, TriggerAuto, false},
		{"manual light trims fg", TierLight, TriggerManual, true},
		{"manual balanced trims fg", TierBalanced, TriggerManual, true},
		{"manual aggressive trims fg", TierAggressive, TriggerManual, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			trimmedPIDs := map[uint32]bool{}
			trimmed, skipped := TrimProcessesConcurrently(procs, TrimOptions{
				Tier:               tc.tier,
				Trigger:            tc.trigger,
				SelfPID:            9999,
				ForegroundPID:      fg.PID,
				MinWorkingSetBytes: 16 * 1024 * 1024,
				Workers:            2,
				Guard:              guard,
			}, func(pid uint32, minWS uint64) (bool, bool) {
				mu.Lock()
				trimmedPIDs[pid] = true
				mu.Unlock()
				return true, false
			})

			if trimmedPIDs[fg.PID] != tc.wantFgTrimed {
				t.Fatalf("fg trimmed=%v, want %v", trimmedPIDs[fg.PID], tc.wantFgTrimed)
			}
			if !trimmedPIDs[bg.PID] {
				t.Fatalf("background process should be trimmed")
			}
			if tc.wantFgTrimed && (trimmed != 2 || skipped != 0) {
				t.Fatalf("trimmed/skipped=%d/%d, want 2/0", trimmed, skipped)
			}
			if !tc.wantFgTrimed && (trimmed != 1 || skipped != 1) {
				t.Fatalf("trimmed/skipped=%d/%d, want 1/1", trimmed, skipped)
			}
		})
	}
}

func TestMinWorkingSetThresholdAndConcurrency(t *testing.T) {
	const mb = 1024 * 1024
	procs := []ProcessInfo{
		{PID: 10, Name: "dwm.exe", WorkingSetBytes: 200 * mb},
		{PID: 11, Name: "small.exe", WorkingSetBytes: 4 * mb},
		{PID: 12, Name: "unknownws.exe", WorkingSetBytes: 0},
	}
	for i := 0; i < 40; i++ {
		procs = append(procs, ProcessInfo{
			PID:             uint32(100 + i),
			Name:            fmt.Sprintf("worker-%d.exe", i),
			WorkingSetBytes: 64 * mb,
		})
	}

	var mu sync.Mutex
	seen := map[uint32]bool{}
	trimmed, skipped := TrimProcessesConcurrently(procs, TrimOptions{
		Tier:               TierBalanced,
		Trigger:            TriggerManual,
		SelfPID:            1,
		ForegroundPID:      2,
		MinWorkingSetBytes: 16 * mb,
		Workers:            4,
		Guard:              NewProcessGuardList(nil),
	}, func(pid uint32, minWS uint64) (bool, bool) {
		mu.Lock()
		seen[pid] = true
		mu.Unlock()
		return true, false
	})

	if seen[10] {
		t.Fatalf("dwm.exe must never be trimmed")
	}
	if seen[11] {
		t.Fatalf("small.exe (< 16 MB) must be skipped in Balanced tier")
	}
	if !seen[12] {
		t.Fatalf("unknown working-set process should be attempted by trimOne")
	}
	if trimmed != 41 || skipped != 2 {
		t.Fatalf("trimmed/skipped = %d/%d, want 41/2", trimmed, skipped)
	}

	// Aggressive tier does not enforce MinWorkingSetMB.
	seenAgg := map[uint32]bool{}
	trimmedAgg, skippedAgg := TrimProcessesConcurrently(procs, TrimOptions{
		Tier:               TierAggressive,
		Trigger:            TriggerManual,
		SelfPID:            1,
		ForegroundPID:      2,
		MinWorkingSetBytes: 16 * mb,
		Workers:            4,
		Guard:              NewProcessGuardList(nil),
	}, func(pid uint32, minWS uint64) (bool, bool) {
		mu.Lock()
		seenAgg[pid] = true
		mu.Unlock()
		return true, false
	})
	if !seenAgg[11] || trimmedAgg != 42 || skippedAgg != 1 {
		t.Fatalf("aggressive trimmed/skipped = %d/%d (small=%v), want 42/1/true", trimmedAgg, skippedAgg, seenAgg[11])
	}
}

func TestSingleCallbackPassesThresholdOnlyForNonAggressive(t *testing.T) {
	const mb = 1024 * 1024
	procs := []ProcessInfo{
		{PID: 10, Name: "dwm.exe"},
		{PID: 20, Name: "small.exe"},
		{PID: 30, Name: "large.exe"},
	}

	var mu sync.Mutex
	seenMinWS := map[uint32]uint64{}
	trimCount, skipCount := TrimProcessesConcurrently(procs, TrimOptions{
		Tier:               TierBalanced,
		Trigger:            TriggerManual,
		SelfPID:            1,
		ForegroundPID:      2,
		MinWorkingSetBytes: 16 * mb,
		Workers:            0, // default 8
		Guard:              NewProcessGuardList(nil),
	}, func(pid uint32, minWS uint64) (bool, bool) {
		mu.Lock()
		seenMinWS[pid] = minWS
		mu.Unlock()
		if pid == 20 && minWS > 0 {
			return false, true
		}
		return true, false
	})

	if _, called := seenMinWS[10]; called {
		t.Fatalf("protected dwm.exe must never be passed to trim callback")
	}
	if seenMinWS[20] != 16*mb || seenMinWS[30] != 16*mb {
		t.Fatalf("expected Balanced to pass 16MB threshold, got %v", seenMinWS)
	}
	if trimCount != 1 || skipCount != 2 {
		t.Fatalf("trimCount/skipCount = %d/%d, want 1/2", trimCount, skipCount)
	}

	// TierAggressive must pass minWS == 0.
	seenAgg := map[uint32]uint64{}
	trimAgg, skipAgg := TrimProcessesConcurrently(procs, TrimOptions{
		Tier:               TierAggressive,
		Trigger:            TriggerManual,
		SelfPID:            1,
		ForegroundPID:      2,
		MinWorkingSetBytes: 16 * mb,
		Workers:            2,
		Guard:              NewProcessGuardList(nil),
	}, func(pid uint32, minWS uint64) (bool, bool) {
		mu.Lock()
		seenAgg[pid] = minWS
		mu.Unlock()
		return true, false
	})
	if seenAgg[20] != 0 || seenAgg[30] != 0 || trimAgg != 2 || skipAgg != 1 {
		t.Fatalf("aggressive seen=%v trim/skip=%d/%d, want minWS=0 and 2/1", seenAgg, trimAgg, skipAgg)
	}
}

func TestTrimProcessesConcurrentlyOrdersByWorkingSetDesc(t *testing.T) {
	procs := []ProcessInfo{
		{PID: 10, Name: "small.exe", WorkingSetBytes: 20 * 1024 * 1024},
		{PID: 20, Name: "huge.exe", WorkingSetBytes: 500 * 1024 * 1024},
		{PID: 30, Name: "mid.exe", WorkingSetBytes: 120 * 1024 * 1024},
	}
	var order []uint32
	TrimProcessesConcurrently(procs, TrimOptions{
		Tier:    TierBalanced,
		Trigger: TriggerManual,
		Workers: 1,
		Guard:   NewProcessGuardList(nil),
	}, func(pid uint32, minWS uint64) (bool, bool) {
		order = append(order, pid)
		return true, false
	})
	if len(order) != 3 || order[0] != 20 || order[1] != 30 || order[2] != 10 {
		t.Fatalf("trim order = %v, want [20 30 10]", order)
	}
}

func TestTrimProcessesConcurrentlyIdleFilter(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	tracker := NewActivityTracker()
	tracker.MarkForeground(10, now.Add(-2*time.Minute))  // recent
	tracker.MarkForeground(20, now.Add(-20*time.Minute)) // idle long enough
	// PID 30 never seen in foreground -> treated as idle.

	procs := []ProcessInfo{
		{PID: 10, Name: "recent.exe", WorkingSetBytes: 100 * 1024 * 1024},
		{PID: 20, Name: "idle.exe", WorkingSetBytes: 100 * 1024 * 1024},
		{PID: 30, Name: "bg.exe", WorkingSetBytes: 100 * 1024 * 1024},
	}

	// Auto mode skips PID 10 only.
	seenAuto := map[uint32]bool{}
	trimmed, skipped := TrimProcessesConcurrently(procs, TrimOptions{
		Tier:     TierBalanced,
		Trigger:  TriggerAuto,
		Workers:  1,
		Guard:    NewProcessGuardList(nil),
		Activity: tracker,
		MinIdle:  10 * time.Minute,
		Now:      now,
	}, func(pid uint32, minWS uint64) (bool, bool) {
		seenAuto[pid] = true
		return true, false
	})
	if seenAuto[10] || !seenAuto[20] || !seenAuto[30] || trimmed != 2 || skipped != 1 {
		t.Fatalf("auto idle filter seen=%v trimmed=%d skipped=%d, want 20/30 trimmed and 10 skipped", seenAuto, trimmed, skipped)
	}

	// Manual mode ignores idle filter.
	trimmedManual, skippedManual := TrimProcessesConcurrently(procs, TrimOptions{
		Tier:     TierBalanced,
		Trigger:  TriggerManual,
		Workers:  1,
		Guard:    NewProcessGuardList(nil),
		Activity: tracker,
		MinIdle:  10 * time.Minute,
		Now:      now,
	}, func(pid uint32, minWS uint64) (bool, bool) {
		return true, false
	})
	if trimmedManual != 3 || skippedManual != 0 {
		t.Fatalf("manual must ignore idle filter, got trimmed=%d skipped=%d", trimmedManual, skippedManual)
	}

	// MinIdle == 0 disables idle filter even on TriggerAuto.
	trimmedOff, skippedOff := TrimProcessesConcurrently(procs, TrimOptions{
		Tier:     TierBalanced,
		Trigger:  TriggerAuto,
		Workers:  1,
		Guard:    NewProcessGuardList(nil),
		Activity: tracker,
		MinIdle:  0,
		Now:      now,
	}, func(pid uint32, minWS uint64) (bool, bool) {
		return true, false
	})
	if trimmedOff != 3 || skippedOff != 0 {
		t.Fatalf("MinIdle=0 must disable filter, got trimmed=%d skipped=%d", trimmedOff, skippedOff)
	}
}
