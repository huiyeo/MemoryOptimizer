package main

import (
	"encoding/binary"
	"math"
	"testing"
	"time"
)

func TestPagingDeltaWrapsAroundUint32(t *testing.T) {
	if got := pagingDelta(math.MaxUint32-9, 5); got != 15 {
		t.Fatalf("pagingDelta wrap = %d, want 15", got)
	}
	if got := pagingDelta(100, 142); got != 42 {
		t.Fatalf("pagingDelta normal = %d, want 42", got)
	}
}

func TestParsePagingCounters(t *testing.T) {
	short := make([]byte, perfInfoMinLen-1)
	if got := parsePagingCounters(short); got.Valid {
		t.Fatalf("expected invalid for short buffer len=%d", len(short))
	}

	buf := make([]byte, perfInfoMinLen)
	binary.LittleEndian.PutUint32(buf[perfOffsetTransitionCount:], 123456)
	binary.LittleEndian.PutUint32(buf[perfOffsetPageReadCount:], 7890)
	got := parsePagingCounters(buf)
	if !got.Valid || got.SoftFaults != 123456 || got.HardFaultPages != 7890 {
		t.Fatalf("parsePagingCounters = %+v, want Valid soft=123456 hard=7890", got)
	}
}

func TestAssessEffectVerdicts(t *testing.T) {
	cfg := DefaultConfig()
	baseResult := OptimizeResult{
		Before:      MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2 * testGB, LoadPct: 87},
		After:       MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 3 * testGB, LoadPct: 81},
		FreedBytes:  1 * testGB,
		PagingAfter: PagingCounters{Valid: true, HardFaultPages: 1000},
	}

	// Missing later snapshot -> Unknown.
	if got := assessEffect(EffectObservation{Result: baseResult}, cfg); got.Verdict != EffectUnknown {
		t.Fatalf("missing later snapshot verdict = %s, want unknown", got.Verdict)
	}

	// Useful: keeps most of the gain and hard faults match baseline.
	useful := assessEffect(EffectObservation{
		Result:            baseResult,
		BaselineFaultRate: 10,
		Later:             MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2800 * testMB},
		LaterPaging:       PagingCounters{Valid: true, HardFaultPages: 1600}, // 600 faults == 10/s * 60s
		Elapsed:           60 * time.Second,
		PageSize:          4096,
	}, cfg)
	if useful.Verdict != EffectUseful {
		t.Fatalf("useful verdict = %s, want useful (got %+v)", useful.Verdict, useful)
	}
	if useful.RetainedBytes != 752*testMB {
		t.Fatalf("RetainedBytes = %d, want %d", useful.RetainedBytes, 752*testMB)
	}
	if useful.ReboundPct != 26 {
		t.Fatalf("ReboundPct = %d, want 26", useful.ReboundPct)
	}
	if useful.ExtraHardFaultBytes != 0 {
		t.Fatalf("ExtraHardFaultBytes = %d, want 0", useful.ExtraHardFaultBytes)
	}

	// Rebounded: lost >= 80% of FreedBytes with low extra hard faults.
	rebounded := assessEffect(EffectObservation{
		Result:            baseResult,
		BaselineFaultRate: 10,
		Later:             MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2100 * testMB},
		LaterPaging:       PagingCounters{Valid: true, HardFaultPages: 1700},
		Elapsed:           60 * time.Second,
		PageSize:          4096,
	}, cfg)
	if rebounded.Verdict != EffectRebounded || rebounded.ReboundPct < cfg.ReboundPct {
		t.Fatalf("rebounded = %+v, want verdict=rebounded rebound>=%d", rebounded, cfg.ReboundPct)
	}

	// Harmful: extra hard-fault bytes >= 50% of FreedBytes (512 MB = 131072 4KB pages)
	// paired with meaningful rebound (>= harmfulMinReboundPct).
	harmful := assessEffect(EffectObservation{
		Result:            baseResult,
		BaselineFaultRate: 0,
		Later:             MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2500 * testMB},
		LaterPaging:       PagingCounters{Valid: true, HardFaultPages: 1000 + 131072},
		Elapsed:           60 * time.Second,
		PageSize:          4096,
	}, cfg)
	if harmful.Verdict != EffectHarmful || harmful.ExtraHardFaultBytes != 512*testMB {
		t.Fatalf("harmful = %+v, want verdict=harmful extra=%d", harmful, 512*testMB)
	}

	// Concurrent disk I/O with zero rebound must not be flagged as Harmful, while still
	// recording ExtraHardFaultBytes for telemetry.
	concurrentIO := assessEffect(EffectObservation{
		Result:            baseResult,
		BaselineFaultRate: 0,
		Later:             MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 3500 * testMB},
		LaterPaging:       PagingCounters{Valid: true, HardFaultPages: 1000 + 262144},
		Elapsed:           60 * time.Second,
		PageSize:          4096,
	}, cfg)
	if concurrentIO.Verdict != EffectUseful || concurrentIO.ReboundPct != 0 || concurrentIO.ExtraHardFaultBytes != 1024*testMB {
		t.Fatalf("concurrentIO = %+v, want verdict=useful rebound=0 extra=%d", concurrentIO, 1024*testMB)
	}

	// Boundary around harmfulMinReboundPct (15%): 14% -> Useful, 15% -> Harmful.
	boundaryBase := OptimizeResult{
		Before:      MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2000 * testMB},
		After:       MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2100 * testMB},
		FreedBytes:  100 * testMB,
		PagingAfter: PagingCounters{Valid: true, HardFaultPages: 1000},
	}
	belowGate := assessEffect(EffectObservation{
		Result:            boundaryBase,
		BaselineFaultRate: 0,
		Later:             MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2086 * testMB},
		LaterPaging:       PagingCounters{Valid: true, HardFaultPages: 1000 + 12800},
		Elapsed:           60 * time.Second,
		PageSize:          4096,
	}, cfg)
	if belowGate.Verdict != EffectUseful || belowGate.ReboundPct != 14 {
		t.Fatalf("belowGate = %+v, want verdict=useful rebound=14", belowGate)
	}
	atGate := assessEffect(EffectObservation{
		Result:            boundaryBase,
		BaselineFaultRate: 0,
		Later:             MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2085 * testMB},
		LaterPaging:       PagingCounters{Valid: true, HardFaultPages: 1000 + 12800},
		Elapsed:           60 * time.Second,
		PageSize:          4096,
	}, cfg)
	if atGate.Verdict != EffectHarmful || atGate.ReboundPct != 15 {
		t.Fatalf("atGate = %+v, want verdict=harmful rebound=15", atGate)
	}

	// Missing baseline must never classify as Harmful even with huge fault delta.
	noBaseline := assessEffect(EffectObservation{
		Result:            baseResult,
		BaselineFaultRate: -1,
		Later:             MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2900 * testMB},
		LaterPaging:       PagingCounters{Valid: true, HardFaultPages: 1000 + 200000},
		Elapsed:           60 * time.Second,
		PageSize:          4096,
	}, cfg)
	if noBaseline.Verdict != EffectUseful {
		t.Fatalf("no baseline verdict = %s, want useful", noBaseline.Verdict)
	}

	// FreedBytes < 1 MiB must not be flagged as Rebounded or Harmful.
	tiny := baseResult
	tiny.After.AvailBytes = tiny.Before.AvailBytes + 512*1024
	tiny.FreedBytes = 512 * 1024
	tinyEval := assessEffect(EffectObservation{
		Result:            tiny,
		BaselineFaultRate: 0,
		Later:             MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 1 * testGB},
		LaterPaging:       PagingCounters{Valid: true, HardFaultPages: 1000 + 200000},
		Elapsed:           60 * time.Second,
		PageSize:          4096,
	}, cfg)
	if tinyEval.Verdict != EffectUseful {
		t.Fatalf("tiny freed verdict = %s, want useful", tinyEval.Verdict)
	}
}

func TestAssessEffectHandlesUint32CounterWrap(t *testing.T) {
	cfg := DefaultConfig()
	res := OptimizeResult{
		Before:      MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2 * testGB},
		After:       MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2100 * testMB},
		FreedBytes:  100 * testMB,
		PagingAfter: PagingCounters{Valid: true, HardFaultPages: math.MaxUint32 - 99},
	}
	// 12800 pages * 4096 = 50 MB == 50% of 100 MB, with 50% rebound -> Harmful.
	got := assessEffect(EffectObservation{
		Result:            res,
		BaselineFaultRate: 0,
		Later:             MemorySnapshot{TotalBytes: 16 * testGB, AvailBytes: 2050 * testMB},
		LaterPaging:       PagingCounters{Valid: true, HardFaultPages: 12700},
		Elapsed:           60 * time.Second,
		PageSize:          4096,
	}, cfg)
	if got.Verdict != EffectHarmful || got.ExtraHardFaultBytes != 50*testMB {
		t.Fatalf("wrapped counter assessment = %+v, want harmful extra=50MB", got)
	}
}
