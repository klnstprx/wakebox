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

func TestQueue_PushWithAck_ClosesOnDelivery(t *testing.T) {
	q := New()
	cmd := Command{Target: "AA:BB:CC:DD:EE:FF"}

	ack, queued := q.PushWithAck("device-1", cmd)
	if !queued {
		t.Fatalf("PushWithAck queued = false, want true")
	}

	// Before delivery the ack must still be open.
	select {
	case <-ack:
		t.Fatal("ack closed before any Wait dequeued the command")
	default:
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := q.Wait(ctx, "device-1")
	if err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}
	if got != cmd {
		t.Errorf("Wait returned %+v, want %+v", got, cmd)
	}

	// Wait must have closed the ack as it dequeued.
	select {
	case <-ack:
	case <-time.After(time.Second):
		t.Fatal("ack not closed after Wait dequeued the command")
	}
}

func TestQueue_PushWithAck_BufferFull(t *testing.T) {
	q := New()

	// Fill the per-device buffer; every one of these must queue.
	for i := range perDeviceBuffer {
		if _, queued := q.PushWithAck("device-full", Command{Target: "AA"}); !queued {
			t.Fatalf("push %d/%d: queued = false, want true", i+1, perDeviceBuffer)
		}
	}

	// The next push has nowhere to go: (nil, false).
	ack, queued := q.PushWithAck("device-full", Command{Target: "BB"})
	if queued {
		t.Fatalf("push over capacity: queued = true, want false")
	}
	if ack != nil {
		t.Errorf("push over capacity: ack = %v, want nil", ack)
	}
}

func TestQueue_Push_AckLessDeliversWithoutPanic(t *testing.T) {
	// Push discards its ack; Wait must still close that throwaway channel
	// without panicking (close of an unreferenced channel is fine) and deliver
	// the command. This guards the Push-in-terms-of-PushWithAck wiring.
	q := New()
	cmd := Command{Target: "CC:CC:CC:CC:CC:CC"}

	if !q.Push("device-1", cmd) {
		t.Fatalf("Push returned false, want true")
	}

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

func TestQueue_DiscardsStaleCommand(t *testing.T) {
	// A command queued while the device was offline (older than ttl) must be
	// skipped, and the first fresh command returned instead. Uses an injected
	// clock so the test doesn't sleep.
	q := New()
	base := time.Unix(1_700_000_000, 0)
	q.ttl = 5 * time.Second
	q.now = func() time.Time { return base }

	if _, queued := q.PushWithAck("d", Command{Target: "STALE"}); !queued {
		t.Fatal("push stale: queued=false")
	}

	// Clock jumps past the TTL, then a fresh command arrives.
	q.now = func() time.Time { return base.Add(6 * time.Second) }
	fresh := Command{Target: "FRESH"}
	if _, queued := q.PushWithAck("d", fresh); !queued {
		t.Fatal("push fresh: queued=false")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := q.Wait(ctx, "d")
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if got != fresh {
		t.Errorf("Wait returned %+v, want %+v (stale command should be discarded)", got, fresh)
	}
}

func TestQueue_AllStaleDrainThenTimeout(t *testing.T) {
	// When every buffered command is stale (the offline backlog), Wait drains
	// them all and then blocks — no stale wake is delivered. This is the first
	// poll after a reconnect flushing the backlog.
	q := New()
	base := time.Unix(1_700_000_000, 0)
	q.ttl = 5 * time.Second
	q.now = func() time.Time { return base }

	for range 3 {
		if _, queued := q.PushWithAck("d", Command{Target: "OLD"}); !queued {
			t.Fatal("push old: queued=false")
		}
	}

	// Clock jumps a minute: all three are stale.
	q.now = func() time.Time { return base.Add(time.Minute) }

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := q.Wait(ctx, "d"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait err=%v, want DeadlineExceeded (all commands stale)", err)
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
