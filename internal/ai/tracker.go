package ai

import (
	"context"
	"sync"
	"time"
)

// ModelStatus describes whether the local Ollama GPU is currently busy, who is using it, and who is queued.
type ModelStatus struct {
	Busy        bool       `json:"busy"`
	RequestID   string     `json:"requestId,omitempty"`
	Model       string     `json:"model,omitempty"`
	ActiveUser  string     `json:"activeUser,omitempty"`
	SourceNode  string     `json:"sourceNode,omitempty"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	QueueLength int        `json:"queueLength"`
	QueueUsers  []string   `json:"queueUsers,omitempty"`
}

type queueEntry struct {
	requestID string
	user      string
	ch        chan struct{}
	cancelled bool
}

// InferenceTracker serializes local GPU inference requests in FIFO order, supports live cancellation,
// and broadcasts real-time status changes.
type InferenceTracker struct {
	mu              sync.Mutex
	activeRequestID string
	activeCancel    context.CancelFunc
	busy            bool
	model           string
	activeUser      string
	sourceNode      string
	startedAt       *time.Time
	queue           []*queueEntry
	onChange        func(ModelStatus)
}

func NewInferenceTracker(onChange func(ModelStatus)) *InferenceTracker {
	return &InferenceTracker{onChange: onChange}
}

// Status returns a consistent snapshot of the current model execution & queue state.
func (t *InferenceTracker) Status() ModelStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.snapshotLocked()
}

// Acquire waits in FIFO order until it is the caller's turn on the GPU, returning a cancellable context
// and a release function that must be called when inference finishes.
func (t *InferenceTracker) Acquire(
	parentCtx context.Context,
	requestID string,
	user string,
	sourceNode string,
	model string,
) (context.Context, func(), error) {
	if user == "" {
		user = "Участник"
	}
	if requestID == "" {
		requestID = time.Now().Format("150405.000000")
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}

	t.mu.Lock()
	if !t.busy && len(t.queue) == 0 {
		reqCtx, cancel := context.WithCancel(parentCtx)
		t.activateLocked(requestID, user, sourceNode, model, cancel)
		snap := t.snapshotLocked()
		t.mu.Unlock()
		t.emit(snap)
		return reqCtx, t.makeReleaser(requestID, cancel), nil
	}

	entry := &queueEntry{
		requestID: requestID,
		user:      user,
		ch:        make(chan struct{}),
	}
	t.queue = append(t.queue, entry)
	snap := t.snapshotLocked()
	t.mu.Unlock()
	t.emit(snap)

	select {
	case <-entry.ch:
		t.mu.Lock()
		if entry.cancelled {
			t.mu.Unlock()
			return nil, func() {}, context.Canceled
		}
		reqCtx, cancel := context.WithCancel(parentCtx)
		t.activateLocked(requestID, user, sourceNode, model, cancel)
		snap = t.snapshotLocked()
		t.mu.Unlock()
		t.emit(snap)
		return reqCtx, t.makeReleaser(requestID, cancel), nil

	case <-parentCtx.Done():
		t.removeQueued(requestID)
		return nil, func() {}, parentCtx.Err()
	}
}

// Cancel immediately cancels either the specified active/queued request, or the currently active request if requestID is empty.
func (t *InferenceTracker) Cancel(requestID string) bool {
	t.mu.Lock()
	if t.busy && (requestID == "" || t.activeRequestID == requestID) {
		cancel := t.activeCancel
		t.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return true
	}

	for i, q := range t.queue {
		if q.requestID == requestID {
			q.cancelled = true
			t.queue = append(t.queue[:i], t.queue[i+1:]...)
			close(q.ch)
			snap := t.snapshotLocked()
			t.mu.Unlock()
			t.emit(snap)
			return true
		}
	}
	t.mu.Unlock()
	return false
}

func (t *InferenceTracker) removeQueued(requestID string) {
	t.mu.Lock()
	removed := false
	for i, q := range t.queue {
		if q.requestID == requestID {
			q.cancelled = true
			t.queue = append(t.queue[:i], t.queue[i+1:]...)
			removed = true
			break
		}
	}
	var snap ModelStatus
	if removed {
		snap = t.snapshotLocked()
	}
	t.mu.Unlock()
	if removed {
		t.emit(snap)
	}
}

func (t *InferenceTracker) makeReleaser(requestID string, cancel context.CancelFunc) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			if cancel != nil {
				cancel()
			}
			t.mu.Lock()
			if t.activeRequestID == requestID {
				t.busy = false
				t.activeRequestID = ""
				t.activeCancel = nil
				t.model = ""
				t.activeUser = ""
				t.sourceNode = ""
				t.startedAt = nil
			}

			for len(t.queue) > 0 {
				next := t.queue[0]
				t.queue = t.queue[1:]
				if !next.cancelled {
					close(next.ch)
					break
				}
			}
			snap := t.snapshotLocked()
			t.mu.Unlock()
			t.emit(snap)
		})
	}
}

func (t *InferenceTracker) activateLocked(requestID, user, sourceNode, model string, cancel context.CancelFunc) {
	now := time.Now()
	t.busy = true
	t.activeRequestID = requestID
	t.activeCancel = cancel
	t.activeUser = user
	t.sourceNode = sourceNode
	t.model = model
	t.startedAt = &now
}

func (t *InferenceTracker) snapshotLocked() ModelStatus {
	var qUsers []string
	if len(t.queue) > 0 {
		qUsers = make([]string, len(t.queue))
		for i, q := range t.queue {
			qUsers[i] = q.user
		}
	}
	return ModelStatus{
		Busy:        t.busy,
		RequestID:   t.activeRequestID,
		Model:       t.model,
		ActiveUser:  t.activeUser,
		SourceNode:  t.sourceNode,
		StartedAt:   t.startedAt,
		QueueLength: len(t.queue),
		QueueUsers:  qUsers,
	}
}

func (t *InferenceTracker) emit(st ModelStatus) {
	if t.onChange != nil {
		t.onChange(st)
	}
}
