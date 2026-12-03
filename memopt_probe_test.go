package main

import "testing"

// fakeProbe 按预设顺序返回快照，并固定提权状态与裁剪计数。
type fakeProbe struct {
	snapshots []MemorySnapshot
	idx       int
	elevated  bool
	trimmed   int
}

func (f *fakeProbe) asProbe() systemProbe {
	return systemProbe{
		snapshot: func() MemorySnapshot {
			s := f.snapshots[f.idx]
			f.idx++
			return s
		},
		elevated: func() bool { return f.elevated },
		trim:     func() int { return f.trimmed },
	}
}

func TestRunMemoryOptimizationSkipsKernelWhenNotElevated(t *testing.T) {
	probe := &fakeProbe{
		snapshots: []MemorySnapshot{{AvailBytes: 100}, {AvailBytes: 250}},
		elevated:  false,
		trimmed:   7,
	}
	setter := &recordingSetter{}
	privilegesRequested := false
	priv := func(names []string) []KernelFailure {
		privilegesRequested = true
		return nil
	}

	res := runMemoryOptimization(priv, setter.set, probe.asProbe())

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
	if res.TrimmedProcs != 7 {
		t.Fatalf("TrimmedProcs = %d, want 7", res.TrimmedProcs)
	}
	if res.FreedBytes != 150 {
		t.Fatalf("FreedBytes = %d, want 150 (250-100)", res.FreedBytes)
	}
	if len(res.KernelFails) != 0 {
		t.Fatalf("KernelFails = %v, want none", res.KernelFails)
	}
}

func TestRunMemoryOptimizationElevatedAssemblesResult(t *testing.T) {
	probe := &fakeProbe{
		snapshots: []MemorySnapshot{{AvailBytes: 500}, {AvailBytes: 200}},
		elevated:  true,
		trimmed:   3,
	}
	setter := &recordingSetter{} // every NtSetSystemInformation succeeds

	res := runMemoryOptimization(grantAll, setter.set, probe.asProbe())

	if res.Kernel != KernelCleaned {
		t.Fatalf("Kernel = %s, want cleaned", res.Kernel)
	}
	if !res.Elevated {
		t.Fatalf("Elevated = false, want true")
	}
	if len(setter.calls) != 6 {
		t.Fatalf("setInfo calls = %d, want 6", len(setter.calls))
	}
	if res.FreedBytes != -300 {
		t.Fatalf("FreedBytes = %d, want -300 (200-500, negative preserved)", res.FreedBytes)
	}
	if res.TrimmedProcs != 3 {
		t.Fatalf("TrimmedProcs = %d, want 3", res.TrimmedProcs)
	}
}
