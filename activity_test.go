package main

import (
	"sync"
	"testing"
	"time"
)

func TestActivityTrackerIdleAndPIDReuse(t *testing.T) {
	tracker := NewActivityTracker()
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	p := ProcessInfo{PID: 400, Name: "editor.exe", CreateTime: 1000}
	if _, known := tracker.IdleFor(p, t0); known {
		t.Fatalf("unseen process must return known=false")
	}

	// PID <= 4 ignored.
	tracker.MarkForeground(4, t0)
	if _, known := tracker.IdleFor(ProcessInfo{PID: 4}, t0); known {
		t.Fatalf("system PID 4 must be ignored")
	}

	tracker.MarkForeground(400, t0)
	idle, known := tracker.IdleFor(p, t0.Add(30*time.Second))
	if !known || idle != 30*time.Second {
		t.Fatalf("IdleFor = (%v, %v), want (30s, true)", idle, known)
	}

	// Clock skew before recorded timestamp clamps to 0.
	idle, known = tracker.IdleFor(p, t0.Add(-5*time.Second))
	if !known || idle != 0 {
		t.Fatalf("clock-skew IdleFor = (%v, %v), want (0, true)", idle, known)
	}

	// CreateTime change indicates PID reuse -> entry resets to known=false.
	reused := ProcessInfo{PID: 400, Name: "other.exe", CreateTime: 2000}
	if _, known := tracker.IdleFor(reused, t0.Add(time.Minute)); known {
		t.Fatalf("reused PID with new CreateTime must return known=false")
	}
	if _, known := tracker.IdleFor(p, t0.Add(time.Minute)); known {
		t.Fatalf("reset entry must stay deleted after PID reuse")
	}
}

func TestActivityTrackerPruneAndConcurrency(t *testing.T) {
	tracker := NewActivityTracker()
	t0 := time.Now()
	tracker.MarkForeground(10, t0)
	tracker.MarkForeground(20, t0)
	tracker.MarkForeground(30, t0)
	_, _ = tracker.IdleFor(ProcessInfo{PID: 20, CreateTime: 55}, t0)

	tracker.Prune([]ProcessInfo{
		{PID: 10, CreateTime: 11},
		{PID: 20, CreateTime: 99}, // CreateTime mismatch -> pruned
	})
	if _, known := tracker.IdleFor(ProcessInfo{PID: 10, CreateTime: 11}, t0); !known {
		t.Fatalf("alive PID 10 should remain")
	}
	if _, known := tracker.IdleFor(ProcessInfo{PID: 20, CreateTime: 55}, t0); known {
		t.Fatalf("mismatched CreateTime PID 20 should be pruned")
	}
	if _, known := tracker.IdleFor(ProcessInfo{PID: 30}, t0); known {
		t.Fatalf("exited PID 30 should be pruned")
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id uint32) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				tracker.MarkForeground(100+id, t0.Add(time.Duration(j)*time.Second))
				_, _ = tracker.IdleFor(ProcessInfo{PID: 100 + id, CreateTime: 1}, t0.Add(time.Duration(j+1)*time.Second))
			}
		}(uint32(i))
	}
	wg.Wait()
}
