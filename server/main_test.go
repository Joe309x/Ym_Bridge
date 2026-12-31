package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestSyncTwoClients(t *testing.T) {
	store := &Store{path: filepath.Join(t.TempDir(), "notes.json")}
	store.load()
	hub := &Hub{conns: map[*client]bool{}, store: store, code: "ABC123"}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", hub.ws)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	dial := func(code string) *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			t.Fatal(err)
		}
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		if err := c.WriteJSON(Msg{Type: "hello", Code: code}); err != nil {
			t.Fatal(err)
		}
		var auth Msg
		if err := c.ReadJSON(&auth); err != nil {
			t.Fatal(err)
		}
		if code == "ABC123" && !auth.OK {
			t.Fatal("valid code rejected")
		}
		if code != "ABC123" && auth.OK {
			t.Fatal("wrong code accepted")
		}
		return c
	}

	bad := dial("WRONG1")
	bad.Close()
	phone := dial("ABC123")
	defer phone.Close()
	laptop := dial("ABC123")
	defer laptop.Close()
	// drain initial syncs
	for _, c := range []*websocket.Conn{phone, laptop} {
		var m Msg
		if err := c.ReadJSON(&m); err != nil || m.Type != "sync" {
			t.Fatalf("initial sync: %v %+v", err, m)
		}
	}
	// phone adds, laptop must receive
	if err := phone.WriteJSON(Msg{Type: "add", Note: &Note{Text: "hello from phone", From: "phone"}}); err != nil {
		t.Fatal(err)
	}
	var got Msg
	if err := laptop.ReadJSON(&got); err != nil {
		t.Fatal(err)
	}
	if got.Type != "sync" || len(got.Notes) != 1 || got.Notes[0].Text != "hello from phone" {
		t.Fatalf("laptop sync wrong: %+v", got)
	}
	// drain phone echo, then laptop adds, phone must receive
	var echo Msg
	_ = phone.ReadJSON(&echo)
	id := got.Notes[0].ID
	if err := laptop.WriteJSON(Msg{Type: "add", Note: &Note{Text: "hello from laptop", From: "laptop"}}); err != nil {
		t.Fatal(err)
	}
	var got2 Msg
	if err := phone.ReadJSON(&got2); err != nil {
		t.Fatal(err)
	}
	if got2.Type != "sync" || len(got2.Notes) != 2 || got2.Notes[0].Text != "hello from laptop" {
		t.Fatalf("phone sync wrong: %+v", got2)
	}
	var echo2 Msg
	_ = laptop.ReadJSON(&echo2)
	// phone pins its older note: it must jump above the newer laptop
	// note for both sides; unpinning restores time order.
	if err := phone.WriteJSON(Msg{Type: "pin", ID: id}); err != nil {
		t.Fatal(err)
	}
	var afterPin Msg
	if err := laptop.ReadJSON(&afterPin); err != nil {
		t.Fatal(err)
	}
	if len(afterPin.Notes) != 2 || afterPin.Notes[0].ID != id || !afterPin.Notes[0].Pinned {
		t.Fatalf("pin not synced to top: %+v", afterPin.Notes)
	}
	var echoPin Msg
	_ = phone.ReadJSON(&echoPin)
	if err := laptop.WriteJSON(Msg{Type: "pin", ID: id}); err != nil {
		t.Fatal(err)
	}
	var afterUnpin Msg
	if err := phone.ReadJSON(&afterUnpin); err != nil {
		t.Fatal(err)
	}
	if len(afterUnpin.Notes) != 2 || afterUnpin.Notes[0].Text != "hello from laptop" || afterUnpin.Notes[1].Pinned {
		t.Fatalf("unpin not synced: %+v", afterUnpin.Notes)
	}
	var echoUnpin Msg
	_ = laptop.ReadJSON(&echoUnpin)
	// laptop deletes the phone note, phone must see only its own left,
	// then clear empties everything for both.
	if err := laptop.WriteJSON(Msg{Type: "delete", ID: id}); err != nil {
		t.Fatal(err)
	}
	var afterDelete Msg
	if err := phone.ReadJSON(&afterDelete); err != nil {
		t.Fatal(err)
	}
	if len(afterDelete.Notes) != 1 || afterDelete.Notes[0].Text != "hello from laptop" {
		t.Fatalf("delete not synced: %+v", afterDelete)
	}
	var echo3 Msg
	_ = laptop.ReadJSON(&echo3)
	if err := phone.WriteJSON(Msg{Type: "clear"}); err != nil {
		t.Fatal(err)
	}
	var afterClear Msg
	if err := laptop.ReadJSON(&afterClear); err != nil {
		t.Fatal(err)
	}
	if len(afterClear.Notes) != 0 {
		t.Fatalf("clear not synced: %+v", afterClear)
	}
}

func TestCandidateScoring(t *testing.T) {
	// The real failure: VMware virtual adapter enumerated before Wi-Fi,
	// so the QR carried 192.168.237.1 and the phone could never connect.
	cands := []Candidate{
		{IP: "192.168.237.1", Iface: "VMware Network Adapter VMnet8",
			Score: scoreCandidate("VMware Network Adapter VMnet8", "00:50:56:c0:00:08", net.ParseIP("192.168.237.1"))},
		{IP: "192.168.43.57", Iface: "Wi-Fi",
			Score: scoreCandidate("Wi-Fi", "a4:bb:6d:11:22:33", net.ParseIP("192.168.43.57"))},
		{IP: "192.168.1.20", Iface: "Ethernet",
			Score: scoreCandidate("Ethernet", "a4:bb:6d:11:22:34", net.ParseIP("192.168.1.20"))},
		{IP: "172.17.0.1", Iface: "docker0",
			Score: scoreCandidate("docker0", "02:42:ac:11:00:01", net.ParseIP("172.17.0.1"))},
	}
	sortCandidates(cands)
	if cands[0].IP != "192.168.43.57" {
		t.Fatalf("hotspot Wi-Fi address must rank first, got %+v", cands)
	}
	if cands[len(cands)-1].Score >= cands[0].Score {
		t.Fatalf("virtual adapters must rank last: %+v", cands)
	}
	// Gateway-looking *.1 on real Wi-Fi (laptop hosts the hotspot)
	// still beats a virtual adapter, and stays in the list.
	host := scoreCandidate("Wi-Fi", "a4:bb:6d:11:22:33", net.ParseIP("192.168.43.1"))
	if host <= cands[len(cands)-1].Score {
		t.Fatalf("Wi-Fi *.1 should outrank virtual adapters: %d vs %+v", host, cands)
	}
	url := pairURL("ABC123", cands)
	for _, want := range []string{"host=192.168.43.57", "hosts=192.168.43.57,", "192.168.237.1", "code=ABC123", "port=8765"} {
		if !strings.Contains(url, want) {
			t.Fatalf("pair URL %q missing %q", url, want)
		}
	}
}
