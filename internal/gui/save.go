package gui

import (
	"fmt"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"github.com/ubavic/bas-celik/v2/document"
	"github.com/ubavic/bas-celik/v2/internal/logger"
)

func savePdf(doc document.Document) func() {
	return func() {
		if doc == nil {
			return
		}

		switch doc := doc.(type) {
		case *document.IdDocument:
			if state.pdfCyrillicLabels {
				doc.SetCyrillicLabels()
			}
		}

		pdf, fileName, err := doc.BuildPdf()

		if err != nil {
			state.shell.SetStatus("error.generatingPdf", fmt.Errorf("generating PDF: %w", err))
			return
		}

		fDialog := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
			if err != nil {
				state.shell.SetStatus("error.writingPdf", fmt.Errorf("writing PDF: %w", err))
				return
			}

			if w == nil {
				return
			}

			saveLastUsedDirectory(w.URI())

			_, err = w.Write(pdf)
			if err != nil {
				state.shell.SetStatus("error.writingPdf", fmt.Errorf("writing PDF: %w", err))
				return
			}

			err = w.Close()
			if err != nil {
				state.shell.SetStatus("error.writingPdf", fmt.Errorf("writing PDF: %w", err))
				return
			}

			state.shell.SetStatus("ui.pdfSaved", nil)
		}, state.window)

		fDialog.SetFilter(storage.NewExtensionFileFilter([]string{".pdf"}))
		fDialog.SetFileName(fileName)
		fDialog.SetView(dialog.ListView)

		lastUsedDirectoryURI := getLastUsedDirectory()
		if lastUsedDirectoryURI != nil {
			fDialog.SetLocation(lastUsedDirectoryURI)
		}

		fDialog.Show()
	}
}

func saveXlsx(doc document.Document) func() {
	return func() {
		if doc == nil {
			return
		}

		excel, fileName, err := doc.BuildExcel()

		if err != nil {
			state.shell.SetStatus("error.generatingXlsx", fmt.Errorf("generating Xlsx: %w", err))
			return
		}

		fDialog := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
			if err != nil {
				state.shell.SetStatus("error.writingXlsx", fmt.Errorf("writing xlsx: %w", err))
				return
			}

			if w == nil {
				return
			}

			saveLastUsedDirectory(w.URI())

			_, err = w.Write(excel)
			if err != nil {
				state.shell.SetStatus("error.writingXlsx", fmt.Errorf("writing xlsx: %w", err))
				return
			}

			err = w.Close()
			if err != nil {
				state.shell.SetStatus("error.writingXlsx", fmt.Errorf("writing xlsx: %w", err))
				return
			}

			state.shell.SetStatus("ui.xlsxSaved", nil)
		}, state.window)

		fDialog.SetFilter(storage.NewExtensionFileFilter([]string{".xlsx"}))
		fDialog.SetFileName(fileName)
		fDialog.SetView(dialog.ListView)

		lastUsedDirectoryURI := getLastUsedDirectory()
		if lastUsedDirectoryURI != nil {
			fDialog.SetLocation(lastUsedDirectoryURI)
		}

		fDialog.Show()
	}
}

func saveLastUsedDirectory(uri fyne.URI) {
	directoryPath := filepath.Dir(uri.Path())

	if directoryPath == "." || directoryPath == "" {
		return
	}

	preferences := state.app.Preferences()

	preferences.SetString(lastUsedDirectoryKey, directoryPath)
}

func getLastUsedDirectory() fyne.ListableURI {
	preferences := state.app.Preferences()
	lastUsedDirectory := preferences.String(lastUsedDirectoryKey)

	if lastUsedDirectory == "" {
		return nil
	}

	fileURI := storage.NewFileURI(lastUsedDirectory)
	listableURI, err := storage.ListerForURI(fileURI)
	if err != nil {
		logger.Error(err)
		return nil
	}

	return listableURI
}
