package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBeschaedigterImportschluesselBleibtUnveraendert(t *testing.T) {
	for _, key := range []string{"not-base64!", "YQ=="} {
		dir := t.TempDir()
		path := filepath.Join(dir, "sainfra.json")
		original := []byte(`{"version":2,"signatur_schluessel":"` + key + `","regeln_v2":[]}`)
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LadeSpeicher(dir); err == nil {
			t.Fatal("invalid key accepted")
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(original) {
			t.Fatal("source changed")
		}
	}
}
