package gui

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/ubavic/bas-celik/v2/internal/gui/widgets"
)

func newTestShell(t *testing.T, style ShellLayout) (*Shell, fyne.Window) {
	t.Helper()

	app := test.NewApp()
	t.Cleanup(app.Quit)

	window := app.NewWindow("test")

	return NewShell(window, style, true, func() {}), window
}

// shownPage returns the page the shell currently shows, and fails the test if
// the page host does not hold exactly one page.
func shownPage(t *testing.T, s *Shell) fyne.CanvasObject {
	t.Helper()

	if len(s.pages.Objects) != 1 {
		t.Fatalf("expected exactly one page, got %d", len(s.pages.Objects))
	}

	return s.pages.Objects[0]
}

func contains(objects []fyne.CanvasObject, object fyne.CanvasObject) bool {
	for _, o := range objects {
		if o == object {
			return true
		}
	}

	return false
}

func TestNewShellShowsEmptyStartPage(t *testing.T) {
	s, window := newTestShell(t, LayoutCentered)

	if shownPage(t, s) != s.startPage {
		t.Error("a new shell should show the start page")
	}

	if window.Content() != s.frame {
		t.Error("the shell should be the content of the window")
	}
}

func TestShellLayouts(t *testing.T) {
	t.Run("centered", func(t *testing.T) {
		s, _ := newTestShell(t, LayoutCentered)

		// The status bar is embedded by the pages themselves in this layout.
		if contains(s.root.Objects, s.statusBar) {
			t.Error("centered layout should not contain the status bar")
		}

		if len(s.root.Objects) != 3 {
			t.Fatalf("expected spacer, column, spacer; got %d objects", len(s.root.Objects))
		}

		column, ok := s.root.Objects[1].(*fyne.Container)
		if !ok {
			t.Fatalf("expected the middle object to be the column, got %T", s.root.Objects[1])
		}

		if !contains(column.Objects, s.toolbar) || !contains(column.Objects, s.pages) {
			t.Error("the column should contain the toolbar and the pages")
		}
	})

	t.Run("full", func(t *testing.T) {
		s, _ := newTestShell(t, LayoutFull)

		if !contains(s.root.Objects, s.toolbar) ||
			!contains(s.root.Objects, s.pages) ||
			!contains(s.root.Objects, s.statusBar) {
			t.Error("full layout should contain the toolbar, the pages and the status bar")
		}
	})
}

func TestShellShowReplacesPage(t *testing.T) {
	s, _ := newTestShell(t, LayoutCentered)

	first := widget.NewLabel("first")
	second := widget.NewLabel("second")

	s.Show(first, KeepSize)
	if shownPage(t, s) != first {
		t.Fatal("first page is not shown")
	}

	s.Show(second, KeepSize)
	if shownPage(t, s) != second {
		t.Fatal("second page did not replace the first one")
	}
}

func TestShellShowBuilt(t *testing.T) {
	s, _ := newTestShell(t, LayoutCentered)

	built := widget.NewLabel("built")
	calls := 0

	s.ShowBuilt(func() fyne.CanvasObject {
		calls++
		return built
	}, KeepSize)

	if calls != 1 {
		t.Errorf("expected the builder to run once, ran %d times", calls)
	}

	if shownPage(t, s) != built {
		t.Error("the built page is not shown")
	}
}

func TestShellShowStart(t *testing.T) {
	s, _ := newTestShell(t, LayoutCentered)

	s.Show(widget.NewLabel("something else"), KeepSize)
	s.ShowStart("some.status", "some explanation", nil)

	if shownPage(t, s) != s.startPage {
		t.Error("ShowStart should bring the start page back")
	}
}

func TestShellShowUnknownCardReusesPage(t *testing.T) {
	s, _ := newTestShell(t, LayoutCentered)

	s.ShowUnknownCard("3B 00", nil)

	first, ok := shownPage(t, s).(*widgets.UnknownCardPage)
	if !ok {
		t.Fatalf("expected the unknown card page, got %T", shownPage(t, s))
	}

	s.ShowStart("some.status", "", nil)
	s.ShowUnknownCard("3B 11", nil)

	if shownPage(t, s) != first {
		t.Error("the unknown card page should be created once and reused")
	}
}

func TestShellSettingsCoverAndRestoreContent(t *testing.T) {
	s, _ := newTestShell(t, LayoutCentered)

	settings := widget.NewLabel("settings")

	s.ShowSettings(settings)
	if len(s.frame.Objects) != 1 || s.frame.Objects[0] != settings {
		t.Fatal("the settings should cover the whole window content")
	}

	// Pages keep changing while the settings are open.
	page := widget.NewLabel("page")
	s.Show(page, KeepSize)

	s.CloseSettings()
	if len(s.frame.Objects) != 1 || s.frame.Objects[0] != s.root {
		t.Fatal("CloseSettings should bring the normal content back")
	}

	if shownPage(t, s) != page {
		t.Error("the page shown while the settings were open should be visible again")
	}
}

func TestShellStatus(t *testing.T) {
	s, _ := newTestShell(t, LayoutFull)

	s.SetStatusText("saved", false)
	if got := s.statusBar.GetStatus(); got != "saved" {
		t.Errorf("expected status %q, got %q", "saved", got)
	}

	s.SetTimedStatusError("some.key", nil)
	if got := s.statusBar.GetStatus(); got != "saved" {
		t.Errorf("a nil error should not change the status, got %q", got)
	}
}

func TestShellClearStatusIf(t *testing.T) {
	s, _ := newTestShell(t, LayoutFull)

	s.SetStatusText("newer message", false)

	s.clearStatusIf("older message")
	if got := s.statusBar.GetStatus(); got != "newer message" {
		t.Fatalf("a timer for an older message must not clear a newer one, status is %q", got)
	}

	s.clearStatusIf("newer message")
	if got := s.statusBar.GetStatus(); got != "" {
		t.Fatalf("expected the status to be cleared, got %q", got)
	}
}

func TestShellSizing(t *testing.T) {
	s, window := newTestShell(t, LayoutCentered)

	// Grow the window well beyond the size a small page needs.
	large := fyne.NewSize(1200, 900)
	window.Resize(large)

	// KeepSize must leave the window exactly as it is, however often it is used.
	// (It once lost the width of the window padding on every call, which made the
	// window shrink a little with each progress page.)
	for i := 0; i < 3; i++ {
		s.Show(widget.NewLabel("small"), KeepSize)

		if got := window.Canvas().Size(); got != large {
			t.Fatalf("KeepSize call %d changed the window size from %v to %v", i+1, large, got)
		}
	}

	// FitContent shrinks the window to what the page needs: its content minimum
	// plus the padding of the canvas.
	s.Show(widget.NewLabel("small"), FitContent)

	padding := 2 * theme.Padding()
	want := window.Content().MinSize().AddWidthHeight(padding, padding)
	fitted := window.Canvas().Size()

	if fitted != want {
		t.Fatalf("FitContent should size the window to %v, got %v", want, fitted)
	}

	if fitted.Width >= large.Width || fitted.Height >= large.Height {
		t.Fatalf("FitContent should shrink the window, size is %v", fitted)
	}

	// Progress pages that follow must not shrink the fitted window any further.
	for i := 0; i < 3; i++ {
		s.Show(widget.NewLabel("small"), KeepSize)

		if got := window.Canvas().Size(); got != fitted {
			t.Fatalf("KeepSize call %d changed the fitted window size from %v to %v", i+1, fitted, got)
		}
	}

	// A page that needs more room makes the window grow, also with KeepSize.
	huge := canvas.NewRectangle(color.Black)
	huge.SetMinSize(fyne.NewSize(1500, 1000))

	s.Show(huge, KeepSize)

	if got := window.Canvas().Size(); got.Width < 1500 || got.Height < 1000 {
		t.Fatalf("KeepSize must grow the window for a larger page, size is %v", got)
	}
}
