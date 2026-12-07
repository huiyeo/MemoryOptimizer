package main

import (
	"testing"
	"unsafe"
)

type fakeProbe struct {
	snapshots []MemorySnapshot
	idx       int
	elevated  bool
	trimmed   int
	skipped   int
	events    *[]string
}

func (f *fakeProbe) asProbe() systemProbe {
	return systemProbe{
		snapshot: func() MemorySnapshot {
			s := f.snapshots[f.idx]
			f.idx++
			return s
		},
		elevated: func() bool { return f.elevated },
		trim: func(tier CleanupTier, trigger TriggerSource) (int, int) {
			if f.events != nil {
				*f.events = append(*f.events, "trim")
			}
			return f.trimmed, f.skipped
		},
	}
}

func TestRunMemoryOptimizationSkipsKernelWhenNotElevated(t *testing.T) {
	probe := &fakeProbe{
		snapshots: []MemorySnapshot{{AvailBytes: 100}, {AvailBytes: 250}},
		elevated:  false,
		trimmed:   7,
		skipped:   4,
	}
	setter := &recordingSetter{}
	privilegesRequested := false
	priv := func(names []string) []KernelFailure {
		privilegesRequested = true
		return nil
	}

	res := runMemoryOptimization(TierBalanced, TriggerAuto, priv, setter.set, probe.asProbe())

	if res.Kernel != KernelSkipped {
		t.Fatalf("Kernel = %s, want skipped", res.Kernel)
	}
	if res.Elevated {
		t.Fatalf("Elevated = true, want false")
	}
	if privilegesRequested {
		t.Fatalf("privileges must not be requested when not elevated")
	}
	if len(setter.calls) != 0 {
		t.Fatalf("setInfo calls = %d, want 0 when not elevated", len(setter.calls))
	}
	if res.TrimmedProcs != 7 || res.SkippedProcs != 4 {
		t.Fatalf("trimmed/skipped = %d/%d, want 7/4", res.TrimmedProcs, res.SkippedProcs)
	}
	if res.Tier != TierBalanced || res.Trigger != TriggerAuto {
		t.Fatalf("tier/trigger = %s/%s, want balanced/auto", res.Tier, res.Trigger)
	}
	if res.FreedBytes != 150 {
		t.Fatalf("FreedBytes = %d, want 150", res.FreedBytes)
	}
	if len(res.KernelFails) != 0 {
		t.Fatalf("KernelFails = %v, want none", res.KernelFails)
	}
}

func TestRunMemoryOptimizationElevatedOrderAndResult(t *testing.T) {
	var events []string
	probe := &fakeProbe{
		snapshots: []MemorySnapshot{{AvailBytes: 500}, {AvailBytes: 200}},
		elevated:  true,
		trimmed:   3,
		skipped:   9,
		events:    &events,
	}
	priv := func(names []string) []KernelFailure {
		events = append(events, "privileges")
		return nil
	}
	setter := &recordingSetter{}
	recordingSet := func(infoClass uintptr, buf unsafe.Pointer, size uintptr) uintptr {
		events = append(events, "kernel")
		return setter.set(infoClass, buf, size)
	}

	res := runMemoryOptimization(TierAggressive, TriggerManual, priv, recordingSet, probe.asProbe())

	if res.Kernel != KernelCleaned {
		t.Fatalf("Kernel = %s, want cleaned", res.Kernel)
	}
	if !res.Elevated {
		t.Fatalf("Elevated = false, want true")
	}
	if len(setter.calls) != 4 {
		t.Fatalf("setInfo calls = %d, want 4", len(setter.calls))
	}
	if res.FreedBytes != -300 {
		t.Fatalf("FreedBytes = %d, want -300 (negative preserved)", res.FreedBytes)
	}
	if res.TrimmedProcs != 3 || res.SkippedProcs != 9 {
		t.Fatalf("trimmed/skipped = %d/%d, want 3/9", res.TrimmedProcs, res.SkippedProcs)
	}
	if res.Tier != TierAggressive || res.Trigger != TriggerManual {
		t.Fatalf("tier/trigger = %s/%s, want aggressive/manual", res.Tier, res.Trigger)
	}

	wantOrder := []string{"privileges", "trim", "kernel", "kernel", "kernel", "kernel"}
	if len(events) != len(wantOrder) {
		t.Fatalf("events = %v, want %v", events, wantOrder)
	}
	for i := range wantOrder {
		if events[i] != wantOrder[i] {
			t.Fatalf("event[%d] = %q, want %q (full: %v)", i, events[i], wantOrder[i], events)
		}
	}
}
