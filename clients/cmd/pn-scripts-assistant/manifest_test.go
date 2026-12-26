package main

import (
	"bytes"
	"os"
	"testing"
)

// The Windows program carries its manifest: drawn for the scale of each
// screen, and no administrator asked for. After a change of windows.manifest
// run go generate here.
func TestTheWindowsProgramCarriesItsManifest(t *testing.T) {
	text, err := os.ReadFile("windows.manifest")
	if err != nil {
		t.Fatal(err)
	}

	built, err := os.ReadFile("rsrc_windows_amd64.syso")
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Contains(built, text) {
		t.Error("rsrc_windows_amd64.syso holds another manifest: run go generate")
	}

	for _, want := range []string{">true/pm</dpiAware>", ">PerMonitorV2, PerMonitor</dpiAwareness>", `level="asInvoker"`} {
		if !bytes.Contains(text, []byte(want)) {
			t.Errorf("the manifest does not say %s", want)
		}
	}
}
