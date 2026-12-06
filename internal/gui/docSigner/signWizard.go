package docSigning

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/ubavic/bas-celik/v2/internal/gui/widgets"
	"github.com/ubavic/bas-celik/v2/internal/logger"
	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// SignWizard guides the user through signing an XML document with a PKCS#11
// token. It shows the steps the user went through one below another, and keeps
// them on a stack; see step.
//
// All methods must be called on the UI goroutine.
type SignWizard struct {
	Panel *fyne.Container

	stepsBox *fyne.Container
	backBtn  *widget.Button
	nextBtn  *widget.Button

	env *environment

	stack  []stackEntry
	closed bool

	// ready is whether the current step can advance, as announced by it.
	// busy is set while an operation that must not be interrupted is in
	// progress (login, signing). The buttons are derived from both.
	ready bool
	busy  bool
}

type stackEntry struct {
	step step
	box  fyne.CanvasObject
}

func InitSignWizard(win fyne.Window, translate func(string, ...any) string, loadedVendors []pkcs11.CardVendor, onStatusMsg func(string)) *SignWizard {
	return newSignWizard(newEnvironment(win, translate, loadedVendors, onStatusMsg))
}

func newSignWizard(env *environment) *SignWizard {
	w := &SignWizard{env: env}

	heading := widget.NewLabel(env.t("xmlSign.title"))
	heading.TextStyle.Bold = true

	w.stepsBox = container.New(layout.NewVBoxLayout(), heading)

	w.backBtn = widget.NewButton(env.t("xmlSign.back"), w.goBack)
	w.nextBtn = widget.NewButton(env.t("xmlSign.next"), w.goNext)
	w.nextBtn.Importance = widget.HighImportance

	scroll := container.NewVScroll(w.stepsBox)
	scroll.SetMinSize(fyne.NewSize(600, 400))
	buttonRow := container.New(layout.NewHBoxLayout(), layout.NewSpacer(), w.backBtn, w.nextBtn)
	w.Panel = container.New(layout.NewVBoxLayout(), scroll, buttonRow)

	w.refreshButtons()
	w.start()

	return w
}

// Deinit closes the wizard and unloads the PKCS#11 modules.
func (w *SignWizard) Deinit() {
	w.close()
	pkcs11.Deinit()
}

// start pushes the module step. With a single module there is nothing to
// choose, so the wizard moves on from it at once. The step stays on screen,
// to tell the user which module is used, and the user can't return to it.
func (w *SignWizard) start() {
	w.push(newModuleStep(w))

	if len(w.env.vendors) == 1 {
		w.goNext() // On failure the step stays, and Next retries.
	}
}

// canGoBack tells if there is a step to return to.
func (w *SignWizard) canGoBack() bool {
	n := len(w.stack)
	if n < 2 {
		return false
	}

	return !w.stack[n-2].step.oneWay()
}

func (w *SignWizard) t(key string, args ...any) string {
	return w.env.t(key, args...)
}

// showStatus shows a message to the user.
func (w *SignWizard) showStatus(msg string) {
	if w.env.status != nil {
		w.env.status(msg)
	}
}

// report logs the error of a step and tells the user about it.
func (w *SignWizard) report(err *stepError) {
	if err.err != nil {
		logger.Error(err.err)
	}

	if err.msg != "" {
		w.showStatus(w.t(err.msg))
	}
}

// current returns the step the user is on, or nil if there is none.
func (w *SignWizard) current() step {
	if len(w.stack) == 0 {
		return nil
	}

	return w.stack[len(w.stack)-1].step
}

// isCurrent is used by the late callbacks of background work to find out
// that the step they belong to was left, or that the wizard was closed
// meanwhile.
func (w *SignWizard) isCurrent(s step) bool {
	return w.current() == s
}

// setReady is called by the current step to announce if it can advance.
func (w *SignWizard) setReady(ready bool) {
	w.ready = ready
	w.refreshButtons()
}

// beginBusy marks the start of an operation that the user must not navigate
// away from: Back and Next are disabled, and goBack and goNext ignore any
// attempt to use them until endBusy. Navigating away would, for example, close
// the token session that a signature is being made with.
func (w *SignWizard) beginBusy() {
	w.busy = true
	w.refreshButtons()
}

func (w *SignWizard) endBusy() {
	w.busy = false
	w.refreshButtons()
}

// refreshButtons derives the buttons from the state of the wizard.
func (w *SignWizard) refreshButtons() {
	setEnabled(w.backBtn, !w.busy && w.canGoBack())
	setEnabled(w.nextBtn, !w.busy && w.ready)
}

func setEnabled(btn *widget.Button, enabled bool) {
	if enabled {
		btn.Enable()
	} else {
		btn.Disable()
	}
}

// push makes next the current step. The step that was current stays on screen.
func (w *SignWizard) push(next step) {
	if w.closed {
		return
	}

	if prev := w.current(); prev != nil {
		prev.leave(forward)
	}

	spacer := widgets.NewSpacer()
	spacer.SetMinWidth(30)
	box := container.New(layout.NewVBoxLayout(), next.view(), spacer)

	w.stack = append(w.stack, stackEntry{next, box})
	w.stepsBox.Add(box)

	w.enterCurrent(forward)
}

// enterCurrent lets the top step know that it is current.
func (w *SignWizard) enterCurrent(from direction) {
	w.ready = false
	w.current().enter(from)
	w.refreshButtons()
	w.stepsBox.Refresh()
}

func (w *SignWizard) goBack() {
	if w.busy || !w.canGoBack() {
		return
	}

	last := w.stack[len(w.stack)-1]
	w.stack = w.stack[:len(w.stack)-1]

	last.step.leave(backward)
	w.stepsBox.Remove(last.box)

	w.enterCurrent(backward)
}

func (w *SignWizard) goNext() {
	cur := w.current()
	if cur == nil || w.busy || !w.ready {
		return
	}

	// A non-nil error always means "stay on this step".
	if err := cur.advance(); err != nil {
		w.report(err)
	}
}

// close ends the wizard: every step, starting with the current one, is told to
// release what it holds. Late callbacks of background work find no current
// step and do nothing.
func (w *SignWizard) close() {
	w.closed = true

	for len(w.stack) > 0 {
		last := w.stack[len(w.stack)-1]
		w.stack = w.stack[:len(w.stack)-1]
		last.step.leave(closing)
	}

	w.ready = false
	w.refreshButtons()
}
