package main

import "time"

const (
	leakMinCoverageRatio = 0.9
	leakMonotonicRatio   = 0.8
	leakMinSamples       = 2
)

type procKey struct {
	PID        uint32
	CreateTime int64
}

type leakSample struct {
	at           time.Time
	privateBytes uint64
}

// LeakSuspect describes a process showing sustained monotonic private-memory growth.
type LeakSuspect struct {
	Name         string
	PID          uint32
	PrivateBytes uint64
	GrowthBytes  uint64
	Window       time.Duration
}

// LeakWatch tracks per-process private-commit history to surface suspected memory leaks.
type LeakWatch struct {
	samples   map[procKey][]leakSample
	alertedAt map[procKey]time.Time
}

// NewLeakWatch constructs an empty LeakWatch tracker.
func NewLeakWatch() *LeakWatch {
	return &LeakWatch{
		samples:   make(map[procKey][]leakSample),
		alertedAt: make(map[procKey]time.Time),
	}
}

// Observe records a process snapshot and returns suspects meeting all growth and monotonicity criteria.
func (w *LeakWatch) Observe(now time.Time, procs []ProcessInfo, cfg Config, guard *ProcessGuardList, selfPID uint32) []LeakSuspect {
	norm := cfg.Normalize()
	if !norm.LeakWatchEnabled {
		return nil
	}

	window := time.Duration(norm.LeakWindowMin) * time.Minute
	cutoff := now.Add(-window)
	minCoverage := time.Duration(float64(window) * leakMinCoverageRatio)
	minGrowth := norm.LeakMinGrowthMB * 1024 * 1024
	minPrivate := norm.LeakMinPrivateMB * 1024 * 1024
	cooldown := time.Duration(norm.LeakAlertCooldownSec) * time.Second

	alive := make(map[procKey]struct{}, len(procs))
	var suspects []LeakSuspect

	for _, p := range procs {
		if p.PID <= 4 || (selfPID != 0 && p.PID == selfPID) || p.PrivateBytes == 0 {
			continue
		}
		if guard != nil && guard.IsCoreProtected(p.Name) {
			continue
		}

		key := procKey{PID: p.PID, CreateTime: p.CreateTime}
		alive[key] = struct{}{}

		hist := pruneSamples(w.samples[key], cutoff)
		hist = append(hist, leakSample{at: now, privateBytes: p.PrivateBytes})
		w.samples[key] = hist

		if len(hist) < leakMinSamples {
			continue
		}
		first := hist[0]
		last := hist[len(hist)-1]
		span := last.at.Sub(first.at)
		if span < minCoverage {
			continue
		}
		if last.privateBytes <= first.privateBytes {
			continue
		}
		growth := last.privateBytes - first.privateBytes
		if growth < minGrowth || last.privateBytes < minPrivate {
			continue
		}
		if !isMonotonicGrowth(hist, leakMonotonicRatio) {
			continue
		}
		if alerted, ok := w.alertedAt[key]; ok && now.Sub(alerted) < cooldown {
			continue
		}

		w.alertedAt[key] = now
		suspects = append(suspects, LeakSuspect{
			Name:         p.Name,
			PID:          p.PID,
			PrivateBytes: last.privateBytes,
			GrowthBytes:  growth,
			Window:       span,
		})
	}

	for k := range w.samples {
		if _, ok := alive[k]; !ok {
			delete(w.samples, k)
			delete(w.alertedAt, k)
		}
	}

	return suspects
}

func pruneSamples(hist []leakSample, cutoff time.Time) []leakSample {
	drop := 0
	for drop < len(hist) && hist[drop].at.Before(cutoff) {
		drop++
	}
	if drop == 0 {
		return hist
	}
	return append(hist[:0], hist[drop:]...)
}

func isMonotonicGrowth(hist []leakSample, minRatio float64) bool {
	if len(hist) < leakMinSamples {
		return false
	}
	nonDecreasing := 0
	steps := len(hist) - 1
	for i := 1; i < len(hist); i++ {
		if hist[i].privateBytes >= hist[i-1].privateBytes {
			nonDecreasing++
		}
	}
	return float64(nonDecreasing)/float64(steps) >= minRatio
}
