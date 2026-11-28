package gui

import (
	"context"
	"fmt"

	"fyne.io/fyne/v2"
	"github.com/ebfe/scard"
	"github.com/ubavic/bas-celik/v2/card"
	"github.com/ubavic/bas-celik/v2/document"
	"github.com/ubavic/bas-celik/v2/internal/logger"
)

func startCardSessionLocked() context.Context {
	if state.endCardSession != nil {
		state.endCardSession()
	}

	ctx, cancel := context.WithCancel(context.Background())
	state.endCardSession = cancel

	return ctx
}

func ifCurrentCard(ctx context.Context, update func()) bool {
	state.mu.Lock()
	defer state.mu.Unlock()

	if ctx.Err() != nil {
		return false
	}

	update()

	return true
}

func connectToCard(selectedReader string, ctx *scard.Context) {
	state.mu.Lock()
	state.cardDocument = nil
	state.cryptoUi = nil
	state.certs = nil
	state.selectedCert = -1
	cardCtx := startCardSessionLocked()
	state.mu.Unlock()

	readers, _ := ctx.ListReaders()
	if selectedReader == "" || len(readers) == 0 {
		state.shell.ShowStart("error.noReader", t("error.noReaderExplanation"), nil)
		return
	}

	state.shell.ShowStart("poller.connectingReader", "", nil)

	sCard, err := ctx.Connect(selectedReader, scard.ShareShared, scard.ProtocolAny)
	if err == nil {
		err = sCard.BeginTransaction()
		if err == nil {
			tryToProcessCard(cardCtx, sCard)
			sCard.EndTransaction(scard.LeaveCard)
			return
		}
	}

	state.shell.ShowStart(
		"error.readingCard",
		t("error.isCardPresent"),
		fmt.Errorf("connecting reader %s: %w", selectedReader, err))
}

func tryToProcessCard(cardCtx context.Context, sCard *scard.Card) bool {
	loaded := false

	state.shell.ShowStart("poller.readingFromCard", "", nil)

	cardDoc, err := card.DetectCardDocument(sCard)
	if cardDoc != nil {
		logger.Info("ATR read: " + cardDoc.Atr().String())
	}

	if err != nil {
		if err == card.ErrUnknownCard && cardDoc != nil {
			state.shell.ShowUnknownCard(cardDoc.Atr().String(), fmt.Errorf("reading from card: %w", err))
		} else {
			state.shell.ShowStart(
				"error.readingCard",
				"",
				fmt.Errorf("reading from card: %w", err))
		}
	} else {
		state.mu.Lock()
		state.cardDocument = cardDoc
		state.mu.Unlock()

		doc, err := initCardAndReadDoc(cardDoc)
		if err != nil {
			state.shell.ShowStart(
				"error.readingCard",
				"",
				fmt.Errorf("reading from card: %w", err))
		} else {
			state.shell.SetStatus("poller.documentRead", nil)
			showDocument(cardCtx, doc)
			loaded = true
		}

		go finishReading(cardCtx, doc)

		showWindowFromTray()
	}

	return loaded
}

func showWindowFromTray() {
	if state.runInBackground && state.autoSaveMode != AutoSaveSaveAndOpen {
		fyne.Do(func() {
			state.window.Show()
			state.window.RequestFocus()
		})
	}
}

func initCardAndReadDoc(cardDoc card.CardDocument) (document.Document, error) {
	err := cardDoc.InitCard()
	if err != nil {
		return nil, err
	}

	err = cardDoc.ReadCard()
	if err != nil {
		return nil, err
	}

	doc, err := cardDoc.GetDocument()
	if err != nil {
		return nil, err
	}

	return doc, nil
}
