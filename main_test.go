package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSettingsCreatesVersionedINI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.ini")

	loadSettings(path)

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "version="+appVersion+"\n") {
		t.Fatalf("generated settings file does not contain version %s", appVersion)
	}
}
