package main

import (
	"encoding/binary"
	"time"
)

const (
	// Byte offsets within Windows x64 SYSTEM_PERFORMANCE_INFORMATION (source: phnt).
	perfOffsetTransitionCount = 68
	perfOffsetPageReadCount   = 80
	perfInfoMinLen            = 88

	effectMinFreedBytes int64  = 1024 * 1024
	defaultPageSize     uint64 = 4096
	// System-wide PageReadCount includes concurrent disk I/O; require positive rebound
	// before flagging a cleanup as harmful (ADR-0011).
	harmfulMinReboundPct uint32 = 15
)

// EffectVerdict classifies the delayed outcome of one optimization run.
type EffectVerdict uint8

const (
	EffectUnknown EffectVerdict = iota
	EffectUseful
	EffectRebounded
	EffectHarmful
)

func (v EffectVerdict) String() string {
	switch v {
	case EffectUseful:
		return "useful"
	case EffectRebounded:
		return "rebounded"
	case EffectHarmful:
		return "harmful"
	default:
		return "unknown"
	}
}

func (v EffectVerdict) Label() string {
	switch v {
	case EffectUseful:
		return "有效"
	case EffectRebounded:
		return "回弹"
	case EffectHarmful:
		return "有害"
	default:
		return ""
	}
}

// EffectObservation bundles the delayed snapshot and paging counters after an optimization run.
type EffectObservation struct {
	Result            OptimizeResult
	BaselineFaultRate float64 // hard-fault pages/sec before optimization; <0 means unavailable
	Later             MemorySnapshot
	LaterPaging       PagingCounters
	Elapsed           time.Duration
	PageSize          uint64
}

// EffectAssessment holds the closed-loop evaluation of an optimization run.
type EffectAssessment struct {
	RetainedBytes       int64
	ReboundPct          uint32
	ExtraHardFaultBytes uint64
	Verdict             EffectVerdict
}

// pagingDelta computes the difference between two wrapping 32-bit kernel ULONG counters.
func pagingDelta(before, after uint32) uint64 {
	return uint64(after - before)
}

// parsePagingCounters extracts TransitionCount and PageReadCount from SYSTEM_PERFORMANCE_INFORMATION.
func parsePagingCounters(buf []byte) PagingCounters {
	if len(buf) < perfInfoMinLen {
		return PagingCounters{}
	}
	return PagingCounters{
		Valid:          true,
		SoftFaults:     binary.LittleEndian.Uint32(buf[perfOffsetTransitionCount : perfOffsetTransitionCount+4]),
		HardFaultPages: binary.LittleEndian.Uint32(buf[perfOffsetPageReadCount : perfOffsetPageReadCount+4]),
	}
}

// assessEffect computes retained memory, rebound ratio, extra hard-fault bytes, and a verdict.
func assessEffect(obs EffectObservation, cfg Config) EffectAssessment {
	norm := cfg.Normalize()
	if obs.Later.TotalBytes == 0 {
		return EffectAssessment{Verdict: EffectUnknown}
	}

	pageSize := obs.PageSize
	if pageSize == 0 {
		pageSize = defaultPageSize
	}

	retained := int64(obs.Later.AvailBytes) - int64(obs.Result.Before.AvailBytes)

	var reboundPct uint32
	if obs.Result.FreedBytes > 0 {
		rebounded := int64(obs.Result.After.AvailBytes) - int64(obs.Later.AvailBytes)
		if rebounded > 0 {
			reboundPct = computePercent(uint64(rebounded), uint64(obs.Result.FreedBytes))
		}
	}

	var extraFaultBytes uint64
	countersReady := obs.Result.PagingAfter.Valid && obs.LaterPaging.Valid && obs.BaselineFaultRate >= 0 && obs.Elapsed > 0
	if countersReady {
		windowFaults := float64(pagingDelta(obs.Result.PagingAfter.HardFaultPages, obs.LaterPaging.HardFaultPages))
		expectedFaults := obs.BaselineFaultRate * obs.Elapsed.Seconds()
		if windowFaults > expectedFaults {
			extraFaultBytes = uint64((windowFaults - expectedFaults) * float64(pageSize))
		}
	}

	a := EffectAssessment{
		RetainedBytes:       retained,
		ReboundPct:          reboundPct,
		ExtraHardFaultBytes: extraFaultBytes,
		Verdict:             EffectUseful,
	}

	if obs.Result.FreedBytes >= effectMinFreedBytes {
		if countersReady && reboundPct >= harmfulMinReboundPct {
			harmfulThreshold := (uint64(obs.Result.FreedBytes) * uint64(norm.HarmfulRefaultPct)) / 100
			if extraFaultBytes >= harmfulThreshold {
				a.Verdict = EffectHarmful
				return a
			}
		}
		if reboundPct >= norm.ReboundPct {
			a.Verdict = EffectRebounded
			return a
		}
	}

	return a
}
