package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Simulates joe leaving the phone app (or hiding the laptop window to
// the tray) in the middle of a large transfer: the WebSocket drops,
// the partial upload must survive on the server, and after reconnect
// the transfer resumes from the stored byte count and finishes with a
// matching SHA-256. The reverse direction (laptop file -> phone) is
// interrupted by closing the download body mid-stream and resumed
// with a Range request.
func TestBackgroundLeaveAndResume(t *testing.T) {
	app, srv := newTestApp(t)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	dial := func() *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if err := c.WriteJSON(Msg{Type: "hello", Code: testCode}); err != nil {
			t.Fatal(err)
		}
		var auth, initial Msg
		if err := c.ReadJSON(&auth); err != nil || !auth.OK {
			t.Fatalf("auth: %v %+v", err, auth)
		}
		if err := c.ReadJSON(&initial); err != nil || initial.Type != "sync" {
			t.Fatalf("initial sync: %v %+v", err, initial)
		}
		return c
	}

	// --- phone -> laptop, 12 MiB, leave mid-transfer -------------------
	const size = 12 << 20
	data := make([]byte, size)
	rand.New(rand.NewSource(99)).Read(data)
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	id, name := "bg-upload-1", "فيديو الخلفية.mp4"

	phone := dial()
	if status, received := uploadChunk(t, srv, id, name, size, 0, data[:5<<20]); status != 200 || received != 5<<20 {
		t.Fatalf("first chunk: status=%d received=%d", status, received)
	}
	// Leave the app: socket dies, nothing else happens for a while.
	phone.Close()
	time.Sleep(150 * time.Millisecond)
	if _, body := doReq(t, http.MethodGet, srv.URL+"/upload/status?id="+id, testCode, nil); receivedOf(t, body) != 5<<20 {
		t.Fatalf("partial upload lost while away: %s", body)
	}
	// Come back and resume from the server's count.
	phone = dial()
	defer phone.Close()
	if status, received := uploadChunk(t, srv, id, name, size, 5<<20, data[5<<20:]); status != 200 || received != size {
		t.Fatalf("resume chunk: status=%d received=%d", status, received)
	}
	if status, body := completeUpload(t, srv, id, name, size, sha); status != 200 {
		t.Fatalf("complete after resume: status=%d body=%s", status, body)
	}
	rec, ok := app.files.lookup(id)
	if !ok {
		t.Fatal("resumed upload not registered")
	}
	gotSHA, n, err := hashFile(rec.Path)
	if err != nil || n != size || gotSHA != sha {
		t.Fatalf("resumed file mismatch: n=%d sha=%s err=%v", n, gotSHA, err)
	}

	// --- laptop -> phone, interrupt the body, resume with Range -------
	src := filepath.Join(t.TempDir(), "من اللاب.bin")
	down := make([]byte, 6<<20)
	rand.New(rand.NewSource(7)).Read(down)
	if err := os.WriteFile(src, down, 0644); err != nil {
		t.Fatal(err)
	}
	notes, errs := app.files.Attach([]string{src})
	if len(errs) != 0 || len(notes) != 1 {
		t.Fatalf("attach: notes=%v errs=%v", notes, errs)
	}
	transferID := notes[0].TransferID

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/download?id="+transferID, nil)
	req.Header.Set("X-TB-Code", testCode)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	part := make([]byte, 2<<20)
	if _, err := io.ReadFull(resp.Body, part); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close() // user leaves / connection drops mid-download
	if !bytes.Equal(part, down[:2<<20]) {
		t.Fatal("first download slice corrupted")
	}

	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/download?id="+transferID, nil)
	req.Header.Set("X-TB-Code", testCode)
	req.Header.Set("Range", "bytes=2097152-")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusPartialContent || !bytes.Equal(rest, down[2<<20:]) {
		t.Fatalf("range resume: status=%d len=%d", resp.StatusCode, len(rest))
	}
	if !bytes.Equal(append(part, rest...), down) {
		t.Fatal("interrupted+resumed download does not reconstruct the file")
	}
}
