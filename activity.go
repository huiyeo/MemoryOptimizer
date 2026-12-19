package main

import (
	"sync"
	"time"
)

type activityEntry struct {
	at         time.Time
	createTime int64
}

// ActivityTracker records when each process last held the foreground window.
// Processes never seen in the foreground since tracking started report known=false.
type ActivityTracker struct {
	mu     sync.Mutex
	lastFg map[uint32]activityEntry
}

// NewActivityTracker returns an empty ActivityTracker.
func NewActivityTracker() *ActivityTracker {
	return &ActivityTracker{
		lastFg: make(map[uint32]activityEntry),
	}
}

// MarkForeground updates the foreground timestamp for pid, ignoring kernel pseudo-PIDs (<= 4).
func (t *ActivityTracker) MarkForeground(pid uint32, now time.Time) {
	if t == nil || pid <= 4 {
		return
	}
	t.mu.Lock()
	entry := t.lastFg[pid]
	entry.at = now
	t.lastFg[pid] = entry
	t.mu.Unlock()
}

// IdleFor reports how long proc has been away from the foreground.
// If CreateTime differs from the recorded identity, the PID was reused and the entry is dropped.
func (t *ActivityTracker) IdleFor(p ProcessInfo, now time.Time) (time.Duration, bool) {
	if t == nil || p.PID <= 4 {
		return 0, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	entry, ok := t.lastFg[p.PID]
	if !ok {
		return 0, false
	}
	if entry.createTime != 0 && p.CreateTime != 0 && entry.createTime != p.CreateTime {
		delete(t.lastFg, p.PID)
		return 0, false
	}
	if entry.createTime == 0 && p.CreateTime != 0 {
		entry.createTime = p.CreateTime
		t.lastFg[p.PID] = entry
	}
	if now.Before(entry.at) {
		return 0, true
	}
	return now.Sub(entry.at), true
}

// Prune removes entries whose PIDs are no longer alive or whose CreateTime no longer matches.
func (t *ActivityTracker) Prune(alive []ProcessInfo) {
	if t == nil {
		return
	}
	liveMap := make(map[uint32]int64, len(alive))
	for _, p := range alive {
		liveMap[p.PID] = p.CreateTime
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	for pid, entry := range t.lastFg {
		ct, ok := liveMap[pid]
		if !ok {
			delete(t.lastFg, pid)
			continue
		}
		if entry.createTime != 0 && ct != 0 && entry.createTime != ct {
			delete(t.lastFg, pid)
		}
	}
}
