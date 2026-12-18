package gui

import (
	"context"
	"errors"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
	"github.com/ubavic/bas-celik/v2/document"
)

const (
	cardDate      = "01.01.2020."
	retrievedDate = "31.12.2030."
)

func medicalCard() *document.MedicalDocument {
	return &document.MedicalDocument{
		CardId:         "12345678901",
		InsurantNumber: "12345678901",
		ValidUntil:     cardDate,
	}
}

func useTestShell(t *testing.T) (shell *Shell, fetches *int, fail *bool) {
	t.Helper()

	shell, window := newTestShell(t, LayoutCentered)

	oldShell, oldWindow := state.shell, state.window
	oldEnd, oldAuto := state.endCardSession, state.autoRetrieveInsuranceDate
	oldPage := state.documentPage
	oldFetch := fetchValidUntil

	state.shell, state.window = shell, window
	state.endCardSession, state.autoRetrieveInsuranceDate = nil, false

	fetches, fail = new(int), new(bool)
	fetchValidUntil = func(ctx context.Context, doc *document.MedicalDocument) error {
		*fetches++

		if err := ctx.Err(); err != nil {
			return err
		}

		doc.ValidUntil = retrievedDate
		doc.InsurerBranch = "Ispostava Stari Grad"

		if *fail {
			return errors.New("offline")
		}

		return nil
	}

	t.Cleanup(func() {
		if state.endCardSession != nil {
			state.endCardSession()
		}

		state.shell, state.window = oldShell, oldWindow
		state.endCardSession, state.autoRetrieveInsuranceDate = oldEnd, oldAuto
		state.documentPage = oldPage
		fetchValidUntil = oldFetch
	})

	return shell, fetches, fail
}

func useAutoSave(t *testing.T) {
	t.Helper()

	oldMode, oldLocation := state.autoSaveMode, state.autoSaveLocation
	t.Cleanup(func() { state.autoSaveMode, state.autoSaveLocation = oldMode, oldLocation })

	state.autoSaveMode, state.autoSaveLocation = AutoSaveSave, t.TempDir()
}

func startCard() context.Context {
	state.mu.Lock()
	defer state.mu.Unlock()

	return startCardSessionLocked()
}

func showCard(ctx context.Context, doc document.Document) {
	showDocument(ctx, doc)
}

func finishesWithin(timeout time.Duration, f func()) bool {
	done := make(chan struct{})

	go func() {
		defer close(done)
		f()
	}()

	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func updateControls(t *testing.T, page fyne.CanvasObject) (button, note bool) {
	t.Helper()

	outer, ok := page.(*fyne.Container)
	if !ok || len(outer.Objects) != 2 {
		t.Fatalf("expected the document and the button bar in %T", page)
	}

	content, okContent := outer.Objects[0].(*fyne.Container)
	buttonBar, okBar := outer.Objects[1].(*fyne.Container)

	if !okContent || !okBar {
		t.Fatalf("unexpected page structure: %T, %T", outer.Objects[0], outer.Objects[1])
	}

	buttons := 0

	for _, object := range buttonBar.Objects {
		if _, ok := object.(*widget.Button); ok {
			buttons++
		}
	}

	switch buttons {
	case 2:
		button = false
	case 3:
		button = true
	default:
		t.Fatalf("the button bar has %d buttons", buttons)
	}

	// The document is the columns, and then the note, if there is one.
	return button, len(content.Objects) == 2
}

func wantUpdateControls(t *testing.T, page fyne.CanvasObject, want bool, when string) {
	t.Helper()

	button, note := updateControls(t, page)

	if button != want || note != want {
		t.Errorf("%s: button shown: %v, note shown: %v, want both %v", when, button, note, want)
	}
}

func TestWithRetrievedValidUntilNeverChangesTheOriginal(t *testing.T) {
	_, _, fail := useTestShell(t)

	original := medicalCard()

	updated, err := withRetrievedValidUntil(context.Background(), original)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if updated.ValidUntil != retrievedDate {
		t.Errorf("updated date is %q, want %q", updated.ValidUntil, retrievedDate)
	}

	if original.ValidUntil != cardDate {
		t.Errorf("the original document was changed to %q", original.ValidUntil)
	}

	if updated.InsurerBranch != "Ispostava Stari Grad" || original.InsurerBranch != "" {
		t.Error("the retrieved branch should only appear on the updated document")
	}

	if updated == original {
		t.Error("the update must be a copy of the document")
	}

	*fail = true

	updated, err = withRetrievedValidUntil(context.Background(), original)
	if err == nil || updated != nil {
		t.Errorf("a failed retrieval must return an error and no document, got %v, %v", updated, err)
	}

	if original.ValidUntil != cardDate {
		t.Errorf("a failed retrieval changed the original document to %q", original.ValidUntil)
	}
}

func TestWithRetrievedValidUntilStopsWithTheContext(t *testing.T) {
	useTestShell(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	original := medicalCard()

	updated, err := withRetrievedValidUntil(ctx, original)
	if !errors.Is(err, context.Canceled) || updated != nil {
		t.Errorf("expected the Canceled error and no document, got %v, %v", updated, err)
	}
}

func TestCardSessions(t *testing.T) {
	useTestShell(t)

	var calls int
	update := func() { calls++ }

	first := startCard()

	if !ifCurrentCard(first, update) || calls != 1 {
		t.Fatalf("the update of the card in the reader should run, calls: %d", calls)
	}

	second := startCard() // the next card event

	if first.Err() == nil {
		t.Error("the session of the previous card should be over")
	}

	if ifCurrentCard(first, update) || calls != 1 {
		t.Errorf("the update of a card that is gone must not run, calls: %d", calls)
	}

	if second.Err() != nil {
		t.Error("the session of the new card should be going")
	}

	if !ifCurrentCard(second, update) || calls != 2 {
		t.Errorf("the update of the new card should run, calls: %d", calls)
	}
}

func TestUpdateInsuranceDate(t *testing.T) {
	t.Run("shows the date, and the button stays when the date is not retrieved automatically", func(t *testing.T) {
		s, _, _ := useTestShell(t)

		ctx := startCard()
		original := medicalCard()
		showCard(ctx, original)
		pageBefore := shownPage(t, s)

		updateInsuranceDate(ctx, original)

		pageAfter := shownPage(t, s)
		if pageAfter == pageBefore {
			t.Fatal("the page should show the updated document")
		}

		wantUpdateControls(t, pageAfter, true, "after an update, with the setting off")
	})

	t.Run("card gone", func(t *testing.T) {
		s, fetches, _ := useTestShell(t)

		ctx := startCard()
		original := medicalCard()
		showCard(ctx, original)

		other := startCard() // another card is read before the answer arrives
		showCard(other, medicalCard())
		pageBefore := shownPage(t, s)

		updateInsuranceDate(ctx, original)

		if shownPage(t, s) != pageBefore {
			t.Error("the page of the other card must stay on the screen")
		}

		if *fetches != 1 {
			t.Errorf("RFZO was asked %d times, the request is expected to be tried, and cancelled", *fetches)
		}
	})

	t.Run("failure tells the user, but only if the card is there", func(t *testing.T) {
		_, _, fail := useTestShell(t)
		*fail = true

		ctx := startCard()
		original := medicalCard()
		showCard(ctx, original)

		updateInsuranceDate(ctx, original)

		if state.window.Canvas().Overlays().Top() == nil {
			t.Error("the user should be told that the update failed")
		}

		state.window.Canvas().Overlays().Remove(state.window.Canvas().Overlays().Top())

		gone := startCard()
		showCard(gone, medicalCard())
		updateInsuranceDate(ctx, original)

		if state.window.Canvas().Overlays().Top() != nil {
			t.Error("a failure for a card that is gone must not be shown")
		}
	})
}

func TestRetrieveInsuranceDate(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		s, _, _ := useTestShell(t)
		state.autoRetrieveInsuranceDate = true

		ctx := startCard()
		original := medicalCard()
		showCard(ctx, original)
		pageBefore := shownPage(t, s)
		wantUpdateControls(t, pageBefore, false, "before the retrieval")

		result := retrieveInsuranceDate(ctx, original)

		if result.ValidUntil != retrievedDate {
			t.Errorf("result has date %q, want %q", result.ValidUntil, retrievedDate)
		}

		pageAfter := shownPage(t, s)
		if pageAfter == pageBefore {
			t.Error("the retrieved date should be shown")
		}

		wantUpdateControls(t, pageAfter, false, "after a successful retrieval")
	})

	t.Run("failure keeps the card data and brings the button back", func(t *testing.T) {
		s, _, fail := useTestShell(t)
		state.autoRetrieveInsuranceDate = true
		*fail = true

		ctx := startCard()
		original := medicalCard()
		showCard(ctx, original)
		pageBefore := shownPage(t, s)
		wantUpdateControls(t, pageBefore, false, "before the retrieval")

		result := retrieveInsuranceDate(ctx, original)

		if result != original || result.ValidUntil != cardDate {
			t.Errorf("a failed retrieval should return the card data, got %q", result.ValidUntil)
		}

		pageAfter := shownPage(t, s)
		if pageAfter == pageBefore {
			t.Error("the card data should be shown again, with the button")
		}

		wantUpdateControls(t, pageAfter, true, "after a failed retrieval")

		// Pressing the button succeeds, and there is nothing left to press.
		*fail = false

		updateInsuranceDate(ctx, original)

		wantUpdateControls(t, shownPage(t, s), false, "after the update that followed the failure")
	})

	t.Run("card gone and nothing to save: the request is cancelled", func(t *testing.T) {
		s, fetches, _ := useTestShell(t)
		state.autoRetrieveInsuranceDate = true

		ctx := startCard()
		original := medicalCard()
		showCard(ctx, original)

		other := startCard() // the card is replaced before the answer arrives
		showCard(other, medicalCard())
		pageBefore := shownPage(t, s)

		result := retrieveInsuranceDate(ctx, original)

		if *fetches != 1 {
			t.Errorf("RFZO was asked %d times, the request is expected to be tried, and cancelled", *fetches)
		}

		if result != original || result.ValidUntil != cardDate {
			t.Errorf("there is no answer, the card data is expected, got %q", result.ValidUntil)
		}

		if shownPage(t, s) != pageBefore {
			t.Error("the page of the other card must stay on the screen")
		}
	})

	t.Run("card gone, but auto-save wants the date: the request goes on", func(t *testing.T) {
		s, _, _ := useTestShell(t)
		state.autoRetrieveInsuranceDate = true
		useAutoSave(t)

		ctx := startCard()
		original := medicalCard()
		showCard(ctx, original)

		other := startCard() // the card is taken out before the answer arrives
		showCard(other, medicalCard())
		pageBefore := shownPage(t, s)

		result := retrieveInsuranceDate(ctx, original)

		if result.ValidUntil != retrievedDate {
			t.Errorf("the retrieved date is the data to save, got %q", result.ValidUntil)
		}

		if shownPage(t, s) != pageBefore {
			t.Error("the page of the other card must stay on the screen")
		}
	})

	t.Run("failure after the card is gone changes nothing", func(t *testing.T) {
		s, _, fail := useTestShell(t)
		state.autoRetrieveInsuranceDate = true
		useAutoSave(t)
		*fail = true

		ctx := startCard()
		original := medicalCard()
		showCard(ctx, original)

		other := startCard()
		showCard(other, medicalCard())
		pageBefore := shownPage(t, s)

		result := retrieveInsuranceDate(ctx, original)

		if result != original {
			t.Error("a failed retrieval should return the card data")
		}

		if shownPage(t, s) != pageBefore {
			t.Error("the page of the other card must stay on the screen")
		}
	})
}

func TestCompleteDocument(t *testing.T) {
	t.Run("setting off asks nothing from the network", func(t *testing.T) {
		_, fetches, _ := useTestShell(t)

		ctx := startCard()
		doc := medicalCard()
		showCard(ctx, doc)

		if got := completeDocument(ctx, doc); got != document.Document(doc) {
			t.Error("the document should be returned as it is")
		}

		if *fetches != 0 {
			t.Errorf("RFZO was asked %d times, but the setting is off", *fetches)
		}
	})

	t.Run("other documents are not completed", func(t *testing.T) {
		_, fetches, _ := useTestShell(t)
		state.autoRetrieveInsuranceDate = true

		doc := &document.IdDocument{}

		if got := completeDocument(startCard(), doc); got != document.Document(doc) {
			t.Error("the document should be returned as it is")
		}

		if *fetches != 0 {
			t.Errorf("RFZO was asked %d times for a document that is not medical", *fetches)
		}
	})

	t.Run("medical card is completed", func(t *testing.T) {
		_, fetches, _ := useTestShell(t)
		state.autoRetrieveInsuranceDate = true

		ctx := startCard()
		doc := medicalCard()
		showCard(ctx, doc)

		got, ok := completeDocument(ctx, doc).(*document.MedicalDocument)
		if !ok || got.ValidUntil != retrievedDate {
			t.Fatalf("the document to save should have the retrieved date, got %v", got)
		}

		if *fetches != 1 {
			t.Errorf("RFZO was asked %d times, want once", *fetches)
		}
	})

	t.Run("failed retrieval still saves the card data", func(t *testing.T) {
		_, _, fail := useTestShell(t)
		state.autoRetrieveInsuranceDate = true
		*fail = true

		ctx := startCard()
		doc := medicalCard()
		showCard(ctx, doc)

		if got := completeDocument(ctx, doc); got != document.Document(doc) {
			t.Error("the card data should be saved when the retrieval fails")
		}
	})

	t.Run("card taken out quickly: auto-save still gets the date, and does not wait for it to be seen", func(t *testing.T) {
		useTestShell(t)
		state.autoRetrieveInsuranceDate = true
		useAutoSave(t)

		ctx := startCard()
		doc := medicalCard()
		showCard(ctx, doc)

		startCard() // the card is taken out

		var got document.Document

		// The wait that lets the result be seen lasts an hour in these tests.
		if !finishesWithin(5*time.Second, func() { got = completeDocument(ctx, doc) }) {
			t.Fatal("completeDocument waited for the result to be seen, but the card is gone")
		}

		if medical, ok := got.(*document.MedicalDocument); !ok || medical.ValidUntil != retrievedDate {
			t.Errorf("the document to save should have the retrieved date, got %v", got)
		}
	})
}

func TestWaitFor(t *testing.T) {
	start := time.Now()
	waitFor(context.Background(), 20*time.Millisecond)

	if time.Since(start) < 20*time.Millisecond {
		t.Error("waitFor returned before the duration passed")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if !finishesWithin(5*time.Second, func() { waitFor(ctx, time.Hour) }) {
		t.Error("waitFor must stop when the context is done")
	}
}

func TestDocumentPageControlsForInsuranceDate(t *testing.T) {
	t.Run("page builder", func(t *testing.T) {
		useTestShell(t)

		ctx := startCard()

		wantUpdateControls(t, documentPage(ctx, medicalCard(), true), true, "manual update asked for")
		wantUpdateControls(t, documentPage(ctx, medicalCard(), false), false, "manual update not asked for")
	})

	t.Run("a card that was just read follows the setting", func(t *testing.T) {
		tests := []struct {
			name string
			auto bool
			want bool
		}{
			{"setting off", false, true},
			{"setting on", true, false},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				s, _, _ := useTestShell(t)
				state.autoRetrieveInsuranceDate = test.auto

				showCard(startCard(), medicalCard())

				wantUpdateControls(t, shownPage(t, s), test.want, test.name)
			})
		}
	})
}

// The crypto screen goes back to state.documentPage, so it has to be the page
// that is on the screen, however the page got there.
func TestShownDocumentPageIsRemembered(t *testing.T) {
	s, _, _ := useTestShell(t)

	ctx := startCard()
	doc := medicalCard()

	showDocument(ctx, doc)

	first := shownPage(t, s)
	if state.documentPage != first {
		t.Error("state.documentPage is not the page that was shown")
	}

	refreshDocument(ctx, doc, true)

	second := shownPage(t, s)
	if second == first {
		t.Fatal("refreshing should show a new page")
	}

	if state.documentPage != second {
		t.Error("state.documentPage is not the page that was shown by the refresh")
	}
}

func TestAutoSaveConfigured(t *testing.T) {
	oldMode, oldLocation := state.autoSaveMode, state.autoSaveLocation
	t.Cleanup(func() { state.autoSaveMode, state.autoSaveLocation = oldMode, oldLocation })

	tests := []struct {
		mode     AutoSaveMode
		location string
		want     bool
	}{
		{AutoSaveNone, "/tmp", false},
		{AutoSaveSave, "", false},
		{AutoSaveSave, "/tmp", true},
		{AutoSaveSaveAndOpen, "/tmp", true},
		{AutoSaveMode(3), "/tmp", false},
		{AutoSaveMode(-1), "/tmp", false},
	}

	for _, test := range tests {
		state.autoSaveMode, state.autoSaveLocation = test.mode, test.location

		if got := autoSaveConfigured(); got != test.want {
			t.Errorf("mode %d, location %q: got %v, want %v", test.mode, test.location, got, test.want)
		}
	}
}
