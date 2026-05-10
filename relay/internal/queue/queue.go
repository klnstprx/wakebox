package queue

import (
	"context"
	"sync"
)

const perDeviceBuffer = 16

type Command struct {
	Target string // MAC of the target device
}

type Queue struct {
	mu       sync.Mutex
	channels map[string]chan Command
}

func New() *Queue {
	return &Queue{channels: make(map[string]chan Command)}
}

func (q *Queue) chanFor(deviceID string) chan Command {
	q.mu.Lock()
	defer q.mu.Unlock()
	ch, ok := q.channels[deviceID]
	if !ok {
		ch = make(chan Command, perDeviceBuffer)
		q.channels[deviceID] = ch
	}
	return ch
}

func (q *Queue) Push(deviceID string, cmd Command) {
	q.chanFor(deviceID) <- cmd
}

func (q *Queue) Wait(ctx context.Context, deviceID string) (Command, error) {
	ch := q.chanFor(deviceID)
	select {
	case cmd := <-ch:
		return cmd, nil
	case <-ctx.Done():
		return Command{}, ctx.Err()
	}
}
