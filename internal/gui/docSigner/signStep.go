package docSigning

import (
	"errors"
	"io"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"github.com/ubavic/bas-celik/v2/internal/xmlsign"
)

type signStep struct {
	signBtn *widget.Button
	wrapper *fyne.Container
}

func (s *signStep) activate() *fyne.Container {
	if s.signBtn == nil {
		s.signBtn = widget.NewButton(gWizard.t("xmlSign.signFile"), s.openFile)
		s.signBtn.Importance = widget.HighImportance
	} else {
		s.signBtn.Enable()
	}

	if s.wrapper == nil {
		s.wrapper = container.New(layout.NewVBoxLayout(), s.signBtn)
	}

	return s.wrapper
}

// begin starts signing a file. The whole sequence (choosing the file, signing
// and saving the result) is one busy period: going Back in between would close
// the token session that is signing, and leave a dialog for a step that is
// gone.
func (s *signStep) begin() {
	s.signBtn.Disable()
	gWizard.beginBusy()
}

// finish ends the busy period, however the sequence ended.
func (s *signStep) finish() {
	s.signBtn.Enable()

	if gWizard == nil {
		return
	}

	gWizard.endBusy()
	gWizard.backBtn.Enable()
}

// fail reports the error and ends the busy period.
func (s *signStep) fail(err error) {
	if gWizard != nil && gWizard.onStatusMsg != nil {
		gWizard.onStatusMsg(gWizard.t("xmlSign.signError") + ": " + err.Error())
	}

	s.finish()
}

func (s *signStep) openFile() {
	s.begin()

	fd := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
		if err != nil || reader == nil {
			s.finish()
			return
		}
		defer reader.Close()

		data, readErr := io.ReadAll(reader)
		if readErr != nil {
			s.fail(readErr)
			return
		}

		s.signAsync(data, filepath.Base(reader.URI().Path()))
	}, gWizard.window)

	fd.SetFilter(storage.NewExtensionFileFilter([]string{".xml"}))
	fd.Show()
}

func (s *signStep) signAsync(xmlBytes []byte, xmlFileName string) {
	certIdx := gWizard.selectedCertIdx
	if certIdx < 0 || certIdx >= len(gWizard.certs) {
		s.fail(errors.New("no certificate selected"))
		return
	}

	cert := gWizard.certs[certIdx]
	signer := &pkcs11Signer{
		session: gWizard.session,
		certId:  cert.Id,
		cert:    cert.Certificate,
	}

	go func() {
		result, err := xmlsign.SignXMLBytes(xmlBytes, signer, cert.Certificate)
		fyne.Do(func() {
			if gWizard == nil {
				return
			}

			if err != nil {
				s.fail(err)
				return
			}

			s.saveFile(result, xmlFileName)
		})
	}()
}

func (s *signStep) saveFile(signedXML, xmlFileName string) {
	fd := dialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
		defer s.finish()

		if err != nil || writer == nil {
			return
		}
		defer writer.Close()

		if _, writeErr := writer.Write([]byte(signedXML)); writeErr != nil {
			if gWizard.onStatusMsg != nil {
				gWizard.onStatusMsg(gWizard.t("xmlSign.signError") + ": " + writeErr.Error())
			}
			return
		}

		if gWizard.onStatusMsg != nil {
			gWizard.onStatusMsg(gWizard.t("xmlSign.xmlSaved"))
		}
	}, gWizard.window)

	fd.SetFilter(storage.NewExtensionFileFilter([]string{".xml"}))
	fd.SetFileName("signed_" + xmlFileName)
	fd.Show()
}

func (s *signStep) complete() *stepError { return nil }
func (s *signStep) revert()              {}
