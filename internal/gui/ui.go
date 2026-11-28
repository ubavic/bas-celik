package gui

import (
	"context"
	"crypto/x509"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
	"github.com/ubavic/bas-celik/v2/card"
	"github.com/ubavic/bas-celik/v2/internal/gui/celiktheme"
	"github.com/ubavic/bas-celik/v2/internal/gui/translation"
)

type State struct {
	version string
	mu      sync.Mutex
	app     fyne.App
	window  fyne.Window
	shell   *Shell

	// documentPage is the page that shows the loaded document. It is only
	// accessed from the Fyne goroutine.
	documentPage fyne.CanvasObject

	endCardSession context.CancelFunc

	cryptoUi             *fyne.Container
	cardDocument         card.CardDocument
	selectedCert         int
	certs                []x509.Certificate
	certsSelectorButtons []*widget.Button
	autoSaveMode         AutoSaveMode
	autoSaveLocation     string
	runInBackground      bool
	pdfCyrillicLabels    bool

	autoRetrieveInsuranceDate bool
}

var state State

func StartGui(version string) {
	app := app.New()
	win := app.NewWindow("Baš Čelik")

	preferences := app.Preferences()

	theme := celiktheme.NewTheme(preferences.IntWithFallback(themePreferenceKey, 0))
	app.Settings().SetTheme(theme)

	translation.SetLanguage(preferences.IntWithFallback(languagePreferenceKey, 0))

	runInBackground := preferences.BoolWithFallback(runInBackgroundKey, false)

	state = State{
		app:               app,
		window:            win,
		version:           version,
		autoSaveMode:      AutoSaveMode(preferences.Int(autoSavePdfKey)),
		autoSaveLocation:  preferences.String(autoSaveLocationKey),
		runInBackground:   runInBackground,
		pdfCyrillicLabels: preferences.Int(pdfScriptPreferenceKey) == 1,

		autoRetrieveInsuranceDate: preferences.BoolWithFallback(autoRetrieveInsuranceDateKey, false),
	}

	mode := preferences.IntWithFallback(modePreferenceKey, 0)

	var startMode func()
	var shellLayout ShellLayout

	switch mode {
	case 1:
		startMode, shellLayout = startSmartboxUI, LayoutFull
	case 2:
		startMode, shellLayout = startXmlSigningUI, LayoutFull
	default:
		startMode, shellLayout = startCardReaderUI, LayoutCentered
	}

	state.shell = NewShell(win, shellLayout, mode == 0, showSetupBox())

	if runInBackground {
		setupTray()
	}

	checkVersionOnStartup()

	startMode()
}

func setupTray() {
	desk, ok := state.app.(desktop.App)
	if !ok {
		return
	}

	m := fyne.NewMenu("Baš Čelik",
		fyne.NewMenuItem(t("tray.show"), func() {
			state.window.Show()
		}))
	desk.SetSystemTrayMenu(m)

	state.window.SetCloseIntercept(func() {
		state.window.Hide()
	})
}
