package docSigning

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// tokenSession is what the wizard needs from a PKCS#11 session.
// *pkcs11.PkcsModuleSession implements it; tests use a fake.
type tokenSession interface {
	ListSlots() ([]uint, []string, error)
	OpenSessionAndLogin(pin string, slotId int) error
	GetCertificates() ([]pkcs11.NamedCert, error)
	SignDigest(certId []byte, sha256digest []byte) ([]byte, error)
	CloseSession() error
}

var _ tokenSession = (*pkcs11.PkcsModuleSession)(nil)

// environment is everything the wizard takes from the outside world: the
// window, the translations and the things that block, hit hardware or show
// dialogs. The wizard gets one when it is created, and tests replace the parts
// that they need to control.
type environment struct {
	window  fyne.Window
	t       func(string, ...any) string
	vendors []pkcs11.CardVendor

	// status shows a short message to the user. May be nil.
	status func(string)

	// openSession returns a session for the module of the vendor.
	openSession func(pkcs11.CardVendor) (tokenSession, error)

	// async runs work off the UI goroutine, and then done on it. Both are
	// called once. Without this, slow token calls would freeze the UI.
	async func(work func(), done func())

	// pickFile asks the user for the file to sign, and saveFile asks where to
	// save the result. The callbacks follow the Fyne dialogs: a nil reader
	// or writer means the user cancelled.
	pickFile func(done func(fyne.URIReadCloser, error))
	saveFile func(name string, done func(fyne.URIWriteCloser, error))
}

func newEnvironment(win fyne.Window, translate func(string, ...any) string, vendors []pkcs11.CardVendor, status func(string)) *environment {
	xmlFilter := storage.NewExtensionFileFilter([]string{".xml"})

	return &environment{
		window:  win,
		t:       translate,
		vendors: vendors,
		status:  status,

		openSession: func(vendor pkcs11.CardVendor) (tokenSession, error) {
			session, err := pkcs11.GetPkcsSession(vendor)
			if err != nil {
				return nil, err
			}

			return session, nil
		},

		async: func(work func(), done func()) {
			go func() {
				work()
				fyne.Do(done)
			}()
		},

		pickFile: func(done func(fyne.URIReadCloser, error)) {
			fd := dialog.NewFileOpen(done, win)
			fd.SetFilter(xmlFilter)
			fd.Show()
		},

		saveFile: func(name string, done func(fyne.URIWriteCloser, error)) {
			fd := dialog.NewFileSave(done, win)
			fd.SetFilter(xmlFilter)
			fd.SetFileName(name)
			fd.Show()
		},
	}
}
