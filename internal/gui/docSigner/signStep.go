package docSigning

import (
	"io"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
	"github.com/ubavic/bas-celik/v2/internal/xmlsign"
)

// signStep signs files with the chosen certificate. It is the last step.
type signStep struct {
	w       *SignWizard
	session tokenSession
	cert    pkcs11.NamedCert

	signBtn *widget.Button
}

func newSignStep(w *SignWizard, session tokenSession, cert pkcs11.NamedCert) *signStep {
	s := &signStep{w: w, session: session, cert: cert}

	s.signBtn = widget.NewButton(w.t("xmlSign.signFile"), s.openFile)
	s.signBtn.Importance = widget.HighImportance

	return s
}

func (s *signStep) oneWay() bool { return false }

func (s *signStep) view() fyne.CanvasObject {
	return container.New(layout.NewVBoxLayout(), s.signBtn)
}

// enter doesn't announce readiness: there is no step after this one.
func (s *signStep) enter(_ direction) {
	s.signBtn.Enable()
}

func (s *signStep) leave(_ direction) {}

func (s *signStep) advance() *stepError { return notReady() }

// begin starts signing a file. The whole sequence (choosing the file, signing
// and saving the result) is one busy period: going Back in between would close
// the token session that is signing, and leave a dialog for a step that is
// gone.
func (s *signStep) begin() {
	s.signBtn.Disable()
	s.w.beginBusy()
}

// finish ends the busy period, however the sequence ended.
func (s *signStep) finish() {
	if !s.w.isCurrent(s) {
		return
	}

	s.signBtn.Enable()
	s.w.endBusy()
}

// fail reports the error and ends the busy period.
func (s *signStep) fail(err error) {
	if !s.w.isCurrent(s) {
		return
	}

	s.w.showStatus(s.w.t("xmlSign.signError") + ": " + err.Error())
	s.finish()
}

func (s *signStep) openFile() {
	s.begin()

	s.w.env.pickFile(func(reader fyne.URIReadCloser, err error) {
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
	})
}

func (s *signStep) signAsync(xmlBytes []byte, xmlFileName string) {
	signer := &pkcs11Signer{
		session: s.session,
		certId:  s.cert.Id,
		cert:    s.cert.Certificate,
	}

	var (
		result string
		err    error
	)

	s.w.env.async(
		func() { result, err = xmlsign.SignXMLBytes(xmlBytes, signer, s.cert.Certificate) },
		func() {
			if !s.w.isCurrent(s) {
				return
			}

			if err != nil {
				s.fail(err)
				return
			}

			s.saveFile(result, xmlFileName)
		},
	)
}

func (s *signStep) saveFile(signedXML, xmlFileName string) {
	s.w.env.saveFile("signed_"+xmlFileName, func(writer fyne.URIWriteCloser, err error) {
		defer s.finish()

		if err != nil || writer == nil {
			return
		}
		defer writer.Close()

		if _, writeErr := writer.Write([]byte(signedXML)); writeErr != nil {
			s.w.showStatus(s.w.t("xmlSign.signError") + ": " + writeErr.Error())
			return
		}

		s.w.showStatus(s.w.t("xmlSign.xmlSaved"))
	})
}
