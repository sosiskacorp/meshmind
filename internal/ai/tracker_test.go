package ai

import (
	"sync"
	"testing"
	"time"
)

func TestInferenceTrackerFIFOAndUserTracking(t *testing.T) {
	var mu sync.Mutex
	var events []ModelStatus

	tracker := NewInferenceTracker(func(st ModelStatus) {
		mu.Lock()
		events = append(events, st)
		mu.Unlock()
	})

	if st := tracker.Status(); st.Busy || st.QueueLength != 0 {
		t.Fatalf("expected initial idle status, got %+v", st)
	}

	releaseFirst := tracker.Acquire("Санёк", "HOME-PC", "qwen3.5:9b")
	st := tracker.Status()
	if !st.Busy || st.ActiveUser != "Санёк" || st.Model != "qwen3.5:9b" {
		t.Fatalf("unexpected active status: %+v", st)
	}

	secondAcquired := make(chan func(), 1)
	go func() {
		rel := tracker.Acquire("Семён", "Laptop-2", "qwen3.5:9b")
		secondAcquired <- rel
	}()

	// Wait briefly until Semyon is queued
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if tracker.Status().QueueLength == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	queued := tracker.Status()
	if queued.QueueLength != 1 || len(queued.QueueUsers) != 1 || queued.QueueUsers[0] != "Семён" {
		t.Fatalf("expected Semyon in queue, got %+v", queued)
	}

	select {
	case <-secondAcquired:
		t.Fatal("second caller acquired lock before first released")
	default:
	}

	releaseFirst()

	rel2 := <-secondAcquired
	st2 := tracker.Status()
	if !st2.Busy || st2.ActiveUser != "Семён" || st2.QueueLength != 0 {
		t.Fatalf("expected Semyon to become active, got %+v", st2)
	}

	rel2()
	final := tracker.Status()
	if final.Busy || final.ActiveUser != "" || final.QueueLength != 0 {
		t.Fatalf("expected final idle state, got %+v", final)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) < 4 {
		t.Fatalf("expected >=4 status change callbacks, got %d", len(events))
	}
}
