// File transfer protocol (phone <-> laptop), all streaming so files of
// any size work without loading them into memory:
//
//	Every request carries the pairing code in the X-TB-Code header;
//	a wrong/missing code gets 401.
//
//	Phone -> laptop (resumable upload):
//	  GET  /upload/status?id=<transferId>
//	       -> {"received":N}  bytes already stored for this transfer
//	  POST /upload?id&name&size&mime&offset   raw body, appended to a
//	       .part file. offset must equal the stored byte count, else
//	       409 {"received":N}. Cancelling just drops the connection;
//	       whatever arrived stays in the .part for the next resume.
//	       -> {"received":N}  new stored byte count
//	  POST /upload/complete?id&name&size&mime&sha256
//	       Verifies size + SHA-256 (streaming), moves the .part into
//	       the save folder under a unique safe name, registers the
//	       transfer, adds a kind=file note (from=phone) and syncs.
//	       -> {"ok":true}   (idempotent: repeating after success is ok)
//
//	Laptop -> phone:
//	  Attaching files in the laptop UI registers them and immediately
//	  syncs a kind=file note (from=laptop) per file. The phone then
//	  fetches bytes with:
//	  GET  /download?id=<transferId>   Range supported (206), so an
//	       interrupted download resumes where it stopped.
package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Progress is one transfer update for the laptop UI.
type Progress struct {
	ID       string
	Name     string
	Dir      string // "up" (phone -> laptop) or "down" (laptop -> phone)
	Done     int64  // bytes transferred so far (upload: stored total)
	Total    int64  // full size (download: this response's byte count)
	Finished bool
	Err      string
}

// FileRecord is the persisted transferId -> path registry entry, so
// opening/downloading a file note keeps working after a restart.
type FileRecord struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Mime string `json:"mime,omitempty"`
}

type FileStore struct {
	hub      *Hub
	code     string
	dirMu    sync.RWMutex // guards saveDir/partsDir (Settings can change them live)
	saveDir  string
	partsDir string
	regPath  string

	mu      sync.Mutex
	records map[string]FileRecord
	locks   map[string]*sync.Mutex // per-transfer upload lock

	onProgress func(Progress)
}

// resolveSaveDir picks ~/Downloads/Ym_Bridge, falling back to a
// Received folder inside the data folder when Downloads is unusable
// (never beside the exe / on the Desktop).
// (Files received by older builds stay in Downloads/TextBridge; the
// transfer registry keeps their absolute paths, so they still open
// and download fine.)
func resolveSaveDir(dataDir string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dir := filepath.Join(home, "Downloads", "Ym_Bridge")
		if os.MkdirAll(dir, 0755) == nil {
			return dir
		}
	}
	dir := filepath.Join(dataDir, "Received")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

func newFileStore(dataDir, saveDir, code string, hub *Hub) *FileStore {
	fs := &FileStore{
		hub:      hub,
		code:     code,
		saveDir:  saveDir,
		partsDir: filepath.Join(saveDir, ".parts"),
		regPath:  filepath.Join(dataDir, "transfers.json"),
		records:  map[string]FileRecord{},
		locks:    map[string]*sync.Mutex{},
	}
	_ = os.MkdirAll(fs.currentPartsDir(), 0755)
	if data, err := os.ReadFile(fs.regPath); err == nil {
		_ = json.Unmarshal(data, &fs.records)
		if fs.records == nil {
			fs.records = map[string]FileRecord{}
		}
	}
	return fs
}

func (fs *FileStore) saveRegistryLocked() {
	data, _ := json.MarshalIndent(fs.records, "", " ")
	_ = os.WriteFile(fs.regPath, data, 0644)
}

func (fs *FileStore) register(id string, rec FileRecord) {
	fs.mu.Lock()
	fs.records[id] = rec
	fs.saveRegistryLocked()
	fs.mu.Unlock()
}

func (fs *FileStore) unregister(id string) {
	fs.mu.Lock()
	if _, ok := fs.records[id]; ok {
		delete(fs.records, id)
		fs.saveRegistryLocked()
	}
	fs.mu.Unlock()
}

// lookup returns the record for a transferId (for open/download).
func (fs *FileStore) lookup(id string) (FileRecord, bool) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	rec, ok := fs.records[id]
	return rec, ok
}

// lockTransfer serialises uploads/completes of one transferId while
// letting different files transfer in parallel.
func (fs *FileStore) lockTransfer(id string) func() {
	fs.mu.Lock()
	l, ok := fs.locks[id]
	if !ok {
		l = &sync.Mutex{}
		fs.locks[id] = l
	}
	fs.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func (fs *FileStore) report(p Progress) {
	if fs.onProgress != nil {
		fs.onProgress(p)
	}
}

// Attach registers laptop files for download and syncs one kind=file
// note per file immediately. The original path is served as-is (no
// copy, so attaching a huge video is instant); the registry persists
// the path so downloads/open keep working after a restart.
func (fs *FileStore) Attach(paths []string) (notes []Note, errs []error) {
	for _, path := range paths {
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		info, err := os.Stat(abs)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(path), err))
			continue
		}
		if info.IsDir() {
			errs = append(errs, fmt.Errorf("%s: مجلد مش ملف", filepath.Base(path)))
			continue
		}
		id := newID() + newID()
		name := filepath.Base(abs)
		mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		fs.register(id, FileRecord{Path: abs, Name: name, Size: info.Size(), Mime: mimeType})
		note := fs.hub.addNote(Note{
			Kind: "file", From: "laptop", FileName: name,
			Size: info.Size(), Mime: mimeType, TransferID: id,
		})
		notes = append(notes, note)
	}
	return notes, errs
}

// ---- helpers ----

func validTransferID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

var windowsReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// safeName turns an untrusted file name into a plain base name that
// cannot escape the save folder: path separators (both kinds), drive
// letters, traversal, Windows-illegal characters and reserved device
// names are all neutralised.
func safeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		if r < 32 || strings.ContainsRune(`<>:"|?*`, r) {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	name = strings.Trim(b.String(), " .")
	if name == "" {
		return "file"
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if windowsReserved[strings.ToUpper(stem)] {
		name = "_" + name
		stem = "_" + stem
	}
	// Cap the length (keeping the extension) for filesystem limits.
	if runes := []rune(name); len(runes) > 180 {
		keep := 180 - len([]rune(ext))
		if keep < 1 {
			keep = 1
		}
		stemRunes := []rune(stem)
		if len(stemRunes) > keep {
			stemRunes = stemRunes[:keep]
		}
		name = strings.Trim(string(stemRunes), " .") + ext
		if name == ext {
			name = "file" + ext
		}
	}
	return name
}

// uniquePath returns dir/name, or "name (1).ext", "name (2).ext", ...
// when taken — an existing file is never overwritten. Caller must hold
// a lock that serialises finalisation (the per-transfer lock plus the
// registry mutex usage in complete is not enough across transfers, so
// complete takes fs.mu around this + rename).
func uniquePath(dir, name string) string {
	candidate := filepath.Join(dir, name)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		candidate = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// authOK checks the pairing code header required on every file request.
func (fs *FileStore) authOK(w http.ResponseWriter, r *http.Request) bool {
	got := r.Header.Get("X-TB-Code")
	if subtle.ConstantTimeCompare([]byte(got), []byte(fs.code)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "bad code"})
		return false
	}
	return true
}

func (fs *FileStore) partPath(id string) string {
	return filepath.Join(fs.currentPartsDir(), id+".part")
}

func (fs *FileStore) partSize(id string) int64 {
	if info, err := os.Stat(fs.partPath(id)); err == nil {
		return info.Size()
	}
	return 0
}

// progressWriter counts streamed bytes and reports at most every
// 100 ms (plus the final chunk), so the UI stays smooth on huge files.
type progressWriter struct {
	w       io.Writer
	base    int64 // bytes already stored before this request (upload)
	written int64
	last    time.Time
	report  func(done int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.written += int64(n)
	if p.report != nil && time.Since(p.last) >= 100*time.Millisecond {
		p.last = time.Now()
		p.report(p.base + p.written)
	}
	return n, err
}

// ---- upload (phone -> laptop) ----

func (fs *FileStore) handleUploadStatus(w http.ResponseWriter, r *http.Request) {
	if !fs.authOK(w, r) {
		return
	}
	id := r.URL.Query().Get("id")
	if !validTransferID(id) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "bad id"})
		return
	}
	received := fs.partSize(id)
	if received == 0 {
		// Already completed earlier: report the full size so the
		// phone can jump straight to /upload/complete.
		if rec, ok := fs.lookup(id); ok {
			received = rec.Size
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"received": received})
}

func (fs *FileStore) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !fs.authOK(w, r) {
		return
	}
	q := r.URL.Query()
	id, name := q.Get("id"), q.Get("name")
	size, err1 := strconv.ParseInt(q.Get("size"), 10, 64)
	offset, err2 := strconv.ParseInt(q.Get("offset"), 10, 64)
	if !validTransferID(id) || err1 != nil || err2 != nil || size < 0 || offset < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "bad parameters"})
		return
	}
	unlock := fs.lockTransfer(id)
	defer unlock()

	current := fs.partSize(id)
	if offset != current {
		writeJSON(w, http.StatusConflict, map[string]any{"received": current})
		return
	}
	if offset > size {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "offset beyond size"})
		return
	}
	_ = os.MkdirAll(fs.currentPartsDir(), 0755)
	f, err := os.OpenFile(fs.partPath(id), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	display := safeName(name)
	pw := &progressWriter{w: f, base: offset, report: func(done int64) {
		fs.report(Progress{ID: id, Name: display, Dir: "up", Done: done, Total: size})
	}}
	fs.report(Progress{ID: id, Name: display, Dir: "up", Done: offset, Total: size})
	// Never store more than the declared size; the SHA-256 check at
	// complete time catches any inconsistency.
	_, copyErr := io.CopyBuffer(pw, io.LimitReader(r.Body, size-offset), make([]byte, 256*1024))
	_ = f.Sync()
	_ = f.Close()
	received := fs.partSize(id)
	if copyErr != nil {
		// Cancelled / connection dropped: the .part stays for resume.
		fs.report(Progress{ID: id, Name: display, Dir: "up", Done: received, Total: size,
			Finished: true, Err: "اتقطع — هيكمل من مكانه"})
		return
	}
	fs.report(Progress{ID: id, Name: display, Dir: "up", Done: received, Total: size,
		Finished: received >= size})
	writeJSON(w, http.StatusOK, map[string]any{"received": received})
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.CopyBuffer(h, f, make([]byte, 256*1024))
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func (fs *FileStore) handleUploadComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !fs.authOK(w, r) {
		return
	}
	q := r.URL.Query()
	id, name, mimeType := q.Get("id"), q.Get("name"), q.Get("mime")
	wantSHA := strings.ToLower(strings.TrimSpace(q.Get("sha256")))
	size, err := strconv.ParseInt(q.Get("size"), 10, 64)
	if !validTransferID(id) || err != nil || size < 0 || len(wantSHA) != 64 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "bad parameters"})
		return
	}
	unlock := fs.lockTransfer(id)
	defer unlock()

	// Idempotent repeat after a lost response: already registered and
	// the stored file still matches size + hash.
	if rec, ok := fs.lookup(id); ok {
		if sha, n, herr := hashFile(rec.Path); herr == nil && n == size && sha == wantSHA {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
	}

	part := fs.partPath(id)
	if size == 0 {
		_ = os.MkdirAll(fs.currentPartsDir(), 0755)
		if f, ferr := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0644); ferr == nil {
			_ = f.Close()
		}
	}
	sha, n, herr := hashFile(part)
	if herr != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "received": fs.partSize(id),
			"error": "no uploaded data"})
		return
	}
	if n != size {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "received": n,
			"error": "incomplete upload"})
		return
	}
	if sha != wantSHA {
		// Keep the .part; the phone can retry with a fresh transferId.
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "sha256 mismatch"})
		return
	}
	if mimeType == "" {
		mimeType = mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	}
	// Pick a unique destination and move, serialised across transfers
	// so two same-named uploads cannot race onto one path.
	fs.mu.Lock()
	final := uniquePath(fs.currentSaveDir(), safeName(name))
	moveErr := os.Rename(part, final)
	if moveErr != nil {
		moveErr = copyFile(part, final)
		if moveErr == nil {
			_ = os.Remove(part)
		}
	}
	if moveErr == nil {
		fs.records[id] = FileRecord{Path: final, Name: filepath.Base(final), Size: size, Mime: mimeType}
		fs.saveRegistryLocked()
	}
	fs.mu.Unlock()
	if moveErr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": moveErr.Error()})
		return
	}
	fs.hub.addNote(Note{
		Kind: "file", From: "phone", FileName: filepath.Base(final),
		Size: size, Mime: mimeType, TransferID: id,
	})
	fs.report(Progress{ID: id, Name: filepath.Base(final), Dir: "up",
		Done: size, Total: size, Finished: true})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if _, err := io.CopyBuffer(out, in, make([]byte, 256*1024)); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// ---- download (laptop -> phone) ----

// downloadWriter counts bytes ServeContent sends (including Range
// responses) for the progress bar. Wrapping hides io.ReaderFrom, so
// counting cannot be bypassed by sendfile.
type downloadWriter struct {
	http.ResponseWriter
	total   int64
	written int64
	last    time.Time
	report  func(done, total int64)
}

func (d *downloadWriter) WriteHeader(status int) {
	if cl := d.Header().Get("Content-Length"); cl != "" {
		d.total, _ = strconv.ParseInt(cl, 10, 64)
	}
	d.ResponseWriter.WriteHeader(status)
}

func (d *downloadWriter) Write(b []byte) (int, error) {
	if d.total == 0 && d.written == 0 {
		// Implicit 200 without explicit WriteHeader.
		if cl := d.Header().Get("Content-Length"); cl != "" {
			d.total, _ = strconv.ParseInt(cl, 10, 64)
		}
	}
	n, err := d.ResponseWriter.Write(b)
	d.written += int64(n)
	if d.report != nil && time.Since(d.last) >= 100*time.Millisecond {
		d.last = time.Now()
		d.report(d.written, d.total)
	}
	return n, err
}

func (fs *FileStore) handleDownload(w http.ResponseWriter, r *http.Request) {
	if !fs.authOK(w, r) {
		return
	}
	id := r.URL.Query().Get("id")
	if !validTransferID(id) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "bad id"})
		return
	}
	rec, ok := fs.lookup(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown transfer"})
		return
	}
	f, err := os.Open(rec.Path)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "file missing on laptop"})
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "file missing on laptop"})
		return
	}
	mimeType := rec.Mime
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mimeType)
	ascii := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 || r == '"' {
			return '_'
		}
		return r
	}, rec.Name)
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=\"%s\"; filename*=UTF-8''%s",
			ascii, url.PathEscape(rec.Name)))
	dw := &downloadWriter{ResponseWriter: w, report: func(done, total int64) {
		fs.report(Progress{ID: id, Name: rec.Name, Dir: "down", Done: done, Total: total})
	}}
	fs.report(Progress{ID: id, Name: rec.Name, Dir: "down", Done: 0, Total: info.Size()})
	// ServeContent handles Range / If-Range / conditional requests,
	// which is what makes interrupted downloads resumable.
	http.ServeContent(dw, r, rec.Name, info.ModTime(), f)
	fs.report(Progress{ID: id, Name: rec.Name, Dir: "down",
		Done: dw.written, Total: dw.total, Finished: true})
}

// humanSize formats a byte count for the UI (Arabic units).
func humanSize(n int64) string { return humanSizeLang(n, "ar") }

func humanSizeLang(n int64, lang string) string {
	units := []string{"كيلوبايت", "ميجابايت", "جيجابايت", "تيرابايت"}
	byteUnit := "بايت"
	if lang == "en" {
		units = []string{"KB", "MB", "GB", "TB"}
		byteUnit = "bytes"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d %s", n, byteUnit)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %s", float64(n)/float64(div), units[exp])
}

// currentSaveDir / currentPartsDir read the (possibly just-changed)
// folders under lock; setSaveDir switches them live from the Settings
// page. Already-received files keep their absolute registry paths, so
// history entries still open/download after a switch; an upload in
// flight keeps its .part in the old folder and resumes there only if
// the folder is switched back before it completes.
func (fs *FileStore) currentSaveDir() string {
	fs.dirMu.RLock()
	defer fs.dirMu.RUnlock()
	return fs.saveDir
}

func (fs *FileStore) currentPartsDir() string {
	fs.dirMu.RLock()
	defer fs.dirMu.RUnlock()
	return fs.partsDir
}

func (fs *FileStore) setSaveDir(dir string) error {
	if err := os.MkdirAll(filepath.Join(dir, ".parts"), 0755); err != nil {
		return err
	}
	fs.dirMu.Lock()
	fs.saveDir = dir
	fs.partsDir = filepath.Join(dir, ".parts")
	fs.dirMu.Unlock()
	return nil
}
