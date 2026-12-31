package main

// Persistent Windows-GUI settings, stored as settings.json in the
// per-user data folder (%AppData%\Ym_Bridge on Windows, see
// datadir.go) — never beside the exe. Every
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
// A missing/corrupt file yields the defaults (light, Arabic,
// Downloads/Ym_Bridge). Closing the window quits the whole program
// (server + tray) by default — joe's rule, so nobody is left with a
// hidden background copy they cannot find. Hide-to-tray stays
// available as an opt-in in Settings.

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
	// CloseDefaultsV2 marks settings saved after the close-quits-all
	// default change; older files get tray-hiding forced off once.
	CloseDefaultsV2 bool `json:"closeDefaultsV2,omitempty"`
	// WelcomeSeen hides the first-run pairing guide after it is
	// dismissed once; it stays reopenable from About.
	WelcomeSeen bool `json:"welcomeSeen,omitempty"`
}

func defaultSettings() Settings {
	return Settings{
		Theme:           "light",
		Language:        "ar",
		CloseToTray:     false,
		MinimizeToTray:  false,
		AutoUpdateCheck: true,
		CloseDefaultsV2: true,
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
	s.CloseDefaultsV2 = false // only the file can prove it is new-style
	if data, err := os.ReadFile(settingsPath(dir)); err == nil {
		_ = json.Unmarshal(data, &s) // corrupt file -> keep defaults
	}
	if !s.CloseDefaultsV2 {
		// Pre-2.3.0 settings (or none): closing must quit everything
		// until the user opts into tray-hiding in Settings, which
		// saves the marker.
		s.CloseToTray = false
		s.MinimizeToTray = false
		s.CloseDefaultsV2 = true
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
