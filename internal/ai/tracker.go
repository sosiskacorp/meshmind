package ai

import (
	"sync"
	"time"
)

// ModelStatus describes whether the local Ollama GPU is currently busy, who is using it, and who is queued.
type ModelStatus struct {
	Busy        bool       `json:"busy"`
	Model       string     `json:"model,omitempty"`
	ActiveUser  string     `json:"activeUser,omitempty"`
	SourceNode  string     `json:"sourceNode,omitempty"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	QueueLength int        `json:"queueLength"`
	QueueUsers  []string   `json:"queueUsers,omitempty"`
}

type queueEntry struct {
	id   uint64
	user string
	ch   chan struct{}
}

// InferenceTracker serializes local GPU inference requests in FIFO order and broadcasts live status changes.
type InferenceTracker struct {
	mu          sync.Mutex
	nextID      uint64
	busy        bool
	model       string
	activeUser  string
	sourceNode  string
	startedAt   *time.Time
	queue       []queueEntry
	onChange    func(ModelStatus)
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

// Acquire blocks until it is the caller's turn on the GPU (FIFO), marks the model busy,
// and returns a release function that must be called when inference finishes.
func (t *InferenceTracker) Acquire(user, sourceNode, model string) func() {
	if user == "" {
		user = "Участник"
	}

	t.mu.Lock()
	if !t.busy && len(t.queue) == 0 {
		t.activateLocked(user, sourceNode, model)
		snap := t.snapshotLocked()
		t.mu.Unlock()
		t.emit(snap)
		return t.makeReleaser()
	}

	t.nextID++
	entry := queueEntry{
		id:   t.nextID,
		user: user,
		ch:   make(chan struct{}),
	}
	t.queue = append(t.queue, entry)
	snap := t.snapshotLocked()
	t.mu.Unlock()
	t.emit(snap)

	// Wait for FIFO turn
	<-entry.ch

	t.mu.Lock()
	t.activateLocked(user, sourceNode, model)
	snap = t.snapshotLocked()
	t.mu.Unlock()
	t.emit(snap)

	return t.makeReleaser()
}

func (t *InferenceTracker) makeReleaser() func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			t.mu.Lock()
			t.busy = false
			t.model = ""
			t.activeUser = ""
			t.sourceNode = ""
			t.startedAt = nil

			if len(t.queue) > 0 {
				next := t.queue[0]
				t.queue = t.queue[1:]
				close(next.ch)
			}
			snap := t.snapshotLocked()
			t.mu.Unlock()
			t.emit(snap)
		})
	}
}

func (t *InferenceTracker) activateLocked(user, sourceNode, model string) {
	now := time.Now()
	t.busy = true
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
