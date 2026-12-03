package ai

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestInferenceTrackerFIFOAndCancellation(t *testing.T) {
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

	ctx1, releaseFirst, err := tracker.Acquire(context.Background(), "req-1", "Санёк", "HOME-PC", "qwen3.5:9b")
	if err != nil {
		t.Fatalf("Acquire 1 failed: %v", err)
	}
	st := tracker.Status()
	if !st.Busy || st.ActiveUser != "Санёк" || st.RequestID != "req-1" {
		t.Fatalf("unexpected active status: %+v", st)
	}

	secondAcquired := make(chan func(), 1)
	go func() {
		_, rel, err := tracker.Acquire(context.Background(), "req-2", "Семён", "Laptop-2", "qwen3.5:9b")
		if err == nil {
			secondAcquired <- rel
		}
	}()

	thirdErr := make(chan error, 1)
	go func() {
		_, _, err := tracker.Acquire(context.Background(), "req-3", "Гость", "Phone", "qwen3.5:9b")
		thirdErr <- err
	}()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if tracker.Status().QueueLength == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Cancel req-3 while it is queued
	if !tracker.Cancel("req-3") {
		t.Fatal("expected Cancel(req-3) to return true")
	}
	if err := <-thirdErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled for req-3, got %v", err)
	}

	// Cancel active req-1 and verify ctx1 is cancelled immediately
	if !tracker.Cancel("req-1") {
		t.Fatal("expected Cancel(req-1) to return true")
	}
	select {
	case <-ctx1.Done():
	case <-time.After(300 * time.Millisecond):
		t.Fatal("expected ctx1 to cancel immediately")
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
