package main

// Where Ym_Bridge keeps its own state. joe's rule: nothing beside
// the exe and nothing on the Desktop — a user who drops the exe on
// the Desktop must not find notes.json / settings.json /
// pairing-code.txt / transfers.json appearing next to it. State
// lives in the per-user config folder instead:
//
//	Windows: %AppData%\Ym_Bridge        (os.UserConfigDir)
//	Linux:   ~/.config/Ym_Bridge
//
// %AppData% (roaming) rather than %LocalAppData%: the files are
// small (settings, history, pairing code, transfer registry) and
// belong to the user profile, so they follow the user and survive
// the exe being moved or replaced by an update. Received files
// still land in ~/Downloads/Ym_Bridge as before.
//
// Older builds kept state beside the exe; migrateLegacyState moves
// those files into the data folder on first run of a new build and
// removes the old copies, so the Desktop ends up clean and no
// history/settings/pairing code is lost.

import (
	"os"
	"path/filepath"
)

// stateFileNames are the app's own data files (never user files).
var stateFileNames = []string{
	"notes.json",
	"settings.json",
	"pairing-code.txt",
	"transfers.json",
}

// dataDir returns (and creates) the per-user data folder. It falls
// back to a Ym_Bridge folder in the home directory, and only in the
// worst case to the exe folder, so the app always starts.
func dataDir() string {
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		dir := filepath.Join(cfg, AppName)
		if os.MkdirAll(dir, 0755) == nil {
			return dir
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dir := filepath.Join(home, "."+AppName)
		if os.MkdirAll(dir, 0755) == nil {
			return dir
		}
	}
	return exeDir()
}

// migrateLegacyState moves state files left beside the exe by older
// builds into dir. A file already present in dir wins (it is the
// current one); the legacy copy is removed either way once the data
// folder copy is safely in place, so nothing is left beside the exe.
// Copying is byte-exact and verified by size before the old file is
// removed; on any error the old file is left untouched.
func migrateLegacyState(dir string) {
	migrateLegacyStateFrom(exeDir(), dir)
}

func migrateLegacyStateFrom(legacy, dir string) {
	if legacy == dir {
		return
	}
	for _, name := range stateFileNames {
		oldPath := filepath.Join(legacy, name)
		newPath := filepath.Join(dir, name)
		oldInfo, err := os.Stat(oldPath)
		if err != nil || oldInfo.IsDir() {
			continue
		}
		if _, err := os.Stat(newPath); err == nil {
			// Current copy exists; the beside-the-exe one is a
			// stale leftover from an older build.
			_ = os.Remove(oldPath)
			continue
		}
		data, err := os.ReadFile(oldPath)
		if err != nil {
			continue
		}
		tmp := newPath + ".migrating"
		if err := os.WriteFile(tmp, data, 0600); err != nil {
			continue
		}
		if info, err := os.Stat(tmp); err != nil || info.Size() != oldInfo.Size() {
			_ = os.Remove(tmp)
			continue
		}
		if err := os.Rename(tmp, newPath); err != nil {
			_ = os.Remove(tmp)
			continue
		}
		_ = os.Remove(oldPath)
	}
	// A settings temp file from an interrupted save is pure clutter.
	_ = os.Remove(filepath.Join(legacy, "settings.json.tmp"))
}
