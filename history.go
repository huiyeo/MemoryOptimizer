package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	historyFileName = "history.jsonl"

	historyCompactNum = 5
	historyCompactDen = 4
)

// HistoryEntry records one completed optimization run and its delayed EffectAssessment.
type HistoryEntry struct {
	At          time.Time `json:"at"`
	Trigger     string    `json:"trigger"`
	Tier        string    `json:"tier"`
	Kernel      string    `json:"kernel"`
	BeforeAvail uint64    `json:"before_avail"`
	AfterAvail  uint64    `json:"after_avail"`
	BeforeLoad  uint32    `json:"before_load"`
	AfterLoad   uint32    `json:"after_load"`
	CommitPct   uint32    `json:"commit_pct"`
	Freed       int64     `json:"freed"`
	Trimmed     int       `json:"trimmed"`
	Skipped     int       `json:"skipped"`
	Verdict     string    `json:"verdict"`
	Retained    int64     `json:"retained"`
	ReboundPct  uint32    `json:"rebound_pct"`
	ExtraFaultB uint64    `json:"extra_fault_bytes"`
}

// HistorySummary aggregates optimization runs for a single local calendar day.
type HistorySummary struct {
	Runs      int
	Useful    int
	Rebounded int
	Harmful   int
	Retained  int64
}

func newHistoryEntry(at time.Time, res OptimizeResult, a EffectAssessment) HistoryEntry {
	return HistoryEntry{
		At:          at,
		Trigger:     res.Trigger.String(),
		Tier:        res.Tier.String(),
		Kernel:      res.Kernel.String(),
		BeforeAvail: res.Before.AvailBytes,
		AfterAvail:  res.After.AvailBytes,
		BeforeLoad:  res.Before.LoadPct,
		AfterLoad:   res.After.LoadPct,
		CommitPct:   res.Before.CommitPct,
		Freed:       res.FreedBytes,
		Trimmed:     res.TrimmedProcs,
		Skipped:     res.SkippedProcs,
		Verdict:     a.Verdict.String(),
		Retained:    a.RetainedBytes,
		ReboundPct:  a.ReboundPct,
		ExtraFaultB: a.ExtraHardFaultBytes,
	}
}

// HistoryPath returns history.jsonl placed beside cfgPath.
func HistoryPath(cfgPath string) string {
	return filepath.Join(filepath.Dir(cfgPath), historyFileName)
}

func normalizeHistoryCap(maxEntries int) int {
	if maxEntries < 1 {
		return DefaultConfig().HistoryMaxEntries
	}
	return maxEntries
}

// AppendHistory appends one JSONL record and atomically compacts when line count exceeds 1.25x maxEntries.
func AppendHistory(path string, e HistoryEntry, maxEntries int) error {
	capN := normalizeHistoryCap(maxEntries)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(line); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	rawLines, err := readNonEmptyLines(path)
	if err != nil {
		return err
	}
	compactThreshold := (capN * historyCompactNum) / historyCompactDen
	if len(rawLines) > compactThreshold {
		kept := rawLines[len(rawLines)-capN:]
		var buf strings.Builder
		for _, l := range kept {
			buf.WriteString(l)
			buf.WriteByte('\n')
		}
		return writeFileAtomic(path, []byte(buf.String()))
	}
	return nil
}

// LoadHistory reads up to the most recent maxEntries valid records, skipping malformed lines.
// Missing files return an empty slice with nil error.
func LoadHistory(path string, maxEntries int) ([]HistoryEntry, error) {
	capN := normalizeHistoryCap(maxEntries)
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []HistoryEntry{}, nil
		}
		return nil, err
	}
	defer f.Close()

	entries := make([]HistoryEntry, 0)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		var e HistoryEntry
		if err := json.Unmarshal([]byte(text), &e); err != nil {
			continue
		}
		entries = append(entries, e)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(entries) > capN {
		entries = entries[len(entries)-capN:]
	}
	return entries, nil
}

// SummarizeDay aggregates entries falling on the same local calendar day as now.
func SummarizeDay(entries []HistoryEntry, now time.Time) HistorySummary {
	loc := now.Location()
	y, m, d := now.Date()
	var s HistorySummary
	for _, e := range entries {
		ey, em, ed := e.At.In(loc).Date()
		if ey != y || em != m || ed != d {
			continue
		}
		s.Runs++
		s.Retained += e.Retained
		switch e.Verdict {
		case EffectUseful.String():
			s.Useful++
		case EffectRebounded.String():
			s.Rebounded++
		case EffectHarmful.String():
			s.Harmful++
		}
	}
	return s
}

func readNonEmptyLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		text := strings.TrimSpace(scanner.Text())
		if text != "" {
			lines = append(lines, text)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}
