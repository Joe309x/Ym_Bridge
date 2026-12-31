package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsDefaultsAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := loadSettings(dir) // no file yet
	if s != defaultSettings() {
		t.Fatalf("missing file should give defaults, got %+v", s)
	}
	s.Theme = "dark"
	s.Language = "en"
	s.SaveDir = filepath.Join(dir, "received")
	s.CloseToTray = false
	s.AutoUpdateCheck = false
	if err := s.save(dir); err != nil {
		t.Fatal(err)
	}
	got := loadSettings(dir)
	if got != s {
		t.Fatalf("round trip = %+v, want %+v", got, s)
	}
	// Explicit false must survive (defaults must not override the file).
	if got.CloseToTray || got.AutoUpdateCheck {
		t.Error("explicit false settings were lost")
	}
	if got.MinimizeToTray {
		t.Error("minimize-to-tray should default off (close/minimise stay visible)")
	}
}

func TestSettingsCorruptAndUnknownValues(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(settingsPath(dir), []byte("{not json"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := loadSettings(dir); got != defaultSettings() {
		t.Fatalf("corrupt file should give defaults, got %+v", got)
	}
	if err := os.WriteFile(settingsPath(dir),
		[]byte(`{"theme":"neon","language":"fr","closeToTray":false}`), 0644); err != nil {
		t.Fatal(err)
	}
	got := loadSettings(dir)
	if got.Theme != "light" || got.Language != "ar" {
		t.Errorf("unknown theme/language not clamped: %+v", got)
	}
	if got.CloseToTray {
		t.Error("explicit closeToTray=false not honoured")
	}
	if !got.AutoUpdateCheck {
		t.Error("absent autoUpdateCheck should default to true")
	}
}

func TestStringsTablesComplete(t *testing.T) {
	// Every field must be filled in both languages, or the UI would
	// show blanks after switching.
	for name, s := range map[string]uiStrings{"ar": stringsAR, "en": stringsEN} {
		fields := []string{
			s.Title, s.Waiting, s.Connected, s.ScanQR, s.History, s.Preview,
			s.Copy, s.SendText, s.AttachFiles, s.OpenSettings,
			s.OpenAbout, s.Back, s.ToggleOn, s.ToggleOff,
			s.SettingsTitle, s.SecLanguage, s.RowLanguage,
			s.SecAppearance, s.RowTheme, s.SecSaveDir, s.RowSaveDir,
			s.SecBackground, s.CloseToTray, s.CloseToTrayDesc,
			s.MinimizeToTray, s.MinimizeToTrayDesc, s.SecUpdates,
			s.AutoUpdateCheck, s.AutoUpdateDesc, s.RowCheckUpdate,
			s.CheckUpdates, s.UpdateAvailable, s.AboutTitle,
			s.AboutVersion, s.AboutDesc, s.AboutDeveloper,
			s.AboutLicenseTitle, s.AboutRepo, s.OpenRepo,
			s.TrayShow, s.TrayExit, s.TransferActiveWarn,
		}
		for i, f := range fields {
			if f == "" {
				t.Errorf("%s strings field %d is empty", name, i)
			}
		}
	}
	if stringsFor("en").OpenSettings != "Settings" || stringsFor("ar").OpenSettings != "الإعدادات" {
		t.Error("stringsFor picks the wrong table")
	}
	if stringsFor("whatever").OpenSettings != "الإعدادات" {
		t.Error("unknown language should fall back to Arabic")
	}
	// The back arrow points towards the start side: right in
	// Arabic RTL, left in English.
	if stringsFor("ar").Back != "→ رجوع" || stringsFor("en").Back != "← Back" {
		t.Error("back button arrow does not follow the language direction")
	}
}

func TestSettingsOldFileCloseQuitsAll(t *testing.T) {
	dir := t.TempDir()
	// Old-style file with tray hiding on and no marker: forced off once.
	if err := os.WriteFile(settingsPath(dir),
		[]byte(`{"closeToTray":true,"minimizeToTray":true}`), 0644); err != nil {
		t.Fatal(err)
	}
	got := loadSettings(dir)
	if got.CloseToTray || got.MinimizeToTray {
		t.Errorf("old settings should migrate to close-quits-all: %+v", got)
	}
	// After the user opts back in and saves, the choice sticks.
	got.CloseToTray = true
	if err := got.save(dir); err != nil {
		t.Fatal(err)
	}
	if again := loadSettings(dir); !again.CloseToTray {
		t.Error("explicit opt-in to tray hiding was lost")
	}
}
