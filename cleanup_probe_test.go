package main

import (
	"testing"
	"unsafe"
)

type fakeProbe struct {
	snapshots       []MemorySnapshot
	idx             int
	elevated        bool
	trimmed         int
	skipped         int
	diskSafe        *bool
	memoryListStats *MemoryListStats
	listsSeq        []MemoryListStats
	listsIdx        int
	pagingSeq       []PagingCounters
	pagingIdx       int
	events          *[]string
}

func (f *fakeProbe) asProbe() systemProbe {
	p := systemProbe{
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
	if f.diskSafe != nil {
		safe := *f.diskSafe
		p.canFlushDisk = func() bool { return safe }
	}
	if len(f.listsSeq) > 0 {
		p.memoryListStats = func() MemoryListStats {
			if f.listsIdx >= len(f.listsSeq) {
				return f.listsSeq[len(f.listsSeq)-1]
			}
			s := f.listsSeq[f.listsIdx]
			f.listsIdx++
			return s
		}
	} else if f.memoryListStats != nil {
		stats := *f.memoryListStats
		p.memoryListStats = func() MemoryListStats { return stats }
	}
	if len(f.pagingSeq) > 0 {
		p.pagingCounters = func() PagingCounters {
			if f.pagingIdx >= len(f.pagingSeq) {
				return f.pagingSeq[len(f.pagingSeq)-1]
			}
			c := f.pagingSeq[f.pagingIdx]
			f.pagingIdx++
			return c
		}
	}
	return p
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

func TestRunMemoryOptimizationElevatedManualAggressiveUsesGlobalKernelEmptyAfterCombine(t *testing.T) {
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
	if len(setter.calls) != 8 || setter.calls[0].infoClass != systemCombinePhysicalMemoryInformation || setter.calls[1].value != memoryEmptyWorkingSets {
		t.Fatalf("calls = %d (first=%+v, second=%+v), want 8 starting with Combine then MemoryEmptyWorkingSets", len(setter.calls), setter.calls[0], setter.calls[1])
	}
	if res.FreedBytes != -300 {
		t.Fatalf("FreedBytes = %d, want -300 (negative preserved)", res.FreedBytes)
	}

	// privileges -> Combine + 5 pass-1 kernel calls -> settle -> 2 pass-2 kernel calls -> final settle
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

func TestRunMemoryOptimizationSkipsDuplicateSettleWhenPass2Skipped(t *testing.T) {
	var events []string
	lowResidual := MemoryListStats{
		Valid:         true,
		ModifiedBytes: 10 * 1024 * 1024,
		StandbyBytes:  20 * 1024 * 1024,
	}
	probe := &fakeProbe{
		snapshots:       []MemorySnapshot{{AvailBytes: 100}, {AvailBytes: 900}},
		elevated:        true,
		memoryListStats: &lowResidual,
		events:          &events,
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
	if res.Kernel != KernelCleaned || len(setter.calls) != 6 {
		t.Fatalf("Kernel=%s calls=%d, want cleaned/6", res.Kernel, len(setter.calls))
	}

	// Only ONE settle when pass-2 is skipped.
	wantOrder := []string{
		"privileges",
		"kernel", "kernel", "kernel", "kernel", "kernel", "kernel",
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

func TestRunMemoryOptimizationElevatedAutoAggressiveRunsCombineBeforeProtectedTrim(t *testing.T) {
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
	if setter.calls[0].infoClass != systemCombinePhysicalMemoryInformation {
		t.Fatalf("first kernel call = %+v, want CombinePhysicalMemory", setter.calls[0])
	}
	for _, call := range setter.calls {
		if call.infoClass == systemMemoryListInformation && call.value == memoryEmptyWorkingSets {
			t.Fatalf("auto aggressive must never call global MemoryEmptyWorkingSets")
		}
	}
	if len(events) < 3 || events[0] != "privileges" || events[1] != "kernel" || events[2] != "trim" {
		t.Fatalf("events = %v, want privileges -> combine(kernel) -> trim first", events)
	}
}

func TestRunMemoryOptimizationDiskGuardSkipsFlushOnManualBalanced(t *testing.T) {
	diskUnsafe := false
	probe := &fakeProbe{
		snapshots: []MemorySnapshot{{AvailBytes: 100}, {AvailBytes: 300}},
		elevated:  true,
		trimmed:   4,
		diskSafe:  &diskUnsafe,
	}
	setter := &recordingSetter{}
	res := runMemoryOptimization(TierBalanced, TriggerManual, grantAll, setter.set, probe.asProbe())

	if res.Kernel != KernelCleaned || len(res.KernelFails) != 0 {
		t.Fatalf("Kernel=%s fails=%v, want cleaned/none", res.Kernel, res.KernelFails)
	}
	if len(setter.calls) != 4 {
		t.Fatalf("calls = %d, want 4 when disk guard skips FlushModifiedList", len(setter.calls))
	}
	for _, call := range setter.calls {
		if call.infoClass == systemMemoryListInformation && call.value == memoryFlushModifiedList {
			t.Fatalf("FlushModifiedList must not run when diskSafe is false")
		}
	}
}

func TestRunMemoryOptimizationCapturesPagingAndListStats(t *testing.T) {
	probe := &fakeProbe{
		snapshots: []MemorySnapshot{{AvailBytes: 100}, {AvailBytes: 400}},
		elevated:  false,
		listsSeq: []MemoryListStats{
			{Valid: true, StandbyBytes: 1000},
			{Valid: true, StandbyBytes: 200},
		},
		pagingSeq: []PagingCounters{
			{Valid: true, HardFaultPages: 10, SoftFaults: 20},
			{Valid: true, HardFaultPages: 14, SoftFaults: 35},
		},
	}
	res := runMemoryOptimization(TierBalanced, TriggerAuto, grantAll, (&recordingSetter{}).set, probe.asProbe())
	if !res.PagingBefore.Valid || res.PagingBefore.HardFaultPages != 10 {
		t.Fatalf("PagingBefore = %+v, want Valid hard=10", res.PagingBefore)
	}
	if !res.PagingAfter.Valid || res.PagingAfter.HardFaultPages != 14 || res.PagingAfter.SoftFaults != 35 {
		t.Fatalf("PagingAfter = %+v, want Valid hard=14 soft=35", res.PagingAfter)
	}
	if !res.ListsBefore.Valid || res.ListsBefore.StandbyBytes != 1000 {
		t.Fatalf("ListsBefore = %+v, want Valid standby=1000", res.ListsBefore)
	}
	if !res.ListsAfter.Valid || res.ListsAfter.StandbyBytes != 200 {
		t.Fatalf("ListsAfter = %+v, want Valid standby=200", res.ListsAfter)
	}
}
