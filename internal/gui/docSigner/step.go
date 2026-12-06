package docSigning

import "fyne.io/fyne/v2"

type direction int

const (
	forward direction = iota
	backward
	closing
)

// step is one stage of the wizard. The wizard keeps the steps the user went
// through on a stack and shows them one below another; only the top one is
// current and interactive.
type step interface {
	// view returns the widgets of the step. It is called once, before the
	// first enter.
	view() fyne.CanvasObject

	// enter makes the step current: it enables the controls and announces
	// whether Next can be used (wizard.setReady). The wizard marks Next as
	// not ready before every enter.
	enter(from direction)

	// leave ends the period in which the step is current. After
	// forward it only has to freeze the controls; after backward and closing
	// it must also release what it holds.
	leave(to direction)

	// advance is called when the user uses Next. It pushes the following step,
	// either right away or later, when background work finishes, or it returns
	// an error and the wizard stays where it is.
	advance() *stepError

	// oneWay reports whether the user can't return to the step once they
	// moved on from it. The step stays on screen, but Back is not offered on
	// the step that follows. Most steps return false.
	oneWay() bool
}

// stepError describes why a step could not advance.
type stepError struct {
	msg string
	err error
}

// notReady is returned by steps that can't advance yet, silently.
func notReady() *stepError { return &stepError{} }
