package main

import "testing"

func TestOptimizeQueueStartsWhenIdleAndQueuesManualWhileBusy(t *testing.T) {
	var q optimizeQueue

	if !q.StartOrQueue(optimizeRequest{Tier: TierLight, Trigger: TriggerAuto}) {
		t.Fatalf("expected idle queue to start auto request immediately")
	}

	manual := optimizeRequest{
		Tier:          TierAggressive,
		Trigger:       TriggerManual,
		ShowToast:     true,
		ForegroundPID: 42,
	}
	if q.StartOrQueue(manual) {
		t.Fatalf("expected manual request while busy to be queued, not started concurrently")
	}

	next := q.FinishCurrent()
	if next == nil {
		t.Fatalf("expected queued manual request on FinishCurrent, got nil")
	}
	if *next != manual {
		t.Fatalf("next = %+v, want %+v", *next, manual)
	}

	if again := q.FinishCurrent(); again != nil {
		t.Fatalf("expected nil after queued request finishes, got %+v", *again)
	}
}

func TestOptimizeQueueDropsAutoWhenBusyAndCoalescesManual(t *testing.T) {
	var q optimizeQueue

	if !q.StartOrQueue(optimizeRequest{Tier: TierLight, Trigger: TriggerAuto}) {
		t.Fatalf("expected first request to start")
	}
	if q.StartOrQueue(optimizeRequest{Tier: TierBalanced, Trigger: TriggerAuto}) {
		t.Fatalf("expected second auto request while busy not to start")
	}
	if next := q.FinishCurrent(); next != nil {
		t.Fatalf("expected auto request while busy to be dropped, got %+v", *next)
	}

	// Auto arriving after a queued manual request must not overwrite the manual request.
	if !q.StartOrQueue(optimizeRequest{Tier: TierLight, Trigger: TriggerAuto}) {
		t.Fatalf("expected queue to be idle and start")
	}
	q.StartOrQueue(optimizeRequest{Tier: TierBalanced, Trigger: TriggerManual, ShowToast: true})
	q.StartOrQueue(optimizeRequest{Tier: TierLight, Trigger: TriggerAuto})
	q.StartOrQueue(optimizeRequest{Tier: TierAggressive, Trigger: TriggerManual, ShowToast: true, ForegroundPID: 7})

	next := q.FinishCurrent()
	if next == nil || next.Trigger != TriggerManual || next.Tier != TierAggressive || !next.ShowToast || next.ForegroundPID != 7 {
		t.Fatalf("next = %+v, want manual aggressive ShowToast=true fg=7", next)
	}
}
