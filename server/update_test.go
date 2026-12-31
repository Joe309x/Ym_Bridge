package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func shaOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.3.0", "2.3.0", 0},
		{"2.3", "2.3.0", 0},
		{"v2.3.1", "2.3.0", 1},
		{"2.3.0", "2.10.0", -1}, // numeric, not lexicographic
		{"3.0.0", "2.9.9", 1},
		{"2.3.0-beta", "2.3.0", -1},
		{"2.3.0", "2.3.0-beta", 1},
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"2.3.0+build5", "2.3.0", 0},
	}
	for _, c := range cases {
		got, err := compareVersions(c.a, c.b)
		if err != nil || got != c.want {
			t.Errorf("compareVersions(%q,%q) = %d, %v; want %d", c.a, c.b, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "x.y", "2.-1", "2..3"} {
		if _, err := compareVersions(bad, "1.0.0"); err == nil {
			t.Errorf("compareVersions(%q) should fail", bad)
		}
	}
	if !isNewerVersion("2.4.0", Version) && Version == "2.3.0" {
		t.Error("2.4.0 should be newer than current 2.3.0")
	}
	if isNewerVersion(Version, Version) {
		t.Error("same version must not count as newer")
	}
}

func TestManifestValidationRejectsUnsafe(t *testing.T) {
	good := UpdateFile{Path: "assets/strings.json", URL: "https://example.com/s.json",
		SHA256: shaOf([]byte("x")), Size: 1}
	bad := []UpdateManifest{
		{Version: "9.9.9", Files: []UpdateFile{{Path: "../evil.txt", URL: good.URL, SHA256: good.SHA256}}},
		{Version: "9.9.9", Files: []UpdateFile{{Path: "settings.json", URL: good.URL, SHA256: good.SHA256}}},
		{Version: "9.9.9", Files: []UpdateFile{{Path: "notes.json", URL: good.URL, SHA256: good.SHA256}}},
		{Version: "9.9.9", Files: []UpdateFile{{Path: "tool.exe", URL: good.URL, SHA256: good.SHA256}}},
		{Version: "9.9.9", Files: []UpdateFile{{Path: "a.txt", URL: "http://example.com/a", SHA256: good.SHA256}}},
		{Version: "9.9.9", Files: []UpdateFile{{Path: "a.txt", URL: good.URL, SHA256: "zz"}}},
		{Version: "9.9.9", Files: []UpdateFile{good, good}}, // duplicate
		{Version: "not-a-version"},
		{Version: "9.9.9", Exe: &UpdateExe{URL: good.URL, SHA256: good.SHA256, Format: "rar"}},
	}
	for i, m := range bad {
		if err := m.validate(); err == nil {
			t.Errorf("bad manifest %d passed validation: %+v", i, m)
		}
	}
	ok := UpdateManifest{Version: "9.9.9", Files: []UpdateFile{good},
		Exe: &UpdateExe{URL: "https://example.com/Ym_Bridge.zip", SHA256: good.SHA256, Format: "zip"}}
	if err := ok.validate(); err != nil {
		t.Errorf("good manifest rejected: %v", err)
	}
}

// serveFiles returns a test server mapping path -> bytes.
func serveFiles(t *testing.T, files map[string][]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCheckForUpdateAndApplyDataFiles(t *testing.T) {
	dir := t.TempDir()
	// Existing file that will be replaced (backup expected).
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "strings.json"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	newStrings := []byte(`{"hello":"world"}`)
	newUI := []byte("ui-v2")
	var srv *httptest.Server
	manifest := func() []byte {
		m := UpdateManifest{
			Version: "9.9.9",
			Notes:   "test",
			Files: []UpdateFile{
				{Path: "assets/strings.json", URL: srv.URL + "/strings.json",
					SHA256: shaOf(newStrings), Size: int64(len(newStrings))},
				{Path: "assets/ui.txt", URL: srv.URL + "/ui.txt",
					SHA256: shaOf(newUI), Size: int64(len(newUI))},
			},
		}
		data, _ := json.Marshal(m)
		return data
	}
	srv = serveFiles(t, map[string][]byte{
		"/strings.json": newStrings,
		"/ui.txt":       newUI,
	})
	// Manifest served from a second handler so it can embed srv.URL.
	manifestSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(manifest())
	}))
	defer manifestSrv.Close()

	m, newer, err := checkForUpdate(context.Background(), srv.Client(),
		manifestSrv.URL+"/update.json", Version)
	if err != nil || !newer {
		t.Fatalf("checkForUpdate = newer %v, err %v", newer, err)
	}
	if err := applyDataFiles(context.Background(), srv.Client(), dir, m.Files); err != nil {
		t.Fatalf("applyDataFiles: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "assets", "strings.json")); string(got) != string(newStrings) {
		t.Errorf("strings.json = %q, want new content", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "assets", "strings.json.bak")); string(got) != "old" {
		t.Errorf("strings.json.bak = %q, want old content kept", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "assets", "ui.txt")); string(got) != string(newUI) {
		t.Errorf("ui.txt = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".ymbridge-update")); !os.IsNotExist(err) {
		t.Error("staging folder should be cleaned up")
	}
}

func TestApplyDataFilesHashMismatchRollsBack(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("original-a"), 0644); err != nil {
		t.Fatal(err)
	}
	good := []byte("new-a")
	srv := serveFiles(t, map[string][]byte{
		"/a.txt": good,
		"/b.txt": []byte("tampered"),
	})
	files := []UpdateFile{
		{Path: "a.txt", URL: srv.URL + "/a.txt", SHA256: shaOf(good), Size: int64(len(good))},
		// Hash of different bytes: verification must fail before any swap.
		{Path: "b.txt", URL: srv.URL + "/b.txt", SHA256: shaOf([]byte("expected")), Size: 8},
	}
	err := applyDataFiles(context.Background(), srv.Client(), dir, files)
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch, got %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(got) != "original-a" {
		t.Errorf("a.txt changed despite failed update: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); !os.IsNotExist(err) {
		t.Error("b.txt must not be installed from a failed update")
	}
}

func TestApplyDataFilesSizeMismatch(t *testing.T) {
	dir := t.TempDir()
	data := []byte("12345")
	srv := serveFiles(t, map[string][]byte{"/a.txt": data})
	files := []UpdateFile{{Path: "a.txt", URL: srv.URL + "/a.txt",
		SHA256: shaOf(data), Size: 999}}
	if err := applyDataFiles(context.Background(), srv.Client(), dir, files); err == nil {
		t.Fatal("size mismatch must fail")
	}
}

func TestStageAndSwapExeZipAndGzip(t *testing.T) {
	fakeExe := append([]byte("MZ"), bytes.Repeat([]byte{0x90}, 5000)...)

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, _ := zw.Create("Ym_Bridge.exe")
	_, _ = w.Write(fakeExe)
	_ = zw.Close()

	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write(fakeExe)
	_ = gw.Close()

	for name, tc := range map[string]struct {
		artifact []byte
		format   string
	}{
		"zip":  {zipBuf.Bytes(), "zip"},
		"gzip": {gzBuf.Bytes(), "gzip"},
		"raw":  {fakeExe, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			current := filepath.Join(dir, "Ym_Bridge.exe")
			if err := os.WriteFile(current, []byte("MZ-old"), 0755); err != nil {
				t.Fatal(err)
			}
			srv := serveFiles(t, map[string][]byte{"/dl": tc.artifact})
			staged, err := stageExeUpdate(context.Background(), srv.Client(), dir,
				&UpdateExe{URL: srv.URL + "/dl", SHA256: shaOf(tc.artifact),
					Size: int64(len(tc.artifact)), Format: tc.format})
			if err != nil {
				t.Fatalf("stageExeUpdate: %v", err)
			}
			if got, _ := os.ReadFile(staged); !bytes.Equal(got, fakeExe) {
				t.Fatal("staged exe bytes differ")
			}
			backup, err := swapExe(current, staged)
			if err != nil {
				t.Fatalf("swapExe: %v", err)
			}
			if got, _ := os.ReadFile(current); !bytes.Equal(got, fakeExe) {
				t.Error("current exe was not replaced")
			}
			if got, _ := os.ReadFile(backup); string(got) != "MZ-old" {
				t.Errorf("backup = %q, want old exe", got)
			}
		})
	}
}

func TestSwapExeRollbackWhenStagedMissing(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "Ym_Bridge.exe")
	if err := os.WriteFile(current, []byte("MZ-old"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := swapExe(current, filepath.Join(dir, "missing.exe")); err == nil {
		t.Fatal("swap with missing staged file must fail")
	}
	if got, _ := os.ReadFile(current); string(got) != "MZ-old" {
		t.Errorf("rollback failed, current = %q", got)
	}
}

func TestStageExeRejectsNonExe(t *testing.T) {
	dir := t.TempDir()
	data := []byte("not an exe at all")
	srv := serveFiles(t, map[string][]byte{"/dl": data})
	_, err := stageExeUpdate(context.Background(), srv.Client(), dir,
		&UpdateExe{URL: srv.URL + "/dl", SHA256: shaOf(data), Size: int64(len(data))})
	if err == nil {
		t.Fatal("non-exe payload must be rejected")
	}
}

func TestCheckForUpdateOfflineIsErrorNotPanic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // now unreachable, like no internet
	if _, _, err := checkForUpdate(context.Background(), http.DefaultClient,
		url+"/update.json", Version); err == nil {
		t.Fatal("unreachable manifest must return an error (GUI ignores it when automatic)")
	}
}
