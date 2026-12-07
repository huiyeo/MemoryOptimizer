package main

import (
	"fmt"
	"sync"
	"testing"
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
		{"manual light protects fg", TierLight, TriggerManual, false},
		{"manual balanced protects fg", TierBalanced, TriggerManual, false},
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
			}, func(pid uint32) bool {
				mu.Lock()
				trimmedPIDs[pid] = true
				mu.Unlock()
				return true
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
	}, func(pid uint32) bool {
		mu.Lock()
		seen[pid] = true
		mu.Unlock()
		return true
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
	}, func(pid uint32) bool {
		mu.Lock()
		seenAgg[pid] = true
		mu.Unlock()
		return true
	})
	if !seenAgg[11] || trimmedAgg != 42 || skippedAgg != 1 {
		t.Fatalf("aggressive trimmed/skipped = %d/%d (small=%v), want 42/1/true", trimmedAgg, skippedAgg, seenAgg[11])
	}
}

func TestLazyQueryWorkingSetSkipsProtectedAndAggressive(t *testing.T) {
	const mb = 1024 * 1024
	procs := []ProcessInfo{
		{PID: 10, Name: "dwm.exe"},
		{PID: 20, Name: "small.exe"},
		{PID: 30, Name: "large.exe"},
	}

	var mu sync.Mutex
	queried := map[uint32]bool{}
	trimmed := map[uint32]bool{}
	trimCount, skipCount := TrimProcessesConcurrently(procs, TrimOptions{
		Tier:               TierBalanced,
		Trigger:            TriggerManual,
		SelfPID:            1,
		ForegroundPID:      2,
		MinWorkingSetBytes: 16 * mb,
		Workers:            2,
		Guard:              NewProcessGuardList(nil),
		QueryWorkingSet: func(pid uint32) uint64 {
			mu.Lock()
			queried[pid] = true
			mu.Unlock()
			if pid == 20 {
				return 4 * mb
			}
			return 64 * mb
		},
	}, func(pid uint32) bool {
		mu.Lock()
		trimmed[pid] = true
		mu.Unlock()
		return true
	})

	if queried[10] {
		t.Fatalf("protected dwm.exe must never trigger QueryWorkingSet")
	}
	if !queried[20] || !queried[30] {
		t.Fatalf("expected non-protected processes 20 and 30 to query working set, got %v", queried)
	}
	if trimmed[20] || !trimmed[30] || trimCount != 1 || skipCount != 2 {
		t.Fatalf("trimmed=%v trimCount=%d skipCount=%d, want only PID 30 trimmed (1/2)", trimmed, trimCount, skipCount)
	}

	// TierAggressive must never query working set.
	queriedAgg := map[uint32]bool{}
	trimAgg, skipAgg := TrimProcessesConcurrently(procs, TrimOptions{
		Tier:               TierAggressive,
		Trigger:            TriggerManual,
		SelfPID:            1,
		ForegroundPID:      2,
		MinWorkingSetBytes: 16 * mb,
		Workers:            2,
		Guard:              NewProcessGuardList(nil),
		QueryWorkingSet: func(pid uint32) uint64 {
			mu.Lock()
			queriedAgg[pid] = true
			mu.Unlock()
			return 4 * mb
		},
	}, func(pid uint32) bool {
		return true
	})
	if len(queriedAgg) != 0 {
		t.Fatalf("TierAggressive must not query working set, got %v", queriedAgg)
	}
	if trimAgg != 2 || skipAgg != 1 {
		t.Fatalf("TierAggressive trim/skip = %d/%d, want 2/1", trimAgg, skipAgg)
	}
}
