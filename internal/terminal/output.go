package terminal

import (
	"sync"
	"time"
)

const (
	// outputFlushDelay is how long PTY output is gathered before it is sent to the UI.
	// A PTY read often returns a single line, so a noisy command (a build, `seq`, logs)
	// would otherwise produce one UI event per line: over a million events for 15 MB.
	outputFlushDelay = 8 * time.Millisecond
	// outputFlushBytes sends a batch at once, without waiting for the delay.
	outputFlushBytes = 64 * 1024
	// outputMaxPending makes the PTY reader wait until the batch has been sent,
	// so a stalled UI cannot make the backlog grow without bound.
	outputMaxPending = 1 << 20
)

// outputBatcher gathers PTY output into larger chunks and hands them to send
// from a single goroutine, in order.
type outputBatcher struct {
	mu      sync.Mutex
	cond    *sync.Cond
	pending []byte
	closed  bool
	wake    chan struct{}
	done    chan struct{}
	send    func(string)
}

func newOutputBatcher(send func(string)) *outputBatcher {
	b := &outputBatcher{
		wake: make(chan struct{}, 1),
		done: make(chan struct{}),
		send: send,
	}
	b.cond = sync.NewCond(&b.mu)
	go b.run()
	return b
}

// write queues complete UTF-8 text; it blocks while the queue is full.
func (b *outputBatcher) write(p []byte) {
	if len(p) == 0 {
		return
	}
	b.mu.Lock()
	for len(b.pending) >= outputMaxPending && !b.closed {
		b.cond.Wait()
	}
	b.pending = append(b.pending, p...)
	b.mu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// close sends what is left and waits until it has been handed to send.
func (b *outputBatcher) close() {
	b.mu.Lock()
	b.closed = true
	b.cond.Broadcast()
	b.mu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default:
	}
	<-b.done
}

func (b *outputBatcher) run() {
	defer close(b.done)
	for range b.wake {
		b.mu.Lock()
		full, closed := len(b.pending) >= outputFlushBytes, b.closed
		b.mu.Unlock()
		if !full && !closed {
			time.Sleep(outputFlushDelay)
		}
		b.mu.Lock()
		chunk := b.pending
		b.pending = nil
		closed = b.closed
		b.cond.Broadcast()
		b.mu.Unlock()
		if len(chunk) > 0 {
			b.send(string(chunk))
		}
		if closed {
			return
		}
	}
}
