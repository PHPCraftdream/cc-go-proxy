package rt

import (
	"bufio"
	"sync"
	"time"
)

// StreamPingEvery is how long a stream may stay silent before it gets a ping
// event; the Anthropic API sends one about every 15 s. The backend of a long
// answer (a /compact of a huge conversation) is silent for minutes, and a
// client that sees nothing for that long gives up and asks again.
var StreamPingEvery = 15 * time.Second

// StreamWriter writes the events of one stream to its client. The translator
// writes from the goroutine that reads the backend, KeepAlive from another;
// one lock orders both, so an event is never torn by a ping.
type StreamWriter struct {
	mu      sync.Mutex
	w       *bufio.Writer
	started bool      // an event went out: the stream exists for the client
	done    bool      // message_stop or error went out: nothing follows
	last    time.Time // the last write
}

func NewStreamWriter(w *bufio.Writer) *StreamWriter { return &StreamWriter{w: w} }

// Event writes one event and flushes it. An error means the client is gone.
func (s *StreamWriter) Event(event string, data any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(event, data)
}

func (s *StreamWriter) write(event string, data any) error {
	if err := WriteSSEEvent(s.w, event, data); err != nil {
		return err
	}
	if err := s.w.Flush(); err != nil {
		return err
	}
	s.started, s.last = true, time.Now()
	if event == "message_stop" || event == "error" {
		s.done = true
	}
	return nil
}

// ping writes a ping when the stream is under way and has been silent for
// every; wait is how long to look again. A failed write calls gone once.
func (s *StreamWriter) ping(every time.Duration, gone func()) (wait time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started || s.done {
		return every
	}
	if idle := time.Since(s.last); idle < every {
		return every - idle
	}
	if err := s.write("ping", map[string]any{"type": "ping"}); err != nil {
		gone()
		s.done = true
	}
	return every
}

// KeepAlive sends a ping each time the stream has been silent for every, from
// the first event on until stop (which waits for the goroutine, so nothing is
// written after it returns). Before the first event there is no stream yet and
// nothing is sent. gone is called when a ping cannot be written.
func (s *StreamWriter) KeepAlive(every time.Duration, gone func()) (stop func()) {
	if every <= 0 {
		return func() {}
	}
	quit, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		timer := time.NewTimer(every)
		defer timer.Stop()
		for {
			select {
			case <-quit:
				return
			case <-timer.C:
				timer.Reset(s.ping(every, gone))
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(quit)
			<-finished
		})
	}
}
