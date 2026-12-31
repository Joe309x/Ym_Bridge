package main

// Persistent Windows-GUI settings, stored as settings.json beside the
// executable (same folder as notes.json / pairing-code.txt). Every
// field here is wired to real behaviour in gui_windows.go /
// gui_settings_windows.go — nothing is decorative:
//
//	Theme           "light" | "dark"      -> palette in applyColors
//	Language        "ar" | "en"           -> uiStrings + RTL on/off
//	SaveDir         "" = default folder   -> FileStore.saveDir (live)
//	CloseToTray     close hides to tray   -> tray Closing handler
//	MinimizeToTray  minimise hides to tray-> SizeChanged handler
//	AutoUpdateCheck check update.json     -> update.go, on startup
//
// A missing/corrupt file yields the defaults (the pre-settings
// behaviour: light, Arabic, Downloads/Ym_Bridge, tray on), so an old
// install upgrades without any visible change.

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type Settings struct {
	Theme           string `json:"theme"`
	Language        string `json:"language"`
	SaveDir         string `json:"saveDir,omitempty"`
	CloseToTray     bool   `json:"closeToTray"`
	MinimizeToTray  bool   `json:"minimizeToTray"`
	AutoUpdateCheck bool   `json:"autoUpdateCheck"`
}

func defaultSettings() Settings {
	return Settings{
		Theme:           "light",
		Language:        "ar",
		CloseToTray:     true,
		MinimizeToTray:  true,
		AutoUpdateCheck: true,
	}
}

func settingsPath(dir string) string {
	return filepath.Join(dir, "settings.json")
}

// normalize clamps unknown values back to the defaults so a hand-edited
// or half-written file can never put the GUI in a broken state.
func (s *Settings) normalize() {
	if s.Theme != "dark" {
		s.Theme = "light"
	}
	if s.Language != "en" {
		s.Language = "ar"
	}
}

// loadSettings reads settings.json from dir. Defaults are pre-filled
// before unmarshalling, so keys absent from the file keep their
// default while explicit false values in the file are honoured.
func loadSettings(dir string) Settings {
	s := defaultSettings()
	if data, err := os.ReadFile(settingsPath(dir)); err == nil {
		_ = json.Unmarshal(data, &s) // corrupt file -> keep defaults
	}
	s.normalize()
	return s
}

// save writes settings.json atomically (temp file + rename) so a crash
// mid-write cannot leave a truncated file behind.
func (s Settings) save(dir string) error {
	s.normalize()
	data, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	tmp := settingsPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0644); err != nil {
		return err
	}
	return os.Rename(tmp, settingsPath(dir))
}
