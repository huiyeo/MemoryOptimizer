package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHistoryAppendLoadAndSkipMalformed(t *testing.T) {
	path := filepath.Join(t.TempDir(), historyFileName)

	// Missing file returns empty slice with nil error.
	empty, err := LoadHistory(path, 100)
	if err != nil || len(empty) != 0 {
		t.Fatalf("missing LoadHistory = (%v, %v), want empty/nil", empty, err)
	}

	t0 := time.Date(2026, 12, 19, 9, 0, 0, 0, time.Local)
	e1 := newHistoryEntry(t0, OptimizeResult{
		Tier:       TierBalanced,
		Trigger:    TriggerAuto,
		Kernel:     KernelCleaned,
		FreedBytes: 512 * testMB,
	}, EffectAssessment{Verdict: EffectUseful, RetainedBytes: 400 * testMB})
	if err := AppendHistory(path, e1, 100); err != nil {
		t.Fatalf("AppendHistory error = %v", err)
	}

	// Inject a malformed line directly into the JSONL file.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{not valid json\n")
	f.Close()

	loaded, err := LoadHistory(path, 100)
	if err != nil {
		t.Fatalf("LoadHistory error = %v", err)
	}
	if len(loaded) != 1 || loaded[0].Verdict != "useful" || loaded[0].Retained != 400*testMB {
		t.Fatalf("loaded = %+v, want 1 valid useful entry", loaded)
	}
}

func TestHistoryCompactionCapsEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), historyFileName)
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	maxEntries := 10
	// Compact threshold is floor(10 * 5 / 4) = 12, so writing 13 triggers compaction to last 10.
	for i := 0; i < 13; i++ {
		e := HistoryEntry{
			At:      base.Add(time.Duration(i) * time.Minute),
			Tier:    TierLight.String(),
			Trigger: TriggerAuto.String(),
			Verdict: EffectUseful.String(),
			Freed:   int64(i),
		}
		if err := AppendHistory(path, e, maxEntries); err != nil {
			t.Fatalf("AppendHistory[%d] error = %v", i, err)
		}
	}
	loaded, err := LoadHistory(path, 100)
	if err != nil {
		t.Fatalf("LoadHistory error = %v", err)
	}
	if len(loaded) != maxEntries {
		t.Fatalf("len(loaded) = %d, want compacted %d", len(loaded), maxEntries)
	}
	if loaded[0].Freed != 3 || loaded[len(loaded)-1].Freed != 12 {
		t.Fatalf("kept range Freed = [%d..%d], want [3..12]", loaded[0].Freed, loaded[len(loaded)-1].Freed)
	}
}

func TestSummarizeDayLocalBoundary(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, loc)
	entries := []HistoryEntry{
		// Yesterday 23:59 in UTC+8 -> excluded.
		{At: time.Date(2026, 12, 18, 23, 59, 0, 0, loc), Verdict: "useful", Retained: 500 * testMB},
		// Today 00:01 in UTC+8 (2026-12-18 16:01 UTC) -> included.
		{At: time.Date(2026, 12, 18, 16, 1, 0, 0, time.UTC), Verdict: "useful", Retained: 800 * testMB},
		{At: now.Add(-time.Hour), Verdict: "rebounded", Retained: 100 * testMB},
		{At: now.Add(-10 * time.Minute), Verdict: "harmful", Retained: -50 * testMB},
	}

	s := SummarizeDay(entries, now)
	if s.Runs != 3 || s.Useful != 1 || s.Rebounded != 1 || s.Harmful != 1 {
		t.Fatalf("summary = %+v, want runs=3 useful=1 rebounded=1 harmful=1", s)
	}
	if s.Retained != 850*testMB {
		t.Fatalf("summary Retained = %d, want %d", s.Retained, 850*testMB)
	}
}
