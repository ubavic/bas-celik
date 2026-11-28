package gui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"github.com/ubavic/bas-celik/v2/internal/gui/translation"
	"github.com/ubavic/bas-celik/v2/internal/gui/widgets"
	"github.com/ubavic/bas-celik/v2/internal/logger"
)

type ShellLayout int

const (
	LayoutCentered ShellLayout = iota
	LayoutFull
)

type Sizing int

const (
	// KeepSize never makes the window smaller
	KeepSize Sizing = iota

	// FitContent resizes the window to the minimum size of the new page
	FitContent
)

const defaultStatusTimeout = 2 * time.Second

// Shell is the frame around the application's pages: the toolbar, the status
// bar and the page that is currently shown.
//
// Shell is the only place where the rest of the GUI hands work over to Fyne's
// goroutine. All exported methods are safe to call from any goroutine (a Fyne
// callback, the card reader goroutine, ...): they queue their widget work with
// fyne.Do, so it runs on the Fyne goroutine, in the order the methods were
// called. They never block. Callers must not touch the widgets a Shell owns.
type Shell struct {
	window    fyne.Window
	toolbar   *widgets.Toolbar
	statusBar *widgets.StatusBar

	startPage       *widgets.StartPage
	unknownCardPage *widgets.UnknownCardPage // created on first use

	frame *fyne.Container // window content; shows either root or the settings
	root  *fyne.Container // toolbar, pages and (for LayoutFull) the status bar
	pages *fyne.Container // holds exactly one page at a time

	statusTimeout time.Duration
}

// NewShell creates a Shell, sets it as the content of window and shows an empty
// start page. onOpenSettings is called when the settings button is pressed.
// Call it before the window is shown.
func NewShell(window fyne.Window, style ShellLayout, showReaders bool, onOpenSettings func()) *Shell {
	s := &Shell{
		window:        window,
		toolbar:       widgets.NewToolbar(onOpenSettings, showReaders),
		statusBar:     widgets.NewStatusBar(),
		startPage:     widgets.NewStartPage(),
		statusTimeout: defaultStatusTimeout,
	}

	s.startPage.SetStatus("", "", false)
	s.pages = container.NewStack(s.startPage)

	switch style {
	case LayoutFull:
		s.root = container.New(layout.NewVBoxLayout(), s.toolbar, s.pages, s.statusBar)
	default:
		column := container.New(layout.NewVBoxLayout(), s.toolbar, widgets.NewSpacer(), s.pages)
		s.root = container.New(layout.NewHBoxLayout(), layout.NewSpacer(), column, layout.NewSpacer())
	}

	s.frame = container.New(layout.NewPaddedLayout(), s.root)
	window.SetContent(s.frame)

	return s
}

func (s *Shell) Toolbar() *widgets.Toolbar {
	return s.toolbar
}

// StatusBar returns the status bar, for pages that want to embed it. Only the
// Fyne goroutine may change the returned widget: use SetStatus and
// SetTimedStatus instead.
func (s *Shell) StatusBar() *widgets.StatusBar {
	return s.statusBar
}

// Show replaces the current page with page.
func (s *Shell) Show(page fyne.CanvasObject, sizing Sizing) {
	fyne.Do(func() {
		s.show(page, sizing)
	})
}

// ShowBuilt replaces the current page with the page returned by build. build
// runs on the Fyne goroutine, so it may create and configure widgets freely.
func (s *Shell) ShowBuilt(build func() fyne.CanvasObject, sizing Sizing) {
	fyne.Do(func() {
		s.show(build(), sizing)
	})
}

// ShowStart shows the start page with a status message. err is logged, and the
// message is shown as an error, when it is not nil.
func (s *Shell) ShowStart(statusID, explanation string, err error) {
	isError := err != nil
	logStatus(statusID, err)

	status := t(statusID)

	fyne.Do(func() {
		s.startPage.SetStatus(status, explanation, isError)
		s.startPage.Refresh()

		s.show(s.startPage, KeepSize)
	})
}

// ShowUnknownCard shows the page for cards that could not be recognized. err,
// when not nil, is logged.
func (s *Shell) ShowUnknownCard(atr string, err error) {
	if err != nil {
		logger.Error(err)
	}

	status := t("error.unknownCard")
	copyLabel := t("error.unknownCard.copyAtr")

	fyne.Do(func() {
		if s.unknownCardPage == nil {
			s.unknownCardPage = widgets.NewUnknownCardPage()
		}

		s.unknownCardPage.SetContent(status, atr, copyLabel)
		s.unknownCardPage.Refresh()

		s.show(s.unknownCardPage, KeepSize)
	})
}

// ShowSettings covers the whole window content, toolbar included, with content.
// CloseSettings brings the normal content back.
func (s *Shell) ShowSettings(content fyne.CanvasObject) {
	fyne.Do(func() {
		s.frame.Objects = []fyne.CanvasObject{content}
		s.frame.Refresh()
	})
}

// CloseSettings undoes ShowSettings.
func (s *Shell) CloseSettings() {
	fyne.Do(func() {
		s.frame.Objects = []fyne.CanvasObject{s.root}
		s.frame.Refresh()
	})
}

// SetStatus shows the message with the given translation id in the status bar.
// err is logged, and the message is shown as an error, when it is not nil.
func (s *Shell) SetStatus(statusID string, err error) {
	logStatus(statusID, err)

	s.SetStatusText(t(statusID), err != nil)
}

// SetStatusText shows text in the status bar as it is.
func (s *Shell) SetStatusText(text string, isError bool) {
	fyne.Do(func() {
		s.statusBar.SetStatus(text, isError)
		s.statusBar.Refresh()
	})
}

// SetTimedStatus shows label in the status bar for a couple of seconds.
func (s *Shell) SetTimedStatus(label string) {
	s.SetStatusText(label, false)

	time.AfterFunc(s.statusTimeout, func() {
		fyne.Do(func() {
			s.clearStatusIf(label)
		})
	})
}

// SetTimedStatusError logs err and shows the message with the given translation
// key in the status bar for a couple of seconds. It does nothing if err is nil.
func (s *Shell) SetTimedStatusError(labelKey string, err error) {
	if err == nil {
		return
	}

	logger.Error(err)

	s.SetTimedStatus(t(labelKey))
}

// clearStatusIf clears the status bar if it still shows label, so a timer does
// not wipe out a newer message. It must run on the Fyne goroutine, which makes
// the check and the update atomic with respect to other status changes.
func (s *Shell) clearStatusIf(label string) {
	if s.statusBar.GetStatus() != label {
		return
	}

	s.statusBar.SetStatus("", false)
	s.statusBar.Refresh()
}

// show must run on the Fyne goroutine.
func (s *Shell) show(page fyne.CanvasObject, sizing Sizing) {
	s.pages.Objects = []fyne.CanvasObject{page}
	s.pages.Refresh()

	s.resize(sizing == KeepSize)
}

// resize must run on the Fyne goroutine. If keepCurrentSize is true, the window
// is only ever made larger, otherwise it is set to the size of its content.
func (s *Shell) resize(keepCurrentSize bool) {
	size := s.fitSize()

	if keepCurrentSize {
		size = size.Max(s.window.Canvas().Size())
	}

	s.window.Resize(size)
}

// fitSize returns the smallest window size that shows the current page in full.
func (s *Shell) fitSize() fyne.Size {
	size := s.frame.Layout.MinSize([]fyne.CanvasObject{s.root})

	if s.window.Padded() {
		padding := 2 * theme.Padding()
		size = size.AddWidthHeight(padding, padding)
	}

	return size
}

func logStatus(statusID string, err error) {
	if err != nil {
		logger.Error(err)
	} else {
		logger.Info(translation.EnglishTranslation(statusID))
	}
}
