package main

type optimizeRequest struct {
	Tier          CleanupTier
	Trigger       TriggerSource
	ShowToast     bool
	ForegroundPID uint32
}

type optimizeQueue struct {
	busy    bool
	pending *optimizeRequest
}

// StartOrQueue starts req immediately when idle. While busy, automatic requests are dropped
// and manual requests are queued (latest manual wins) to run immediately after the active run.
func (q *optimizeQueue) StartOrQueue(req optimizeRequest) bool {
	if !q.busy {
		q.busy = true
		return true
	}
	if req.Trigger == TriggerAuto {
		return false
	}
	copied := req
	q.pending = &copied
	return false
}

// FinishCurrent completes the active optimization and returns the next queued request, if any.
func (q *optimizeQueue) FinishCurrent() *optimizeRequest {
	if q.pending != nil {
		next := q.pending
		q.pending = nil
		q.busy = true
		return next
	}
	q.busy = false
	return nil
}
