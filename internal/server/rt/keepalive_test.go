package rt

import (
	"bufio"
	"bytes"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// lockedBuf is a buffer both the events and the pings may write to.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("client gone") }

func newWriter(out *lockedBuf) *StreamWriter { return NewStreamWriter(bufio.NewWriter(out)) }

// age makes the last write long ago, so the next look finds the stream silent.
func age(s *StreamWriter) {
	s.mu.Lock()
	s.last = time.Now().Add(-time.Hour)
	s.mu.Unlock()
}

func TestNoPingBeforeTheFirstEvent(t *testing.T) {
	var out lockedBuf
	s := newWriter(&out)
	if wait := s.ping(time.Second, func() { t.Error("gone called") }); wait != time.Second {
		t.Errorf("wait %s, want the whole interval", wait)
	}
	if out.String() != "" {
		t.Errorf("a ping before the stream began: %q", out.String())
	}
}

func TestPingWhenTheStreamHasBeenSilent(t *testing.T) {
	var out lockedBuf
	s := newWriter(&out)
	if err := s.Event("message_start", map[string]any{"type": "message_start"}); err != nil {
		t.Fatal(err)
	}
	// Just written: not silent, and the wait is what is left of the interval.
	if wait := s.ping(time.Hour, func() { t.Error("gone called") }); wait <= 0 || wait > time.Hour {
		t.Errorf("wait %s after a fresh event", wait)
	}
	if strings.Contains(out.String(), "ping") {
		t.Fatalf("a ping right after an event: %q", out.String())
	}
	age(s)
	if wait := s.ping(time.Hour, func() { t.Error("gone called") }); wait != time.Hour {
		t.Errorf("wait %s after a ping, want the whole interval", wait)
	}
	want := "event: message_start\ndata: {\"type\":\"message_start\"}\n\nevent: ping\ndata: {\"type\":\"ping\"}\n\n"
	if out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

func TestNoPingAfterTheStreamEnded(t *testing.T) {
	for _, last := range []string{"message_stop", "error"} {
		var out lockedBuf
		s := newWriter(&out)
		_ = s.Event("message_start", map[string]any{})
		_ = s.Event(last, map[string]any{})
		age(s)
		s.ping(time.Second, func() { t.Error("gone called") })
		if strings.Contains(out.String(), "ping") {
			t.Errorf("a ping after %s: %q", last, out.String())
		}
	}
}

func TestFailedPingTellsTheClientIsGoneOnce(t *testing.T) {
	s := NewStreamWriter(bufio.NewWriterSize(failingWriter{}, 16))
	s.mu.Lock()
	s.started, s.last = true, time.Now().Add(-time.Hour)
	s.mu.Unlock()
	var gone atomic.Int32
	s.ping(time.Second, func() { gone.Add(1) })
	age(s)
	s.ping(time.Second, func() { gone.Add(1) })
	if gone.Load() != 1 {
		t.Errorf("gone called %d times, want once", gone.Load())
	}
}

// The goroutine: pings come while the stream is silent, none before its first
// event, and none after stop returns.
func TestKeepAlivePingsUntilStopped(t *testing.T) {
	var out lockedBuf
	s := newWriter(&out)
	stop := s.KeepAlive(5*time.Millisecond, func() { t.Error("gone called") })
	time.Sleep(60 * time.Millisecond)
	if out.String() != "" {
		t.Fatalf("pings before the first event: %q", out.String())
	}
	_ = s.Event("message_start", map[string]any{"type": "message_start"})
	deadline := time.Now().Add(10 * time.Second)
	for strings.Count(out.String(), "event: ping") < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	stop() // twice is fine
	got := out.String()
	if n := strings.Count(got, "event: ping"); n < 2 {
		t.Fatalf("%d pings in a silent stream: %q", n, got)
	}
	time.Sleep(40 * time.Millisecond)
	if out.String() != got {
		t.Errorf("written after stop: %q", strings.TrimPrefix(out.String(), got))
	}
}

func TestKeepAliveWithoutAnIntervalDoesNothing(t *testing.T) {
	var out lockedBuf
	s := newWriter(&out)
	stop := s.KeepAlive(0, func() {})
	_ = s.Event("message_start", map[string]any{})
	time.Sleep(20 * time.Millisecond)
	stop()
	if strings.Contains(out.String(), "ping") {
		t.Errorf("pings with no interval: %q", out.String())
	}
}

// Events and pings come from two goroutines: no event is torn by a ping (run
// under the race detector it also checks the lock).
func TestEventsAndPingsDoNotTearEachOther(t *testing.T) {
	var out lockedBuf
	s := newWriter(&out)
	_ = s.Event("message_start", map[string]any{"type": "message_start"})
	stop := s.KeepAlive(time.Millisecond, func() { t.Error("gone called") })
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_ = s.Event("content_block_delta", map[string]any{"type": "content_block_delta", "i": i})
			if i%20 == 0 {
				time.Sleep(3 * time.Millisecond) // let a ping in
			}
		}
	}()
	wg.Wait()
	stop()
	for _, ev := range strings.Split(strings.TrimSuffix(out.String(), "\n\n"), "\n\n") {
		lines := strings.Split(ev, "\n")
		if len(lines) != 2 || !strings.HasPrefix(lines[0], "event: ") || !strings.HasPrefix(lines[1], "data: {") || !strings.HasSuffix(lines[1], "}") {
			t.Fatalf("a torn event: %q", ev)
		}
	}
	if !strings.Contains(out.String(), "event: ping") {
		t.Log("no ping got in between the events (timing); the tear check still ran")
	}
}
