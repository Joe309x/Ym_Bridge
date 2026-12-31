package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const testCode = "ABC123"

func newTestApp(t *testing.T) (*App, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	saveDir := filepath.Join(dir, "Downloads", "TextBridge")
	if err := os.MkdirAll(saveDir, 0755); err != nil {
		t.Fatal(err)
	}
	store := &Store{path: filepath.Join(dir, "notes.json")}
	store.load()
	hub := &Hub{conns: map[*client]bool{}, store: store, code: testCode}
	files := newFileStore(dir, saveDir, testCode, hub)
	app := &App{hub: hub, store: store, files: files, code: testCode, dir: dir, saveDir: saveDir}
	hub.onRemoved = func(removed []Note) {
		for _, n := range removed {
			if n.Kind == "file" && n.TransferID != "" {
				files.unregister(n.TransferID)
			}
		}
	}
	srv := httptest.NewServer(app.newMux())
	t.Cleanup(srv.Close)
	return app, srv
}

func doReq(t *testing.T, method, url, code string, body io.Reader) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if code != "" {
		req.Header.Set("X-TB-Code", code)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func receivedOf(t *testing.T, data []byte) int64 {
	t.Helper()
	var v struct {
		Received int64 `json:"received"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("bad json %q: %v", data, err)
	}
	return v.Received
}

func uploadChunk(t *testing.T, srv *httptest.Server, id, name string, size, offset int64, chunk []byte) (int, int64) {
	t.Helper()
	u := fmt.Sprintf("%s/upload?id=%s&name=%s&size=%d&mime=application/octet-stream&offset=%d",
		srv.URL, id, url.QueryEscape(name), size, offset)
	status, data := doReq(t, http.MethodPost, u, testCode, bytes.NewReader(chunk))
	return status, receivedOf(t, data)
}

func completeUpload(t *testing.T, srv *httptest.Server, id, name string, size int64, sha string) (int, []byte) {
	t.Helper()
	u := fmt.Sprintf("%s/upload/complete?id=%s&name=%s&size=%d&mime=application/octet-stream&sha256=%s",
		srv.URL, id, url.QueryEscape(name), size, sha)
	return doReq(t, http.MethodPost, u, testCode, nil)
}

// A >=50MB upload in batches, with a dropped connection mid-batch,
// wrong-offset rejection, resume from the server's received count,
// and a SHA-256 verified finish.
func TestUploadLargeResume(t *testing.T) {
	app, srv := newTestApp(t)
	const size = 52 << 20 // 52 MiB
	data := make([]byte, size)
	rand.New(rand.NewSource(42)).Read(data)
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	id := "upload-test-1"
	name := "فيديو كبير.mp4"

	// Wrong code is rejected everywhere.
	for _, u := range []string{
		srv.URL + "/upload/status?id=" + id,
		srv.URL + "/download?id=" + id,
	} {
		if status, _ := doReq(t, http.MethodGet, u, "WRONG1", nil); status != http.StatusUnauthorized {
			t.Fatalf("wrong code on %s: got %d, want 401", u, status)
		}
	}
	if status, _ := doReq(t, http.MethodPost,
		fmt.Sprintf("%s/upload?id=%s&name=x&size=1&offset=0", srv.URL, id),
		"WRONG1", bytes.NewReader([]byte{1})); status != http.StatusUnauthorized {
		t.Fatalf("wrong code upload: got %d, want 401", status)
	}

	// Batch 1: first 20 MiB.
	status, received := uploadChunk(t, srv, id, name, size, 0, data[:20<<20])
	if status != 200 || received != 20<<20 {
		t.Fatalf("batch1: status=%d received=%d", status, received)
	}

	// Wrong offset -> 409 with the true received count.
	status, received = uploadChunk(t, srv, id, name, size, 0, data[:1024])
	if status != http.StatusConflict || received != 20<<20 {
		t.Fatalf("wrong offset: status=%d received=%d, want 409/%d", status, received, 20<<20)
	}

	// Batch 2 dropped mid-flight: pipe some bytes, then cancel.
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("%s/upload?id=%s&name=%s&size=%d&offset=%d",
			srv.URL, id, url.QueryEscape(name), size, 20<<20), pr)
	req.Header.Set("X-TB-Code", testCode)
	req.ContentLength = -1
	done := make(chan error, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		done <- err
	}()
	if _, err := pw.Write(data[20<<20 : 26<<20]); err != nil {
		t.Fatal(err)
	}
	// Wait until the server has stored at least part of the batch.
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, body := doReq(t, http.MethodGet, srv.URL+"/upload/status?id="+id, testCode, nil)
		if receivedOf(t, body) > 20<<20 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("server never stored the partial batch")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	_ = pw.CloseWithError(fmt.Errorf("dropped"))
	<-done

	// The .part must survive; resume from whatever the server kept.
	var resumeAt int64
	deadline = time.Now().Add(10 * time.Second)
	for {
		_, body := doReq(t, http.MethodGet, srv.URL+"/upload/status?id="+id, testCode, nil)
		got := receivedOf(t, body)
		if got == resumeAt && got > 20<<20 {
			break // stable
		}
		resumeAt = got
		if time.Now().After(deadline) {
			t.Fatalf("received never stabilised, last=%d", resumeAt)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if resumeAt >= size {
		t.Fatalf("cancelled upload somehow stored everything: %d", resumeAt)
	}
	t.Logf("interrupted at %d of %d bytes, resuming", resumeAt, size)

	// Complete too early -> 409 incomplete.
	if status, _ := completeUpload(t, srv, id, name, size, sha); status != http.StatusConflict {
		t.Fatalf("early complete: status=%d, want 409", status)
	}

	// Resume the rest in two batches.
	mid := resumeAt + (size-resumeAt)/2
	if status, received := uploadChunk(t, srv, id, name, size, resumeAt, data[resumeAt:mid]); status != 200 || received != mid {
		t.Fatalf("resume batch: status=%d received=%d want 200/%d", status, received, mid)
	}
	if status, received := uploadChunk(t, srv, id, name, size, mid, data[mid:]); status != 200 || received != size {
		t.Fatalf("final batch: status=%d received=%d want 200/%d", status, received, size)
	}

	// Wrong hash -> 400, no note. Right hash -> ok + file note synced.
	if status, _ := completeUpload(t, srv, id, name, size, strings.Repeat("0", 64)); status != http.StatusBadRequest {
		t.Fatalf("bad sha complete: status=%d, want 400", status)
	}
	if len(app.store.sorted()) != 0 {
		t.Fatal("note created despite bad sha")
	}
	status, body := completeUpload(t, srv, id, name, size, sha)
	if status != 200 || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("complete: status=%d body=%s", status, body)
	}
	notes := app.store.sorted()
	if len(notes) != 1 || notes[0].Kind != "file" || notes[0].From != "phone" ||
		notes[0].TransferID != id || notes[0].Size != size || notes[0].FileName != name {
		t.Fatalf("file note wrong: %+v", notes)
	}
	// Stored bytes are identical.
	rec, ok := app.files.lookup(id)
	if !ok {
		t.Fatal("transfer not registered")
	}
	if filepath.Dir(rec.Path) != app.saveDir {
		t.Fatalf("file saved outside save dir: %s", rec.Path)
	}
	gotSHA, n, err := hashFile(rec.Path)
	if err != nil || n != size || gotSHA != sha {
		t.Fatalf("stored file mismatch: n=%d sha=%s err=%v", n, gotSHA, err)
	}
	// Idempotent complete repeat (lost response) stays ok, no dup note.
	if status, _ := completeUpload(t, srv, id, name, size, sha); status != 200 {
		t.Fatalf("repeat complete: status=%d", status)
	}
	if len(app.store.sorted()) != 1 {
		t.Fatal("repeat complete duplicated the note")
	}
	// Status after completion reports the full size.
	_, body = doReq(t, http.MethodGet, srv.URL+"/upload/status?id="+id, testCode, nil)
	if receivedOf(t, body) != size {
		t.Fatalf("status after complete: %s", body)
	}
}

// Laptop attach -> note broadcast over WebSocket -> phone downloads
// with Range, interrupts, resumes with a second Range request.
func TestAttachAndDownloadRange(t *testing.T) {
	app, srv := newTestApp(t)

	// Phone listening on the WebSocket.
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	phone, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	phone.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := phone.WriteJSON(Msg{Type: "hello", Code: testCode}); err != nil {
		t.Fatal(err)
	}
	var auth, initial Msg
	if err := phone.ReadJSON(&auth); err != nil || !auth.OK {
		t.Fatalf("auth: %v %+v", err, auth)
	}
	if err := phone.ReadJSON(&initial); err != nil || initial.Type != "sync" {
		t.Fatalf("initial sync: %v %+v", err, initial)
	}

	// Attach a 3 MiB file from the laptop side.
	src := filepath.Join(t.TempDir(), "صورة.png")
	data := make([]byte, 3<<20)
	rand.New(rand.NewSource(7)).Read(data)
	if err := os.WriteFile(src, data, 0644); err != nil {
		t.Fatal(err)
	}
	notes, errs := app.files.Attach([]string{src})
	if len(errs) != 0 || len(notes) != 1 {
		t.Fatalf("attach: notes=%v errs=%v", notes, errs)
	}
	note := notes[0]
	if note.Kind != "file" || note.From != "laptop" || note.Size != int64(len(data)) ||
		note.FileName != "صورة.png" || note.Mime != "image/png" || note.TransferID == "" {
		t.Fatalf("attach note wrong: %+v", note)
	}
	// The phone must receive the sync immediately.
	var syncMsg Msg
	if err := phone.ReadJSON(&syncMsg); err != nil {
		t.Fatal(err)
	}
	if syncMsg.Type != "sync" || len(syncMsg.Notes) != 1 ||
		syncMsg.Notes[0].TransferID != note.TransferID || syncMsg.Notes[0].Kind != "file" {
		t.Fatalf("phone sync wrong: %+v", syncMsg)
	}

	download := func(rangeHdr string) (int, http.Header, []byte) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/download?id="+note.TransferID, nil)
		req.Header.Set("X-TB-Code", testCode)
		if rangeHdr != "" {
			req.Header.Set("Range", rangeHdr)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header, body
	}

	// First slice, then resume from where it stopped.
	status, hdr, part1 := download("bytes=0-999999")
	if status != http.StatusPartialContent || len(part1) != 1000000 ||
		!bytes.Equal(part1, data[:1000000]) {
		t.Fatalf("range1: status=%d len=%d", status, len(part1))
	}
	if !strings.Contains(hdr.Get("Content-Range"), "bytes 0-999999/") {
		t.Fatalf("Content-Range missing: %q", hdr.Get("Content-Range"))
	}
	status, _, part2 := download("bytes=1000000-")
	if status != http.StatusPartialContent || !bytes.Equal(part2, data[1000000:]) {
		t.Fatalf("range resume: status=%d len=%d", status, len(part2))
	}
	if !bytes.Equal(append(part1, part2...), data) {
		t.Fatal("resumed download does not reconstruct the file")
	}
	// Full download and suffix range.
	if status, _, full := download(""); status != 200 || !bytes.Equal(full, data) {
		t.Fatalf("full download: status=%d len=%d", status, len(full))
	}
	if status, _, tail := download("bytes=-100"); status != http.StatusPartialContent ||
		!bytes.Equal(tail, data[len(data)-100:]) {
		t.Fatalf("suffix range: status=%d", status)
	}
	// Unknown transfer -> 404.
	if status, _ := doReq(t, http.MethodGet, srv.URL+"/download?id=nope123", testCode, nil); status != http.StatusNotFound {
		t.Fatalf("unknown download: status=%d, want 404", status)
	}

	// Deleting the note unregisters the transfer.
	app.hub.apply(Msg{Type: "delete", ID: note.ID})
	if status, _ := doReq(t, http.MethodGet, srv.URL+"/download?id="+note.TransferID, testCode, nil); status != http.StatusNotFound {
		t.Fatalf("download after delete: status=%d, want 404", status)
	}
}

// Hostile names cannot escape the save folder, duplicates never
// overwrite, and the registry survives a restart (new FileStore).
func TestSafeNamesDuplicatesAndRegistry(t *testing.T) {
	app, srv := newTestApp(t)

	upload := func(id, name string, content []byte) string {
		sum := sha256.Sum256(content)
		if status, _ := uploadChunk(t, srv, id, name, int64(len(content)), 0, content); status != 200 {
			t.Fatalf("upload %s: status=%d", name, status)
		}
		if status, body := completeUpload(t, srv, id, name, int64(len(content)),
			hex.EncodeToString(sum[:])); status != 200 {
			t.Fatalf("complete %s: status=%d body=%s", name, status, body)
		}
		rec, ok := app.files.lookup(id)
		if !ok {
			t.Fatalf("no record for %s", id)
		}
		return rec.Path
	}

	evil := upload("evil-1", "../../evil.txt", []byte("pwned"))
	if filepath.Dir(evil) != app.saveDir || filepath.Base(evil) != "evil.txt" {
		t.Fatalf("traversal not neutralised: %s", evil)
	}
	evil2 := upload("evil-2", `..\..\windows\system32\evil2.txt`, []byte("pwned2"))
	if filepath.Dir(evil2) != app.saveDir || filepath.Base(evil2) != "evil2.txt" {
		t.Fatalf("windows traversal not neutralised: %s", evil2)
	}
	abs := upload("evil-3", "/etc/passwd", []byte("x"))
	if filepath.Dir(abs) != app.saveDir || filepath.Base(abs) != "passwd" {
		t.Fatalf("absolute path not neutralised: %s", abs)
	}
	if got := safeName("CON.txt"); got != "_CON.txt" {
		t.Fatalf("reserved name: %q", got)
	}
	if got := safeName(".."); got != "file" {
		t.Fatalf("dotdot name: %q", got)
	}
	if got := safeName(`a<b>c:d"e|f?g*h.txt`); strings.ContainsAny(got, `<>:"|?*`) {
		t.Fatalf("illegal chars remain: %q", got)
	}

	// Duplicate names get " (1)" suffixes, original untouched.
	first := upload("dup-1", "report.pdf", []byte("first"))
	second := upload("dup-2", "report.pdf", []byte("second!"))
	if filepath.Base(first) != "report.pdf" || filepath.Base(second) != "report (1).pdf" {
		t.Fatalf("duplicate naming: %s / %s", first, second)
	}
	if b, _ := os.ReadFile(first); string(b) != "first" {
		t.Fatalf("original overwritten: %q", b)
	}
	if b, _ := os.ReadFile(second); string(b) != "second!" {
		t.Fatalf("duplicate content wrong: %q", b)
	}

	// Zero-byte file completes and registers.
	empty := upload("empty-1", "empty.bin", []byte{})
	if info, err := os.Stat(empty); err != nil || info.Size() != 0 {
		t.Fatalf("empty file: %v %v", info, err)
	}

	// Registry persists across a restart.
	reloaded := newFileStore(app.dir, app.saveDir, testCode, app.hub)
	if rec, ok := reloaded.lookup("dup-2"); !ok || rec.Path != second {
		t.Fatalf("registry did not survive restart: %+v ok=%v", rec, ok)
	}
	// Bad transfer ids are rejected (no path games via id either).
	if status, _ := doReq(t, http.MethodGet,
		srv.URL+"/upload/status?id="+url.QueryEscape("../notes"), testCode, nil); status != http.StatusBadRequest {
		t.Fatalf("bad id status: %d, want 400", status)
	}
}
