package gui

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"regexp"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/ubavic/bas-celik/v2/card"
	"github.com/ubavic/bas-celik/v2/internal/gui/reader"
	"github.com/ubavic/bas-celik/v2/internal/gui/widgets"
	"github.com/ubavic/bas-celik/v2/internal/logger"
)

func cryptoList() {
	state.mu.Lock()
	defer state.mu.Unlock()

	if state.cryptoUi != nil {
		return
	}

	createCryptoUI()

	if state.cryptoUi != nil {
		state.shell.Show(state.cryptoUi, KeepSize)
	}
}

func createCryptoUI() {
	state.certs = nil
	state.selectedCert = -1

	state.certsSelectorButtons = nil
	var canvasObjects []fyne.CanvasObject
	var names []string
	reader.CancelReaderPoler()
	defer reader.RestartReaderPoler()
	switch c := state.cardDocument.(type) {
	case *card.Gemalto:
		if err := c.LoadCertificates(); err != nil {
			logger.Error(err)
		}
		state.certs = c.GetCertificates()
	case *card.MedicalCard:
		result := c.ReadCrypto()
		add := func(cert *x509.Certificate, name string) {
			if cert == nil {
				return
			}
			for _, existing := range state.certs {
				if cert.Equal(&existing) {
					return
				}
			}
			state.certs = append(state.certs, *cert)
			names = append(names, name)
		}
		add(result.Holder, t("crypto.holder"))
		for i, cert := range result.Signers {
			add(cert, fmt.Sprintf("%s %d", t("crypto.signer"), i+1))
		}
		var lines []string
		for i, label := range []string{t("crypto.documentData"), t("crypto.fixedData"), t("crypto.variableData"), t("crypto.adminData")} {
			status := t("crypto.unverified")
			if result.Matches[i] {
				status = t("crypto.matches")
			}
			lines = append(lines, label+" — "+status)
		}
		lines = append(lines, t("crypto.medicalScope"))
		canvasObjects = append(canvasObjects, widget.NewLabel(strings.Join(lines, "\n")))
	default:
		state.cryptoUi = nil
		state.shell.SetStatus("crypto.wrongCard", fmt.Errorf("unsupported card type"))
		return
	}
	logger.Info(fmt.Sprintf("loaded %d certificates", len(state.certs)))
	if len(state.certs) == 0 {
		spacer := `                                                     `
		spacer += spacer + spacer
		noCertFound := widget.NewLabel(spacer + "\n\n\n\n\n" + t("crypto.noCertFound") + "\n\n\n\n\n\n\n")
		noCertFound.Alignment = fyne.TextAlignCenter
		labelContainer := container.New(layout.NewCenterLayout(), noCertFound)

		canvasObjects = append(canvasObjects, labelContainer)
	} else {
		certInfoObjects, selectCert := renderCertInformationObjects()

		if len(state.certs) > 1 {
			certSelector := renderCertSelector(selectCert, names)
			canvasObjects = append(canvasObjects, certSelector)
		}

		selectCert(0)
		paintSelectedCert(0)

		canvasObjects = append(canvasObjects, certInfoObjects...)
	}

	buttons := []fyne.CanvasObject{}
	exitButton := widget.NewButtonWithIcon(t("crypto.return"), theme.NavigateBackIcon(), closeCryptoUi)
	buttons = append(buttons, exitButton, layout.NewSpacer())
	if _, ok := state.cardDocument.(*card.Gemalto); ok {
		buttons = append(buttons, widget.NewButton(t("crypto.changePin"), pinChange()))
	}

	if len(state.certs) > 0 {
		saveCertButton := widget.NewButton(t("crypto.saveCert"), saveCert)
		buttons = append(buttons, saveCertButton)
	}

	buttonBar := container.New(layout.NewHBoxLayout(), buttons...)

	canvasObjects = append(canvasObjects, layout.NewSpacer(), buttonBar)

	state.cryptoUi = container.New(layout.NewVBoxLayout(), canvasObjects...)
}

func renderCertSelector(selectCert func(int), names []string) fyne.CanvasObject {
	state.certsSelectorButtons = make([]*widget.Button, 0, len(state.certs))
	objects := make([]fyne.CanvasObject, 0, len(state.certs))

	for i, cert := range state.certs {
		name := extractCertShortName(cert.SerialNumber.String())
		if len(names) > i {
			name = names[i]
		}

		button := widget.NewButton(name, func() {
			selectCert(i)
			paintSelectedCert(i)
		})

		objects = append(objects, button)
		state.certsSelectorButtons = append(state.certsSelectorButtons, button)
	}

	renderCertSelector := container.New(layout.NewHBoxLayout(), objects...)

	return renderCertSelector
}

func paintSelectedCert(i int) {
	for j, button := range state.certsSelectorButtons {
		if i == j {
			button.Importance = widget.HighImportance
		} else {
			button.Importance = widget.LowImportance
		}

		button.Refresh()
	}
}

func renderCertInformationObjects() ([]fyne.CanvasObject, func(int)) {
	canvasObjects := []fyne.CanvasObject{}

	fieldSerNo := widgets.NewField(t("crypto.serialNumber"), "", 280)
	fieldSig := widgets.NewField(t("crypto.signatureAlgorithm"), "", 290)
	generalRow1 := container.New(layout.NewHBoxLayout(), fieldSerNo, fieldSig)
	fieldNotBefore := widgets.NewField(t("crypto.notBefore"), "", 280)
	fieldNotAfter := widgets.NewField(t("crypto.notAfter"), "", 290)
	generalRow2 := container.New(layout.NewHBoxLayout(), fieldNotBefore, fieldNotAfter)
	generalGroup := widgets.NewGroup(t("crypto.general"), generalRow1, generalRow2)

	issuerSnField := widgets.NewField("SN", "", 280)
	issuerCnField := widgets.NewField("CN", "", 290)
	issuerRow1 := container.New(layout.NewHBoxLayout(), issuerSnField, issuerCnField)
	issuerOUField := widgets.NewField("OU", "", 280)
	issuerOField := widgets.NewField("O", "", 290)
	issuerRow2 := container.New(layout.NewHBoxLayout(), issuerOUField, issuerOField)
	issuerCField := widgets.NewField("C", "", 280)
	issuerLField := widgets.NewField("L", "", 290)
	issuerRow3 := container.New(layout.NewHBoxLayout(), issuerCField, issuerLField)
	issuerGroup := widgets.NewGroup(t("crypto.issuer"), issuerRow1, issuerRow2, issuerRow3)

	subjectSnField := widgets.NewField("SN", "", 280)
	subjectCnField := widgets.NewField("CN", "", 290)
	subjectRow1 := container.New(layout.NewHBoxLayout(), subjectSnField, subjectCnField)
	subjectOUField := widgets.NewField("OU", "", 280)
	subjectOField := widgets.NewField("O", "", 290)
	subjectRow2 := container.New(layout.NewHBoxLayout(), subjectOUField, subjectOField)
	subjectCField := widgets.NewField("C", "", 280)
	subjectLField := widgets.NewField("L", "", 290)
	subjectRow3 := container.New(layout.NewHBoxLayout(), subjectCField, subjectLField)
	subjectGroup := widgets.NewGroup(t("crypto.subject"), subjectRow1, subjectRow2, subjectRow3)

	selectCert := func(index int) {
		if index >= len(state.certs) || index < 0 {
			return
		}

		state.selectedCert = index
		cert := state.certs[index]

		fieldSerNo.SetValue(cert.SerialNumber.String())
		fieldSig.SetValue(cert.SignatureAlgorithm.String())
		fieldNotAfter.SetValue(cert.NotAfter.Format("02.01.2006"))
		fieldNotBefore.SetValue(cert.NotBefore.Format("02.01.2006"))

		issuerSnField.SetValue(cert.Issuer.SerialNumber)
		issuerCnField.SetValue(cert.Issuer.CommonName)
		issuerOUField.SetValue(strings.Join(cert.Issuer.OrganizationalUnit, ","))
		issuerOField.SetValue(strings.Join(cert.Issuer.Organization, ","))
		issuerLField.SetValue(strings.Join(cert.Issuer.Locality, ","))
		issuerCField.SetValue(strings.Join(cert.Issuer.Country, ","))

		subjectSnField.SetValue(cert.Subject.SerialNumber)
		subjectCnField.SetValue(cert.Subject.CommonName)
		subjectOUField.SetValue(strings.Join(cert.Subject.OrganizationalUnit, ","))
		subjectOField.SetValue(strings.Join(cert.Subject.Organization, ","))
		subjectLField.SetValue(strings.Join(cert.Subject.Locality, ","))
		subjectCField.SetValue(strings.Join(cert.Subject.Country, ","))

		if len(cert.Subject.OrganizationalUnit)+len(cert.Subject.Organization) == 0 {
			subjectOField.Hide()
			subjectOUField.Hide()
		} else {
			subjectOField.Show()
			subjectOUField.Show()
		}
	}

	canvasObjects = append(canvasObjects, generalGroup, issuerGroup, subjectGroup)

	return canvasObjects, selectCert
}

func saveCert() {
	if state.selectedCert < 0 || state.selectedCert >= len(state.certs) {
		return
	}

	cert := state.certs[state.selectedCert]

	fDialog := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			state.shell.SetStatus("error.writingCert", fmt.Errorf("writing certificate: %w", err))
			return
		}

		if w == nil {
			return
		}

		if state.selectedCert >= len(state.certs) || state.selectedCert < 0 {
			return
		}

		pemBlock := pem.Block{
			Type:  "CERTIFICATE",
			Bytes: cert.Raw,
		}

		err = pem.Encode(w, &pemBlock)
		if err != nil {
			state.shell.SetStatus("error.writingCert", fmt.Errorf("encoding certificate: %w", err))
			return
		}

		err = w.Close()
		if err != nil {
			state.shell.SetStatus("error.writingCert", fmt.Errorf("writing certificate: %w", err))
			return
		}

		state.shell.SetStatus("ui.certSaved", nil)
	}, state.window)

	fDialog.SetFilter(storage.NewExtensionFileFilter([]string{".pem", ".crt", ".cer"}))

	lastUsedDirectoryURI := getLastUsedDirectory()
	if lastUsedDirectoryURI != nil {
		fDialog.SetLocation(lastUsedDirectoryURI)
	}

	fDialog.SetFileName(sanitizeFilename(cert.Subject.CommonName) + ".pem")
	fDialog.SetView(dialog.ListView)

	fDialog.Show()
}

func closeCryptoUi() {
	state.mu.Lock()
	state.cryptoUi = nil
	state.mu.Unlock()

	if state.documentPage != nil {
		state.shell.Show(state.documentPage, KeepSize)
	}
}

func sanitizeFilename(input string) string {
	re := regexp.MustCompile(`[ $&+,:;=?@#|'<>.^*()%!/\-\\]+`)
	filename := re.ReplaceAllString(input, "_")

	re2 := regexp.MustCompile(`_+`)
	filename = re2.ReplaceAllString(filename, "_")

	filename = strings.Trim(filename, "_")

	if filename == "" {
		filename = "cert"
	}

	return filename
}

func extractCertShortName(serialNumber string) string {
	name := ""

	if len(serialNumber) < 6 {
		name = "CERT #" + serialNumber
	} else {
		name = "CERT #" + serialNumber[0:6]
	}

	return name
}
