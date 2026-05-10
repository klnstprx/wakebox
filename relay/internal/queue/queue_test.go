package queue

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestQueue_PushThenWait(t *testing.T) {
	q := New()
	cmd := Command{Target: "AA:BB:CC:DD:EE:FF"}

	q.Push("device-1", cmd)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := q.Wait(ctx, "device-1")
	if err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}
	if got != cmd {
		t.Errorf("Wait returned %+v, want %+v", got, cmd)
	}
}

func TestQueue_MultipleDevicesIsolated(t *testing.T) {
	q := New()
	cmdA := Command{Target: "AA:AA:AA:AA:AA:AA"}

	q.Push("device-A", cmdA)

	// device-B should not see device-A's command — Wait should time out.
	ctxB, cancelB := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancelB()
	_, errB := q.Wait(ctxB, "device-B")
	if !errors.Is(errB, context.DeadlineExceeded) {
		t.Fatalf("Wait(device-B) err=%v, want DeadlineExceeded", errB)
	}

	// device-A's command should still be available.
	ctxA, cancelA := context.WithTimeout(context.Background(), time.Second)
	defer cancelA()
	gotA, errA := q.Wait(ctxA, "device-A")
	if errA != nil {
		t.Fatalf("Wait(device-A) err=%v", errA)
	}
	if gotA != cmdA {
		t.Errorf("device-A got %+v, want %+v", gotA, cmdA)
	}
}

func TestQueue_ContextCancellation(t *testing.T) {
	q := New()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan error, 1)
	go func() {
		_, err := q.Wait(ctx, "device-1")
		done <- err
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Wait returned err=%v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Wait did not return after ctx cancellation")
	}
}
