package gui

import (
	"context"
	"runtime"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"github.com/ubavic/bas-celik/v2/document"
	"github.com/ubavic/bas-celik/v2/internal/gui/reader"
	"github.com/ubavic/bas-celik/v2/internal/gui/widgets"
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

func showDocument(ctx context.Context, doc document.Document) {
	state.shell.ShowBuilt(func() fyne.CanvasObject {
		return documentPage(ctx, doc, !state.autoRetrieveInsuranceDate)
	}, FitContent)
}

func refreshDocument(ctx context.Context, doc document.Document, manualUpdate bool) {
	state.shell.ShowBuilt(func() fyne.CanvasObject {
		return documentPage(ctx, doc, manualUpdate)
	}, KeepSize)
}

func documentPage(ctx context.Context, doc document.Document, insuranceDateManualUpdate bool) *fyne.Container {
	var page *fyne.Container
	buttonBarObjects := []fyne.CanvasObject{state.shell.StatusBar(), layout.NewSpacer()}

	switch doc := doc.(type) {
	case *document.IdDocument:
		page = pageID(doc)
	case *document.MedicalDocument:
		if insuranceDateManualUpdate {
			updateButton := widget.NewButton(t("ui.update"), updateMedicalDocHandler(ctx, doc))
			buttonBarObjects = append(buttonBarObjects, updateButton)
		}

		page = pageMedical(doc, insuranceDateManualUpdate)
	case *document.VehicleDocument:
		page = pageVehicle(doc)
	}

	savePdfButton := widget.NewButton(t("ui.savePdf"), savePdf(doc))
	saveXlsxButton := widget.NewButton(t("ui.saveXlsx"), saveXlsx(doc))
	buttonBarObjects = append(buttonBarObjects, saveXlsxButton, savePdfButton)

	buttonBar := container.New(layout.NewHBoxLayout(), buttonBarObjects...)

	var result *fyne.Container
	if page == nil {
		result = container.New(layout.NewVBoxLayout(), buttonBar)
	} else {
		result = container.New(layout.NewVBoxLayout(), page, buttonBar)
	}

	state.documentPage = result

	return result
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
