package main

// Lightweight self-update, modelled on Sona Windows' small update.
//
// How it works: on startup (when Settings.AutoUpdateCheck is on) and
// from the "check for updates" buttons, Ym_Bridge fetches update.json
// from the GitHub repo (UpdateManifestURL). The manifest names a
// version, release notes, and ONLY the files that changed:
//
//	{
//	  "version": "2.4.0",
//	  "notes": "what changed…",
//	  "files": [
//	    {"path": "assets/strings-ar.json",
//	     "url": "https://raw.githubusercontent.com/…/strings-ar.json",
//	     "sha256": "<hex>", "size": 1234}
//	  ],
//	  "exe": {"url": "https://…/Ym_Bridge-windows.zip",
//	          "sha256": "<hex of the zip>", "size": 3900000,
//	          "format": "zip"}
//	}
//
// Honest limits of "light" updating for a compiled Go program:
//   - Data / UI / translation files listed in "files" really do
//     update partially: only the changed files download (kilobytes),
//     each is SHA-256-verified before anything is replaced, the old
//     copy is kept as <name>.bak, and any failure rolls every file
//     back. Note the current build embeds its UI strings and icon in
//     the exe, so today there are no external data files to patch —
//     "files" becomes useful the day such files move out of the exe,
//     and the mechanism is ready and tested for that.
//   - A change to the Go code itself CANNOT be patched file-by-file:
//     the code is the exe. For that, the manifest's optional "exe"
//     entry points at a compressed new exe (zip containing one .exe,
//     gzip, or a raw exe; ~10 MB raw, less compressed). It downloads,
//     is hash-verified, the running exe is renamed to <exe>.bak
//     (Windows allows renaming a running exe), the new one takes its
//     place, and Ym_Bridge restarts itself. If the swap fails midway
//     the backup is renamed back. The .bak stays beside the exe for
//     manual rollback until the next exe update replaces it.
//   - No internet / GitHub unreachable: the automatic check fails
//     silently and the app runs exactly as before. Only a manual
//     check reports the error.
//
// Safety rules enforced here: manifest and file URLs must be HTTPS
// (loopback HTTP is allowed for tests), every download must match its
// SHA-256 (and size, when given) before it touches disk contents,
// "files" paths must stay inside the exe folder, may not overwrite
// user data (settings/notes/pairing code/transfer registry) and may
// not be executables — the exe only ever changes via the "exe" entry.

import (
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// UpdateFile is one changed data/UI/translation file in the manifest.
// Path is relative to the folder containing the exe.
type UpdateFile struct {
	Path   string `json:"path"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size,omitempty"`
}

// UpdateExe is the optional full-exe replacement (last resort, for Go
// code changes). Format is "zip" (archive holding a single .exe),
// "gzip", or "" for a raw exe. SHA256/Size describe the downloaded
// artifact itself, before any decompression.
type UpdateExe struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size,omitempty"`
	Format string `json:"format,omitempty"`
}

// UpdateManifest is the update.json document published in the repo.
type UpdateManifest struct {
	Version string       `json:"version"`
	Notes   string       `json:"notes,omitempty"`
	Files   []UpdateFile `json:"files,omitempty"`
	Exe     *UpdateExe   `json:"exe,omitempty"`
}

const (
	maxManifestBytes = 1 << 20  // 1 MiB
	maxDataFileBytes = 64 << 20 // 64 MiB per data file
	maxExeBytes      = 64 << 20 // 64 MiB downloaded artifact
	maxExeRawBytes   = 128 << 20
)

// protectedUpdatePaths are user-data files an update must never touch.
var protectedUpdatePaths = map[string]bool{
	"settings.json":    true,
	"notes.json":       true,
	"pairing-code.txt": true,
	"transfers.json":   true,
}

var executableExts = map[string]bool{
	".exe": true, ".dll": true, ".com": true, ".scr": true,
	".bat": true, ".cmd": true, ".ps1": true, ".vbs": true,
	".msi": true, ".syso": true,
}

// --- version comparison ----------------------------------------------

// parseVersion splits "v2.3.0-beta.1" into numeric core + prerelease.
func parseVersion(v string) (core []int, pre string, err error) {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if v == "" {
		return nil, "", fmt.Errorf("empty version")
	}
	if i := strings.IndexByte(v, '-'); i >= 0 {
		pre, v = v[i+1:], v[:i]
	}
	if i := strings.IndexByte(v, '+'); i >= 0 { // build metadata, ignored
		v = v[:i]
	}
	for _, part := range strings.Split(v, ".") {
		n, convErr := strconv.Atoi(part)
		if convErr != nil || n < 0 {
			return nil, "", fmt.Errorf("bad version %q", v)
		}
		core = append(core, n)
	}
	return core, pre, nil
}

// compareVersions returns -1, 0 or 1 as a is older than, equal to, or
// newer than b. Missing components count as 0 ("2.3" == "2.3.0"); a
// release is newer than its prereleases ("2.3.0" > "2.3.0-beta").
func compareVersions(a, b string) (int, error) {
	ac, ap, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	bc, bp, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < len(ac) || i < len(bc); i++ {
		var x, y int
		if i < len(ac) {
			x = ac[i]
		}
		if i < len(bc) {
			y = bc[i]
		}
		if x != y {
			if x < y {
				return -1, nil
			}
			return 1, nil
		}
	}
	switch {
	case ap == bp:
		return 0, nil
	case ap == "": // release > prerelease
		return 1, nil
	case bp == "":
		return -1, nil
	case ap < bp:
		return -1, nil
	default:
		return 1, nil
	}
}

// isNewerVersion reports whether candidate is strictly newer than current.
func isNewerVersion(candidate, current string) bool {
	c, err := compareVersions(candidate, current)
	return err == nil && c > 0
}

// --- manifest fetching / validation -----------------------------------

func checkDownloadURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("bad update URL %q", raw)
	}
	if u.Scheme == "https" {
		return nil
	}
	// Plain HTTP only for loopback (tests / local mirrors).
	host := u.Hostname()
	if u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
		return nil
	}
	return fmt.Errorf("update URL must be https: %q", raw)
}

func checkHash(h string) error {
	if len(h) != 64 {
		return fmt.Errorf("sha256 must be 64 hex chars")
	}
	if _, err := hex.DecodeString(h); err != nil {
		return fmt.Errorf("sha256 is not hex")
	}
	return nil
}

// safeUpdatePath validates a manifest file path and returns the
// cleaned slash-separated relative path.
func safeUpdatePath(p string) (string, error) {
	if p == "" || filepath.IsAbs(p) || strings.Contains(p, ":") {
		return "", fmt.Errorf("bad update path %q", p)
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("update path escapes app folder: %q", p)
	}
	if protectedUpdatePaths[strings.ToLower(clean)] {
		return "", fmt.Errorf("update may not overwrite user data %q", p)
	}
	if executableExts[strings.ToLower(filepath.Ext(clean))] {
		return "", fmt.Errorf("executables update via the exe entry, not files: %q", p)
	}
	return clean, nil
}

// validate checks the whole manifest before anything downloads.
func (m *UpdateManifest) validate() error {
	if _, _, err := parseVersion(m.Version); err != nil {
		return fmt.Errorf("manifest version: %w", err)
	}
	seen := map[string]bool{}
	for i := range m.Files {
		f := &m.Files[i]
		clean, err := safeUpdatePath(f.Path)
		if err != nil {
			return err
		}
		if seen[clean] {
			return fmt.Errorf("duplicate update path %q", f.Path)
		}
		seen[clean] = true
		f.Path = clean
		if err := checkDownloadURL(f.URL); err != nil {
			return err
		}
		if err := checkHash(f.SHA256); err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
		if f.Size < 0 || f.Size > maxDataFileBytes {
			return fmt.Errorf("%s: unreasonable size %d", f.Path, f.Size)
		}
	}
	if m.Exe != nil {
		if err := checkDownloadURL(m.Exe.URL); err != nil {
			return err
		}
		if err := checkHash(m.Exe.SHA256); err != nil {
			return fmt.Errorf("exe: %w", err)
		}
		switch m.Exe.Format {
		case "", "zip", "gzip":
		default:
			return fmt.Errorf("exe: unknown format %q", m.Exe.Format)
		}
		if m.Exe.Size < 0 || m.Exe.Size > maxExeBytes {
			return fmt.Errorf("exe: unreasonable size %d", m.Exe.Size)
		}
	}
	return nil
}

// totalDownloadSize is what the user is told before approving.
func (m *UpdateManifest) totalDownloadSize() int64 {
	var total int64
	for _, f := range m.Files {
		total += f.Size
	}
	if m.Exe != nil {
		total += m.Exe.Size
	}
	return total
}

func updateHTTPClient() *http.Client {
	return &http.Client{Timeout: 60 * time.Second}
}

// fetchManifest downloads and validates update.json.
func fetchManifest(ctx context.Context, client *http.Client, manifestURL string) (*UpdateManifest, error) {
	if err := checkDownloadURL(manifestURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", AppName+"/"+Version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("update check: HTTP %d", resp.StatusCode)
	}
	var m UpdateManifest
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxManifestBytes))
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("update manifest: %w", err)
	}
	if err := m.validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// checkForUpdate fetches the manifest and reports whether it is newer
// than the running version. Errors are returned for the manual-check
// path; the automatic startup check ignores them (silent offline).
func checkForUpdate(ctx context.Context, client *http.Client, manifestURL, current string) (m *UpdateManifest, newer bool, err error) {
	m, err = fetchManifest(ctx, client, manifestURL)
	if err != nil {
		return nil, false, err
	}
	return m, isNewerVersion(m.Version, current), nil
}

// --- verified download -------------------------------------------------

// downloadVerified streams rawURL to destPath, enforcing the expected
// size (when > 0), a hard byte cap, and the SHA-256. On any mismatch
// the partial file is removed and an error returned — destPath never
// holds unverified bytes after a failure.
func downloadVerified(ctx context.Context, client *http.Client, rawURL, wantSHA string, wantSize, capBytes int64, destPath string) error {
	if err := checkDownloadURL(rawURL); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", AppName+"/"+Version)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", rawURL, resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return err
	}
	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, hash),
		io.LimitReader(resp.Body, capBytes+1))
	closeErr := out.Close()
	fail := func(err error) error {
		_ = os.Remove(destPath)
		return err
	}
	if copyErr != nil {
		return fail(copyErr)
	}
	if closeErr != nil {
		return fail(closeErr)
	}
	if written > capBytes {
		return fail(fmt.Errorf("download larger than %d bytes", capBytes))
	}
	if wantSize > 0 && written != wantSize {
		return fail(fmt.Errorf("size mismatch: got %d, manifest says %d", written, wantSize))
	}
	if got := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(got, wantSHA) {
		return fail(fmt.Errorf("sha256 mismatch: got %s, manifest says %s", got, wantSHA))
	}
	return nil
}

// --- applying data files (partial update) ------------------------------

// applyDataFiles downloads every changed file into a staging folder,
// verifies all of them, and only then swaps them into place, keeping
// a .bak of each replaced file. If any swap fails, files already
// swapped are rolled back from their .bak (or removed if they are
// new), so the app folder is never left half-updated.
func applyDataFiles(ctx context.Context, client *http.Client, baseDir string, files []UpdateFile) error {
	if len(files) == 0 {
		return nil
	}
	staging := filepath.Join(baseDir, ".ymbridge-update")
	_ = os.RemoveAll(staging)
	defer os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0755); err != nil {
		return err
	}

	// Phase 1: download + verify everything before touching anything.
	staged := make([]string, len(files))
	for i, f := range files {
		clean, err := safeUpdatePath(f.Path)
		if err != nil {
			return err
		}
		files[i].Path = clean
		staged[i] = filepath.Join(staging, strconv.Itoa(i))
		if err := downloadVerified(ctx, client, f.URL, f.SHA256, f.Size,
			maxDataFileBytes, staged[i]); err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
	}

	// Phase 2: backup + swap, rolling back on failure.
	type swapped struct {
		dest    string
		existed bool
	}
	var done []swapped
	rollback := func() {
		for i := len(done) - 1; i >= 0; i-- {
			if done[i].existed {
				_ = os.Rename(done[i].dest+".bak", done[i].dest)
			} else {
				_ = os.Remove(done[i].dest)
			}
		}
	}
	for i, f := range files {
		dest := filepath.Join(baseDir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			rollback()
			return err
		}
		_, statErr := os.Stat(dest)
		existed := statErr == nil
		if existed {
			_ = os.Remove(dest + ".bak")
			if err := os.Rename(dest, dest+".bak"); err != nil {
				rollback()
				return fmt.Errorf("%s: backup failed: %w", f.Path, err)
			}
		}
		if err := os.Rename(staged[i], dest); err != nil {
			// Put this file's backup back, then roll back the rest.
			if existed {
				_ = os.Rename(dest+".bak", dest)
			}
			rollback()
			return fmt.Errorf("%s: install failed: %w", f.Path, err)
		}
		done = append(done, swapped{dest: dest, existed: existed})
	}
	return nil
}

// --- applying a new exe (code changes) ---------------------------------

// stageExeUpdate downloads the exe artifact, verifies it, unpacks it
// (zip/gzip/raw) to <baseDir>/Ym_Bridge.new.exe and sanity-checks the
// MZ header. Nothing running is touched yet.
func stageExeUpdate(ctx context.Context, client *http.Client, baseDir string, exe *UpdateExe) (string, error) {
	artifact := filepath.Join(baseDir, ".ymbridge-update-exe.bin")
	defer os.Remove(artifact)
	if err := downloadVerified(ctx, client, exe.URL, exe.SHA256, exe.Size,
		maxExeBytes, artifact); err != nil {
		return "", err
	}
	staged := filepath.Join(baseDir, AppName+".new.exe")
	out, err := os.Create(staged)
	if err != nil {
		return "", err
	}
	var written int64
	var unpackErr error
	switch exe.Format {
	case "zip":
		var zr *zip.ReadCloser
		if zr, unpackErr = zip.OpenReader(artifact); unpackErr == nil {
			defer zr.Close()
			var entry *zip.File
			for _, e := range zr.File {
				if strings.HasSuffix(strings.ToLower(e.Name), ".exe") {
					if entry != nil {
						unpackErr = fmt.Errorf("exe zip must contain exactly one .exe")
						break
					}
					entry = e
				}
			}
			if unpackErr == nil && entry == nil {
				unpackErr = fmt.Errorf("exe zip contains no .exe")
			}
			if unpackErr == nil {
				var rc io.ReadCloser
				if rc, unpackErr = entry.Open(); unpackErr == nil {
					written, unpackErr = io.Copy(out, io.LimitReader(rc, maxExeRawBytes+1))
					rc.Close()
				}
			}
		}
	case "gzip":
		var f *os.File
		if f, unpackErr = os.Open(artifact); unpackErr == nil {
			defer f.Close()
			var gz *gzip.Reader
			if gz, unpackErr = gzip.NewReader(f); unpackErr == nil {
				written, unpackErr = io.Copy(out, io.LimitReader(gz, maxExeRawBytes+1))
				gz.Close()
			}
		}
	default: // raw exe
		var f *os.File
		if f, unpackErr = os.Open(artifact); unpackErr == nil {
			defer f.Close()
			written, unpackErr = io.Copy(out, io.LimitReader(f, maxExeRawBytes+1))
		}
	}
	closeErr := out.Close()
	if unpackErr != nil {
		_ = os.Remove(staged)
		return "", unpackErr
	}
	if closeErr != nil {
		_ = os.Remove(staged)
		return "", closeErr
	}
	if written > maxExeRawBytes {
		_ = os.Remove(staged)
		return "", fmt.Errorf("new exe unreasonably large")
	}
	// Sanity: a Windows exe starts with "MZ".
	f, err := os.Open(staged)
	if err != nil {
		return "", err
	}
	magic := make([]byte, 2)
	_, readErr := io.ReadFull(f, magic)
	f.Close()
	if readErr != nil || string(magic) != "MZ" {
		_ = os.Remove(staged)
		return "", fmt.Errorf("downloaded file is not a Windows exe")
	}
	return staged, nil
}

// swapExe replaces currentExe with the staged new exe: the running
// exe is renamed to <exe>.bak first (allowed on Windows while it
// runs), then the staged file takes its name. On failure the backup
// is renamed back, so a working exe is always in place. The caller
// then starts the new exe and exits; the .bak remains for manual
// rollback until the next exe update.
func swapExe(currentExe, staged string) (backup string, err error) {
	backup = currentExe + ".bak"
	_ = os.Remove(backup) // previous rollback copy, superseded
	if err := os.Rename(currentExe, backup); err != nil {
		return "", fmt.Errorf("could not move current exe aside: %w", err)
	}
	if err := os.Rename(staged, currentExe); err != nil {
		if rbErr := os.Rename(backup, currentExe); rbErr != nil {
			return backup, fmt.Errorf("install failed (%v) and rollback failed (%v); restore %s manually", err, rbErr, backup)
		}
		return "", fmt.Errorf("install failed, old version restored: %w", err)
	}
	return backup, nil
}
