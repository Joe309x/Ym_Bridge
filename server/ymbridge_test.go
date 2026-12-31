package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// Rename compatibility: QR uses the new ymbridge scheme, UDP
// discovery answers both new and legacy probes with the matching
// prefix, and unrelated packets get no reply.
func TestPairURLAndDiscoveryCompat(t *testing.T) {
	cands := []Candidate{{IP: "192.168.43.57"}, {IP: "192.168.1.20"}}
	url := pairURL("ABC123", cands)
	if !strings.HasPrefix(url, "ymbridge://pair?") {
		t.Fatalf("pair URL = %q, want ymbridge scheme", url)
	}
	for _, want := range []string{"host=192.168.43.57", "hosts=192.168.43.57,192.168.1.20", "port=8765", "code=ABC123"} {
		if !strings.Contains(url, want) {
			t.Fatalf("pair URL %q missing %q", url, want)
		}
	}
	if got := discoveryReply("YMBRIDGE?", cands); got != "YMBRIDGE! 192.168.43.57 8765 192.168.43.57,192.168.1.20" {
		t.Fatalf("new probe reply = %q", got)
	}
	if got := discoveryReply("TEXTBRIDGE?", cands); got != "TEXTBRIDGE! 192.168.43.57 8765 192.168.43.57,192.168.1.20" {
		t.Fatalf("legacy probe reply = %q", got)
	}
	if got := discoveryReply("HELLO?", cands); got != "" {
		t.Fatalf("unrelated probe got reply %q", got)
	}
}

// Busy-port startup errors are plain Arabic with the exact
// Ym_Bridge name and never leak raw socket text.
func TestPortBusyMessages(t *testing.T) {
	running := portBusyMessage(true)
	for _, want := range []string{"Ym_Bridge شغال بالفعل", "علبة النظام", "خروج"} {
		if !strings.Contains(running, want) {
			t.Fatalf("already-running message %q missing %q", running, want)
		}
	}
	foreign := portBusyMessage(false)
	for _, want := range []string{"Ym_Bridge ما قدرش يشتغل", "8765", "برنامج تاني"} {
		if !strings.Contains(foreign, want) {
			t.Fatalf("foreign-port message %q missing %q", foreign, want)
		}
	}
	for _, msg := range []string{running, foreign} {
		for _, raw := range []string{"listen tcp", "bind:", "could not start", "YM_Bridge", "ym_bridge"} {
			if strings.Contains(msg, raw) {
				t.Fatalf("message %q leaks %q", msg, raw)
			}
		}
	}
}

// The port probe recognises Ym_Bridge itself (new and legacy pair
// schemes) and rejects foreign or malformed responders.
func TestProbeYmBridge(t *testing.T) {
	cases := []struct {
		body string
		want bool
	}{
		{`{"code":"ABC123","port":8765,"pair":"ymbridge://pair?code=ABC123"}`, true},
		{`{"code":"ABC123","port":8765,"pair":"textbridge://pair?code=ABC123"}`, true},
		{`{"code":"ABC123","port":9999,"pair":"ymbridge://pair?code=ABC123"}`, false},
		{`{"hello":"world"}`, false},
		{`not json`, false},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(c.body))
		}))
		got := probeYmBridgeAt(srv.URL)
		srv.Close()
		if got != c.want {
			t.Fatalf("probe(%s) = %v, want %v", c.body, got, c.want)
		}
	}
	if probeYmBridgeAt("http://127.0.0.1:1/info.json") {
		t.Fatal("probe of a dead port reported Ym_Bridge")
	}
}

// Save folder is Downloads/Ym_Bridge (fallback beside the exe).
func TestResolveSaveDirName(t *testing.T) {
	dir := resolveSaveDir(t.TempDir())
	if filepath.Base(dir) != "Ym_Bridge" {
		t.Fatalf("save dir = %q, want .../Ym_Bridge", dir)
	}
}
