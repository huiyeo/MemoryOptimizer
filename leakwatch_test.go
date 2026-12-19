package main

import (
	"testing"
	"time"
)

func TestLeakWatchDetectsSuspectAndRespectsCooldown(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LeakWindowMin = 30
	cfg.LeakMinGrowthMB = 1024
	cfg.LeakMinPrivateMB = 1024
	cfg.LeakAlertCooldownSec = 3600

	w := NewLeakWatch()
	guard := NewProcessGuardList(nil)
	t0 := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

	// Feed 6 samples over 30 minutes growing linearly from 500 MB to 2000 MB (+1500 MB).
	var suspects []LeakSuspect
	for i := 0; i <= 5; i++ {
		at := t0.Add(time.Duration(i*6) * time.Minute)
		priv := uint64(500+i*300) * testMB
		suspects = w.Observe(at, []ProcessInfo{
			{PID: 500, Name: "chrome.exe", CreateTime: 100, PrivateBytes: priv},
			{PID: 600, Name: "dwm.exe", CreateTime: 100, PrivateBytes: priv}, // core protected -> never reported
			{PID: 700, Name: "self.exe", CreateTime: 100, PrivateBytes: priv},
		}, cfg, guard, 700)
		if i < 5 && len(suspects) != 0 {
			t.Fatalf("step %d alerted too early: %+v", i, suspects)
		}
	}
	if len(suspects) != 1 || suspects[0].PID != 500 || suspects[0].GrowthBytes != 1500*testMB {
		t.Fatalf("suspects = %+v, want single chrome.exe growth=1500MB", suspects)
	}

	// Same process inside cooldown must not alert again.
	again := w.Observe(t0.Add(35*time.Minute), []ProcessInfo{
		{PID: 500, Name: "chrome.exe", CreateTime: 100, PrivateBytes: 2500 * testMB},
	}, cfg, guard, 700)
	if len(again) != 0 {
		t.Fatalf("expected cooldown suppression, got %+v", again)
	}

	// PID reuse (different CreateTime) resets history and does not alert immediately.
	reused := w.Observe(t0.Add(36*time.Minute), []ProcessInfo{
		{PID: 500, Name: "other.exe", CreateTime: 999, PrivateBytes: 4000 * testMB},
	}, cfg, guard, 700)
	if len(reused) != 0 {
		t.Fatalf("reused PID must start fresh, got %+v", reused)
	}
}

func TestLeakWatchRejectsEachFailingCondition(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LeakWindowMin = 30
	cfg.LeakMinGrowthMB = 1024
	cfg.LeakMinPrivateMB = 2048

	guard := NewProcessGuardList(nil)
	t0 := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

	// 1. Growth below threshold.
	w1 := NewLeakWatch()
	for i := 0; i <= 5; i++ {
		s := w1.Observe(t0.Add(time.Duration(i*6)*time.Minute), []ProcessInfo{
			{PID: 10, Name: "a.exe", CreateTime: 1, PrivateBytes: uint64(2000+i*100) * testMB},
		}, cfg, guard, 1)
		if len(s) != 0 {
			t.Fatalf("small growth unexpectedly alerted: %+v", s)
		}
	}

	// 2. Current private below LeakMinPrivateMB even with enough growth.
	w2 := NewLeakWatch()
	for i := 0; i <= 5; i++ {
		s := w2.Observe(t0.Add(time.Duration(i*6)*time.Minute), []ProcessInfo{
			{PID: 20, Name: "b.exe", CreateTime: 1, PrivateBytes: uint64(200+i*250) * testMB},
		}, cfg, guard, 1)
		if len(s) != 0 {
			t.Fatalf("low private bytes unexpectedly alerted: %+v", s)
		}
	}

	// 3. Sawtooth / non-monotonic growth (ratio < 0.8).
	w3 := NewLeakWatch()
	vals := []uint64{1000, 1800, 1500, 2200, 1900, 2500} // 2 drops out of 5 steps -> 0.6 ratio
	for i, v := range vals {
		s := w3.Observe(t0.Add(time.Duration(i*6)*time.Minute), []ProcessInfo{
			{PID: 30, Name: "c.exe", CreateTime: 1, PrivateBytes: v * testMB},
		}, cfg, guard, 1)
		if len(s) != 0 {
			t.Fatalf("sawtooth growth unexpectedly alerted: %+v", s)
		}
	}

	// 4. Insufficient window coverage (20m < 90% of 30m).
	w4 := NewLeakWatch()
	for i := 0; i <= 4; i++ {
		s := w4.Observe(t0.Add(time.Duration(i*5)*time.Minute), []ProcessInfo{
			{PID: 40, Name: "d.exe", CreateTime: 1, PrivateBytes: uint64(1000+i*400) * testMB},
		}, cfg, guard, 1)
		if len(s) != 0 {
			t.Fatalf("short coverage unexpectedly alerted: %+v", s)
		}
	}
}
