package reader

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebfe/scard"
)

func TestHandleCardEventSkipsDeselectedReader(t *testing.T) {
	var calls []string

	rp := &ReaderPoller{
		onCardEvent: func(reader string, _ *scard.Context) {
			calls = append(calls, reader)
		},
	}

	rp.setCurrentReader("A")

	if rp.handleCardEvent("B") {
		t.Fatal("handleCardEvent(B) returned true although A is selected")
	}

	if len(calls) != 0 {
		t.Fatalf("card was processed for a deselected reader: %v", calls)
	}

	if !rp.handleCardEvent("A") {
		t.Fatal("handleCardEvent(A) returned false although A is selected")
	}

	if len(calls) != 1 || calls[0] != "A" {
		t.Fatalf("expected a single card event for A, got %v", calls)
	}
}

func TestCardEventsAreSerialized(t *testing.T) {
	var inFlight, maxInFlight atomic.Int32

	rp := &ReaderPoller{
		onCardEvent: func(string, *scard.Context) {
			n := inFlight.Add(1)
			for {
				m := maxInFlight.Load()
				if n <= m || maxInFlight.CompareAndSwap(m, n) {
					break
				}
			}

			time.Sleep(time.Millisecond)

			inFlight.Add(-1)
		},
	}

	rp.setCurrentReader("A")

	var wg sync.WaitGroup

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				rp.handleCardEvent("A")
			}
		}()
	}

	wg.Wait()

	if got := maxInFlight.Load(); got != 1 {
		t.Fatalf("expected card events to be serialized, saw %d running at once", got)
	}
}

// The Fyne goroutine reads the current reader (RestartReaderPoler) while other
// goroutines change it. It must not be blocked by a card read in progress.
func TestCurrentReaderAccessDoesNotWaitForCardRead(t *testing.T) {
	reading := make(chan struct{})
	release := make(chan struct{})

	rp := &ReaderPoller{
		onCardEvent: func(string, *scard.Context) {
			close(reading)
			<-release
		},
	}

	rp.setCurrentReader("A")

	done := make(chan struct{})
	go func() {
		defer close(done)
		rp.handleCardEvent("A")
	}()

	<-reading // a card read is now in progress, holding selectMu

	got := make(chan string, 1)
	go func() { got <- rp.getCurrentReader() }()

	select {
	case reader := <-got:
		if reader != "A" {
			t.Errorf("expected A, got %q", reader)
		}
	case <-time.After(2 * time.Second):
		t.Error("getCurrentReader blocked while a card read was in progress")
	}

	close(release)
	<-done
}

func TestCurrentReaderConcurrentAccess(t *testing.T) {
	rp := &ReaderPoller{}

	var wg sync.WaitGroup

	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				rp.setCurrentReader("reader")
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = rp.getCurrentReader()
			}
		}()
	}

	wg.Wait()
}
