package queue

import (
	"context"
	"sync"
)

const perDeviceBuffer = 16

type Command struct {
	Target string // MAC of the target device
}

// delivery couples a queued command with an ack channel that Wait closes the
// moment it dequeues the command. The wake handler selects on that channel to
// learn whether a connected device actually picked the command up (so it can
// answer 200 "delivered") versus the command sitting in the buffer with no
// poller (202 "queued — likely offline").
type delivery struct {
	cmd Command
	ack chan struct{}
}

type Queue struct {
	mu       sync.Mutex
	channels map[string]chan delivery
}

func New() *Queue {
	return &Queue{channels: make(map[string]chan delivery)}
}

func (q *Queue) chanFor(deviceID string) chan delivery {
	q.mu.Lock()
	defer q.mu.Unlock()
	ch, ok := q.channels[deviceID]
	if !ok {
		ch = make(chan delivery, perDeviceBuffer)
		q.channels[deviceID] = ch
	}
	return ch
}

// PushWithAck enqueues cmd for deviceID and returns an ack channel that is
// closed once a poller dequeues the command via Wait. The send is non-blocking:
// if the per-device buffer is full the command is dropped and (nil, false) is
// returned — blocking the caller would tie up an HTTP handler goroutine
// indefinitely whenever the target device is offline.
func (q *Queue) PushWithAck(deviceID string, cmd Command) (ack <-chan struct{}, queued bool) {
	d := delivery{cmd: cmd, ack: make(chan struct{})}
	select {
	case q.chanFor(deviceID) <- d:
		return d.ack, true
	default:
		return nil, false
	}
}

// Push enqueues cmd for deviceID, discarding the delivery ack. It's the
// fire-and-forget form retained for callers that don't care whether a device
// picked the command up. Returns false when the per-device buffer is full.
func (q *Queue) Push(deviceID string, cmd Command) bool {
	_, queued := q.PushWithAck(deviceID, cmd)
	return queued
}

func (q *Queue) Wait(ctx context.Context, deviceID string) (Command, error) {
	ch := q.chanFor(deviceID)
	select {
	case d := <-ch:
		// Signal delivery before returning: a wake handler blocked on the ack
		// can answer 200 as soon as the device has the command in hand. Closing
		// (rather than sending) means an ack-less Push'd delivery is harmless —
		// nobody is listening, and a closed channel never blocks Wait.
		close(d.ack)
		return d.cmd, nil
	case <-ctx.Done():
		return Command{}, ctx.Err()
	}
}
