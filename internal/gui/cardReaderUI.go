package gui

import (
	"fmt"
	"runtime"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"github.com/ubavic/bas-celik/v2/document"
	"github.com/ubavic/bas-celik/v2/internal/gui/reader"
	"github.com/ubavic/bas-celik/v2/internal/gui/widgets"
	"github.com/ubavic/bas-celik/v2/internal/logger"
)

func startCardReaderUI() {
	widgets.SetClipboard(copyToClipboard)

	poller, pollerErr := reader.NewPoller(state.shell.Toolbar(), connectToCard)

	if pollerErr == nil {
		poller.StartPoller()
	} else {
		explanation := ""
		if runtime.GOOS == "linux" {
			explanation = t("error.contextFail.linux")
		}
		state.shell.ShowStart("error.contextFail", explanation, pollerErr)
	}

	state.window.ShowAndRun()
}

// showDocument shows the page for doc. Safe to call from any goroutine.
func showDocument(doc document.Document) {
	state.shell.ShowBuilt(func() fyne.CanvasObject {
		page := documentPage(doc)
		state.documentPage = page

		return page
	}, FitContent)
}

// documentPage builds the page that shows doc: the document itself above a
// button bar with the status bar and the save buttons. It must run on the Fyne
// goroutine.
func documentPage(doc document.Document) *fyne.Container {
	var page *fyne.Container
	buttonBarObjects := []fyne.CanvasObject{state.shell.StatusBar(), layout.NewSpacer()}

	switch doc := doc.(type) {
	case *document.IdDocument:
		page = pageID(doc)
	case *document.MedicalDocument:
		updateButton := widget.NewButton(t("ui.update"), updateMedicalDocHandler(doc))
		buttonBarObjects = append(buttonBarObjects, updateButton)
		page = pageMedical(doc)
	case *document.VehicleDocument:
		page = pageVehicle(doc)
	}

	savePdfButton := widget.NewButton(t("ui.savePdf"), savePdf(doc))
	saveXlsxButton := widget.NewButton(t("ui.saveXlsx"), saveXlsx(doc))
	buttonBarObjects = append(buttonBarObjects, saveXlsxButton, savePdfButton)

	buttonBar := container.New(layout.NewHBoxLayout(), buttonBarObjects...)

	if page == nil {
		return container.New(layout.NewVBoxLayout(), buttonBar)
	}

	return container.New(layout.NewVBoxLayout(), page, buttonBar)
}

func updateMedicalDocHandler(doc *document.MedicalDocument) func() {
	return func() {
		// This runs on the Fyne goroutine; do the network call elsewhere so the
		// UI doesn't freeze while waiting for the response.
		go func() {
			err := doc.UpdateValidUntilDateFromRfzo()
			if err != nil {
				logger.Error(fmt.Errorf("updating medical information: %w", err))
				fyne.Do(func() {
					dialog.ShowInformation(t("error.error"), t("error.dataUpdate"), state.window)
				})
				return
			}

			state.shell.SetStatus("ui.updateSuccessful", nil)
			showDocument(doc)
		}()
	}
}

func copyToClipboard(str string) bool {
	if state.window == nil {
		return false
	}

	clipboard := state.window.Clipboard()
	if clipboard == nil {
		return false
	}

	label := t("ui.contentCopied")

	clipboard.SetContent(str)
	state.shell.SetTimedStatus(label)

	return true
}
