package gui

import (
	"errors"

	docSigning "github.com/ubavic/bas-celik/v2/internal/gui/docSigner"
	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

func startXmlSigningUI() {
	preferences := state.app.Preferences()
	modulePaths := getValidModulePaths(preferences)

	loadedVendors, err := pkcs11.LoadModules(modulePaths)

	if len(loadedVendors) == 0 {
		if err == nil {
			err = errors.New("no module path is set")
		}
		state.shell.ShowStart("xmlSign.noModules", t("xmlSign.noModulesExplanation"), err)

		state.window.SetOnClosed(func() {
			pkcs11.Deinit()
		})
		state.window.ShowAndRun()
		return
	}

	w := docSigning.InitSignWizard(state.window, t, loadedVendors, state.shell.SetTimedStatus)
	state.window.SetOnClosed(w.Deinit)

	state.shell.Show(w.Panel, FitContent)
	state.window.ShowAndRun()
}
