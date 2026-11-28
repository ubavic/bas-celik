package gui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"github.com/ubavic/bas-celik/v2/document"
	"github.com/ubavic/bas-celik/v2/internal/logger"
)

var fetchValidUntil = func(ctx context.Context, doc *document.MedicalDocument) error {
	return doc.UpdateValidUntilDateFromRfzo(ctx)
}

func withRetrievedValidUntil(ctx context.Context, doc *document.MedicalDocument) (*document.MedicalDocument, error) {
	updated := *doc

	if err := fetchValidUntil(ctx, &updated); err != nil {
		return nil, err
	}

	return &updated, nil
}

func updateMedicalDocHandler(ctx context.Context, doc *document.MedicalDocument) func() {
	return func() {
		go updateInsuranceDate(ctx, doc)
	}
}

func updateInsuranceDate(ctx context.Context, doc *document.MedicalDocument) {
	updated, err := withRetrievedValidUntil(ctx, doc)
	if err != nil {
		if ctx.Err() != nil {
			return
		}

		logger.Error(fmt.Errorf("updating medical information: %w", err))
		ifCurrentCard(ctx, func() {
			fyne.Do(func() {
				dialog.ShowInformation(t("error.error"), t("error.dataUpdate"), state.window)
			})
		})

		return
	}

	ifCurrentCard(ctx, func() {
		refreshDocument(ctx, updated, !state.autoRetrieveInsuranceDate)
		state.shell.SetStatus("ui.updateSuccessful", nil)
	})
}

func retrieveInsuranceDate(ctx context.Context, original *document.MedicalDocument) *document.MedicalDocument {
	requestCtx := ctx
	if autoSaveConfigured() {
		requestCtx = context.WithoutCancel(ctx)
	}

	updated, err := withRetrievedValidUntil(requestCtx, original)
	if err != nil {
		err = fmt.Errorf("retrieving insurance date: %w", err)

		shown := ifCurrentCard(ctx, func() {
			state.shell.SetStatus("error.dataUpdate", err)
			refreshDocument(ctx, original, true)
		})

		if !shown && !errors.Is(err, context.Canceled) {
			logger.Error(err)
		}

		return original
	}

	ifCurrentCard(ctx, func() {
		logger.Info("insurance date retrieved")
		refreshDocument(ctx, updated, !state.autoRetrieveInsuranceDate)
		time.Sleep(time.Second)
		state.shell.SetTimedStatus(t("ui.updateSuccessful"))
	})

	// Even if the card is gone, the retrieved data is the better data to save.
	return updated
}

func completeDocument(ctx context.Context, doc document.Document) document.Document {
	medical, ok := doc.(*document.MedicalDocument)
	if !ok || !state.autoRetrieveInsuranceDate {
		return doc
	}

	completed := retrieveInsuranceDate(ctx, medical)

	if autoSaveConfigured() {
		waitFor(ctx, time.Second)
	}

	return completed
}

func waitFor(ctx context.Context, duration time.Duration) {
	timer := time.NewTimer(duration)
	defer timer.Stop()

	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}

func finishReading(ctx context.Context, doc document.Document) {
	autoSave(completeDocument(ctx, doc))
}
