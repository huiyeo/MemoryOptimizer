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
		settle: func() {
			if f.events != nil {
				*f.events = append(*f.events, "settle")
			}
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

func TestRunMemoryOptimizationElevatedManualAggressiveUsesGlobalKernelEmptyAndSkipsPerProcTrim(t *testing.T) {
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

	if res.Kernel != KernelCleaned || !res.Elevated {
		t.Fatalf("Kernel/Elevated = %s/%v, want cleaned/true", res.Kernel, res.Elevated)
	}
	if res.TrimmedProcs != 0 || res.SkippedProcs != 0 {
		t.Fatalf("trimmed/skipped = %d/%d, want 0/0 when kernel MemoryEmptyWorkingSets replaces per-process trim", res.TrimmedProcs, res.SkippedProcs)
	}
	if len(setter.calls) != 8 || setter.calls[0].value != memoryEmptyWorkingSets {
		t.Fatalf("calls = %d (first=%+v), want 8 starting with MemoryEmptyWorkingSets", len(setter.calls), setter.calls[0])
	}
	if res.FreedBytes != -300 {
		t.Fatalf("FreedBytes = %d, want -300 (negative preserved)", res.FreedBytes)
	}

	// privileges -> 6 pass-1 kernel calls -> settle -> 2 pass-2 kernel calls -> final settle
	wantOrder := []string{
		"privileges",
		"kernel", "kernel", "kernel", "kernel", "kernel", "kernel",
		"settle",
		"kernel", "kernel",
		"settle",
	}
	if len(events) != len(wantOrder) {
		t.Fatalf("events = %v, want %v", events, wantOrder)
	}
	for i := range wantOrder {
		if events[i] != wantOrder[i] {
			t.Fatalf("event[%d] = %q, want %q (full: %v)", i, events[i], wantOrder[i], events)
		}
	}
}

func TestRunMemoryOptimizationElevatedAutoAggressiveStillUsesProtectedTrim(t *testing.T) {
	var events []string
	probe := &fakeProbe{
		snapshots: []MemorySnapshot{{AvailBytes: 100}, {AvailBytes: 600}},
		elevated:  true,
		trimmed:   5,
		skipped:   2,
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

	res := runMemoryOptimization(TierAggressive, TriggerAuto, priv, recordingSet, probe.asProbe())

	if res.TrimmedProcs != 5 || res.SkippedProcs != 2 {
		t.Fatalf("auto aggressive must still run protected per-process trim, got %d/%d", res.TrimmedProcs, res.SkippedProcs)
	}
	if len(setter.calls) != 7 {
		t.Fatalf("auto aggressive kernel calls = %d, want 7 (no global MemoryEmptyWorkingSets)", len(setter.calls))
	}
	for _, call := range setter.calls {
		if call.infoClass == systemMemoryListInformation && call.value == memoryEmptyWorkingSets {
			t.Fatalf("auto aggressive must never call global MemoryEmptyWorkingSets")
		}
	}
	if len(events) < 2 || events[0] != "privileges" || events[1] != "trim" {
		t.Fatalf("events = %v, want privileges then trim first", events)
	}
}
