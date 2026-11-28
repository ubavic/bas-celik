package reader

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ebfe/scard"
	"github.com/ubavic/bas-celik/v2/card"
	"github.com/ubavic/bas-celik/v2/internal/logger"
)

var created = false
var createdPoller *ReaderPoller

type ReaderPoller struct {
	readerListerContext *scard.Context
	singleReaderContext *scard.Context
	readerLister        ReaderLister
	readers             []string // only accessed from the pollReaders goroutine
	readerPollerStarted atomic.Bool
	onCardEvent         func(string, *scard.Context)

	// selectMu serializes reader selection (SetReader and the reader list
	// handling in pollReaders) and every onCardEvent call made after startup, so
	// two card reads can never overlap. It is held while a card is being read,
	// which can take seconds: never lock it from the Fyne goroutine.
	selectMu sync.Mutex

	// mu guards currentReader. It is only held for the duration of a read or a
	// write, so it is safe to lock from any goroutine, including Fyne's.
	mu            sync.Mutex
	currentReader string
}

type ReaderLister interface {
	SetReaders([]string, string)
	HookReaderChange(func(string))
}

func NewPoller(readerLister ReaderLister, onCardEvent func(string, *scard.Context)) (*ReaderPoller, error) {
	if created {
		logger.Info("NewPoller called more than once")
		return createdPoller, nil
	}

	readerListerContext, err := scard.EstablishContext()
	if err != nil {
		return nil, fmt.Errorf("creating reader list context: %w", err)
	}

	singleReaderContext, err := scard.EstablishContext()
	if err != nil {
		return nil, fmt.Errorf("creating single reader context: %w", err)
	}

	poller := ReaderPoller{
		readerListerContext: readerListerContext,
		singleReaderContext: singleReaderContext,
		readerLister:        readerLister,
		onCardEvent:         onCardEvent,
	}

	readerLister.HookReaderChange(poller.SetReader)

	created = true
	createdPoller = &poller

	return createdPoller, nil
}

func (rp *ReaderPoller) StartPoller() {
	rp.onCardEvent("", rp.singleReaderContext)
	go rp.pollReaders()
}

func (rp *ReaderPoller) getCurrentReader() string {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	return rp.currentReader
}

func (rp *ReaderPoller) setCurrentReader(reader string) {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	rp.currentReader = reader
}

func (rp *ReaderPoller) pollReaders() {
	newReaders, _ := rp.readerListerContext.ListReaders()
	newReader := ""
	if len(rp.readers) > 0 {
		newReader = rp.readers[0]
	}

	rp.readerLister.SetReaders(newReaders, newReader)

	for {
		newReaders, _ = rp.readerListerContext.ListReaders()

		readersCount := len(newReaders)

		if slices.Compare(rp.readers, newReaders) != 0 {
			logger.Debug("New readers list: " + fmt.Sprintf("%v", newReaders))

			rp.readers = newReaders
			rp.selectReaderFromList(newReaders)
		}

		rp.waitForReaderChange(readersCount)
		logger.Debug("Readers changed...")
	}
}

// selectReaderFromList publishes the reader list and selects a reader from it:
// the current one if it is still present, otherwise the first one.
func (rp *ReaderPoller) selectReaderFromList(readers []string) {
	rp.selectMu.Lock()
	defer rp.selectMu.Unlock()

	readerToSelect := ""

	currentReader := rp.getCurrentReader()
	if slices.Contains(readers, currentReader) {
		readerToSelect = currentReader
	} else if len(readers) > 0 {
		readerToSelect = readers[0]
	}

	rp.readerLister.SetReaders(readers, readerToSelect)
	rp.setReaderLocked(readerToSelect)
}

// SetReader selects newReader and processes the card in it.
func (rp *ReaderPoller) SetReader(newReader string) {
	rp.selectMu.Lock()
	defer rp.selectMu.Unlock()

	rp.setReaderLocked(newReader)
}

// setReaderLocked requires rp.selectMu to be held.
func (rp *ReaderPoller) setReaderLocked(newReader string) {
	if rp.getCurrentReader() == newReader {
		return
	}

	logger.Debug("Setting reader: " + newReader)

	rp.setCurrentReader(newReader)
	CancelReaderPoler()
	rp.onCardEvent(newReader, rp.singleReaderContext)
	go rp.readerPoller(newReader)
}

func (rp *ReaderPoller) handleCardEvent(selectedReader string) bool {
	rp.selectMu.Lock()
	defer rp.selectMu.Unlock()

	if rp.getCurrentReader() != selectedReader {
		return false
	}

	rp.onCardEvent(selectedReader, rp.singleReaderContext)

	return true
}

func (rp *ReaderPoller) readerPoller(selectedReader string) {
	for {
		if selectedReader == "" {
			return
		}

		state := scard.ReaderState{
			Reader:       selectedReader,
			CurrentState: scard.StateUnaware,
		}

		states := []scard.ReaderState{state}

		rp.singleReaderContext.GetStatusChange(states, 0)
		for i := range states {
			states[i].CurrentState = states[i].EventState
		}

		logger.Debug("Reader poller event 1: " + card.FormatState(states[0].CurrentState))

		rp.readerPollerStarted.Store(true)
		err := rp.singleReaderContext.GetStatusChange(states, -1)
		if err != nil {
			return
		}

		logger.Debug("Reader poller event 2: " + card.FormatState(states[0].CurrentState))

		if !rp.handleCardEvent(selectedReader) {
			return
		}
	}
}

func CancelReaderPoler() {
	logger.Debug("Canceling reader poller...")
	if createdPoller.readerPollerStarted.Load() {
		createdPoller.readerPollerStarted.Store(false)
		createdPoller.singleReaderContext.Cancel()
	}
}

func RestartReaderPoler() {
	logger.Debug("Restarting reader poller...")
	go createdPoller.readerPoller(createdPoller.getCurrentReader())
}
