package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Legacy state beside the exe (e.g. on the Desktop) must move into
// the data folder byte-exact and disappear from beside the exe; a
// file already in the data folder wins and the stale copy is removed.
func TestMigrateLegacyState(t *testing.T) {
	legacy := t.TempDir()
	dir := t.TempDir()
	files := map[string]string{
		"notes.json":       `[{"text":"hi"}]`,
		"settings.json":    `{"theme":"dark"}`,
		"pairing-code.txt": "ABC123",
		"transfers.json":   `{}`,
		"settings.json.tmp": "clutter",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(legacy, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	// settings.json already current in the data folder.
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"theme":"light"}`), 0644); err != nil {
		t.Fatal(err)
	}
	migrateLegacyStateFrom(legacy, dir)
	for _, name := range stateFileNames {
		if _, err := os.Stat(filepath.Join(legacy, name)); !os.IsNotExist(err) {
			t.Errorf("%s still beside the exe", name)
		}
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s missing from data folder: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(legacy, "settings.json.tmp")); !os.IsNotExist(err) {
		t.Error("settings.json.tmp clutter not removed")
	}
	got, _ := os.ReadFile(filepath.Join(dir, "notes.json"))
	if string(got) != files["notes.json"] {
		t.Errorf("notes.json migrated as %q", got)
	}
	got, _ = os.ReadFile(filepath.Join(dir, "settings.json"))
	if string(got) != `{"theme":"light"}` {
		t.Errorf("current settings overwritten by legacy copy: %q", got)
	}
	// Idempotent: a second run changes nothing and does not error.
	migrateLegacyStateFrom(legacy, dir)
}
