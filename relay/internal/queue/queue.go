package queue

import (
	"context"
	"sync"
	"time"
)

const perDeviceBuffer = 16

// commandTTL bounds how long a queued wake stays deliverable. A wake is a "now"
// action: if the device doesn't dequeue it within this window the box was
// offline/unreachable, so Wait discards it rather than firing a stale wake on
// the device's next reconnect. Comfortably exceeds the sub-second gap between a
// live device's back-to-back long-polls, so genuine delivery is never dropped.
const commandTTL = 5 * time.Second

type Command struct {
	Target string // MAC of the target device
}

// delivery couples a queued command with an ack channel that Wait closes the
// moment it dequeues the command. The wake handler selects on that channel to
// learn whether a connected device actually picked the command up (so it can
// answer 200 "delivered") versus the command sitting in the buffer with no
// poller (202 "queued — likely offline").
type delivery struct {
	cmd        Command
	ack        chan struct{}
	enqueuedAt time.Time
}

type Queue struct {
	mu       sync.Mutex
	channels map[string]chan delivery
	// ttl/now are set once in New() and only overridden by tests before use, so
	// they're read without the mutex.
	ttl time.Duration
	now func() time.Time
}

func New() *Queue {
	return &Queue{
		channels: make(map[string]chan delivery),
		ttl:      commandTTL,
		now:      time.Now,
	}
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
	d := delivery{cmd: cmd, ack: make(chan struct{}), enqueuedAt: q.now()}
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
	for {
		select {
		case d := <-ch:
			// Signal delivery before returning: a wake handler blocked on the ack
			// can answer 200 as soon as the device has the command in hand. Closing
			// (rather than sending) means an ack-less Push'd delivery is harmless —
			// nobody is listening, and a closed channel never blocks Wait.
			close(d.ack)
			// Enforce the TTL: a command older than ttl was queued while the device
			// was offline and is stale, so skip it instead of firing a wake the user
			// triggered long ago. Looping (not returning) means the first poll after
			// a reconnect drains the whole stale backlog in one call, so it doesn't
			// block fresh wakes and old wakes never fire.
			if q.now().Sub(d.enqueuedAt) > q.ttl {
				continue
			}
			return d.cmd, nil
		case <-ctx.Done():
			return Command{}, ctx.Err()
		}
	}
}
