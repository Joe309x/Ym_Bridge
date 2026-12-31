// Ym_Bridge: local text + file exchange between phone and laptop on the
// same hotspot/LAN. No internet required. MIT licensed.
//
// On Windows the laptop side is a native GUI (gui_windows.go); on other
// systems it serves the Arabic web page (page.go) and opens a browser.
// The phone protocol (WebSocket sync + HTTP file transfer) is identical.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	qrcode "github.com/skip2/go-qrcode"
)

const (
	httpPort = 8765
	udpPort  = 8766
)

// Note is one history entry. Kind "text" carries Text; kind "file"
// carries the file metadata and TransferID, which the phone uses with
// GET /download (laptop -> phone) and which identifies an upload
// (phone -> laptop). File bytes never travel over the WebSocket.
type Note struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"` // "text" or "file"
	Text       string `json:"text"`
	From       string `json:"from"` // "phone" or "laptop"
	Pinned     bool   `json:"pinned"`
	Time       int64  `json:"time"` // unix millis
	FileName   string `json:"fileName,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Mime       string `json:"mime,omitempty"`
	TransferID string `json:"transferId,omitempty"`
}

type Msg struct {
	Type  string `json:"type"` // add, delete, clear, pin, sync, auth
	Note  *Note  `json:"note,omitempty"`
	ID    string `json:"id,omitempty"`
	Notes []Note `json:"notes,omitempty"`
	Code  string `json:"code,omitempty"`
	OK    bool   `json:"ok,omitempty"`
}

type Store struct {
	mu    sync.Mutex
	notes []Note
	path  string
}

func (s *Store) load() {
	data, err := os.ReadFile(s.path)
	if err == nil {
		_ = json.Unmarshal(data, &s.notes)
	}
	if s.notes == nil {
		s.notes = []Note{}
	}
	for i := range s.notes {
		if s.notes[i].Kind == "" {
			s.notes[i].Kind = "text" // notes saved before file support
		}
	}
}

func (s *Store) saveLocked() {
	data, _ := json.MarshalIndent(s.notes, "", " ")
	_ = os.WriteFile(s.path, data, 0644)
}

func (s *Store) sortedLocked() []Note {
	idx := make([]int, len(s.notes))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		na, nb := s.notes[idx[a]], s.notes[idx[b]]
		if na.Pinned != nb.Pinned {
			return na.Pinned
		}
		if na.Time != nb.Time {
			return na.Time > nb.Time
		}
		return idx[a] > idx[b] // same millisecond: later insert first
	})
	out := make([]Note, len(s.notes))
	for i, j := range idx {
		out[i] = s.notes[j]
	}
	return out
}

// sorted returns the history in display order (pinned first, newest first).
func (s *Store) sorted() []Note {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sortedLocked()
}

// client wraps one WebSocket connection with a write mutex: gorilla
// allows only one concurrent writer per connection, and broadcasts
// (triggered by any client's message) race with the auth/initial-sync
// writes in the connection's own handler goroutine.
type client struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (c *client) writeJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.WriteJSON(v)
}

func (c *client) writeMessage(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.WriteMessage(websocket.TextMessage, data)
}

// Hub owns the WebSocket clients and applies history changes. The
// optional callbacks feed the native GUI; they are invoked without any
// hub/store lock held and must not block (the GUI marshals to its own
// thread with Synchronize).
type Hub struct {
	mu    sync.Mutex
	conns map[*client]bool
	store *Store
	code  string

	onSync    func(notes []Note)   // after every history change
	onConns   func(count int)      // phone connected/disconnected
	onRemoved func(removed []Note) // notes deleted/cleared (file cleanup)
}

func (h *Hub) broadcast(m Msg) {
	data, _ := json.Marshal(m)
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.conns {
		if err := c.writeMessage(data); err != nil {
			c.conn.Close()
			delete(h.conns, c)
		}
	}
}

func (h *Hub) connCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.conns)
}

// publish broadcasts the full sorted history and notifies the GUI.
func (h *Hub) publish() {
	notes := h.store.sorted()
	h.broadcast(Msg{Type: "sync", Notes: notes})
	if h.onSync != nil {
		h.onSync(notes)
	}
}

// addNote appends a server-created note (laptop text, attached file,
// completed upload) and syncs it to every client immediately.
func (h *Hub) addNote(n Note) Note {
	if n.ID == "" {
		n.ID = newID()
	}
	if n.Time == 0 {
		n.Time = time.Now().UnixMilli()
	}
	if n.Kind == "" {
		n.Kind = "text"
	}
	h.store.mu.Lock()
	h.store.notes = append(h.store.notes, n)
	h.store.saveLocked()
	h.store.mu.Unlock()
	h.publish()
	return n
}

// apply handles a client message (add text / delete / clear / pin).
// File notes are created only by the server (attach / upload complete),
// so a client "add" is always coerced to a plain text note.
func (h *Hub) apply(m Msg) {
	var removed []Note
	h.store.mu.Lock()
	switch m.Type {
	case "add":
		if m.Note == nil || strings.TrimSpace(m.Note.Text) == "" {
			h.store.mu.Unlock()
			return
		}
		n := Note{
			ID: m.Note.ID, Kind: "text", Text: m.Note.Text,
			From: m.Note.From, Time: m.Note.Time,
		}
		if n.ID == "" {
			n.ID = newID()
		}
		if n.Time == 0 {
			n.Time = time.Now().UnixMilli()
		}
		if n.From == "" {
			n.From = "phone"
		}
		h.store.notes = append(h.store.notes, n)
	case "delete":
		kept := h.store.notes[:0]
		for _, n := range h.store.notes {
			if n.ID != m.ID {
				kept = append(kept, n)
			} else {
				removed = append(removed, n)
			}
		}
		h.store.notes = kept
	case "clear":
		removed = append(removed, h.store.notes...)
		h.store.notes = []Note{}
	case "pin":
		for i := range h.store.notes {
			if h.store.notes[i].ID == m.ID {
				h.store.notes[i].Pinned = !h.store.notes[i].Pinned
			}
		}
	default:
		h.store.mu.Unlock()
		return
	}
	h.store.saveLocked()
	h.store.mu.Unlock()
	if len(removed) > 0 && h.onRemoved != nil {
		h.onRemoved(removed)
	}
	h.publish()
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var upgrader = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

func (h *Hub) ws(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &client{conn: conn}
	defer conn.Close()
	// First message must carry the pairing code.
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		return
	}
	var hello Msg
	if json.Unmarshal(data, &hello) != nil || hello.Code != h.code {
		_ = c.writeJSON(Msg{Type: "auth", OK: false})
		return
	}
	conn.SetReadDeadline(time.Time{})
	_ = c.writeJSON(Msg{Type: "auth", OK: true})
	h.mu.Lock()
	h.conns[c] = true
	h.mu.Unlock()
	if h.onConns != nil {
		h.onConns(h.connCount())
	}
	defer func() {
		h.mu.Lock()
		delete(h.conns, c)
		h.mu.Unlock()
		if h.onConns != nil {
			h.onConns(h.connCount())
		}
	}()
	_ = c.writeJSON(Msg{Type: "sync", Notes: h.store.sorted()})
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var m Msg
		if json.Unmarshal(data, &m) == nil {
			h.apply(m)
		}
	}
}

// Candidate is one IPv4 address the phone might reach this laptop on.
// A laptop usually has several (Wi-Fi, Ethernet, VMware/VirtualBox/Hyper-V
// virtual adapters...). Picking the first one enumerated is wrong: on
// Windows that is often a virtual adapter such as 192.168.237.1 (VMware),
// which the phone on the hotspot can never reach. So candidates are scored,
// the best goes first, and ALL of them travel inside the QR code so the
// phone can try each in turn until one answers.
type Candidate struct {
	IP    string `json:"ip"`
	Iface string `json:"iface"`
	Score int    `json:"-"`
}

// Virtual-adapter MAC prefixes (VMware, VirtualBox, Hyper-V, Parallels, QEMU).
var virtualMACPrefixes = []string{"00:50:56", "08:00:27", "00:15:5d", "00:1c:42", "52:54:00"}

func scoreCandidate(ifaceName, mac string, ip net.IP) int {
	ip4 := ip.To4()
	if ip4 == nil {
		return -1000
	}
	score := 0
	name := strings.ToLower(ifaceName)
	switch {
	case strings.Contains(name, "wi-fi"), strings.Contains(name, "wifi"),
		strings.Contains(name, "wlan"), strings.Contains(name, "wireless"):
		score += 60
	case strings.Contains(name, "ethernet"):
		score += 50
	}
	for _, bad := range []string{"vmware", "virtualbox", "hyper-v", "vethernet",
		"docker", "wsl", "virtual", "tap", "tun", "vpn", "bluetooth", "pseudo", "loopback"} {
		if strings.Contains(name, bad) {
			score -= 100
			break
		}
	}
	mac = strings.ToLower(mac)
	for _, p := range virtualMACPrefixes {
		if strings.HasPrefix(mac, p) {
			score -= 100
			break
		}
	}
	switch {
	case ip4[0] == 192 && ip4[1] == 168 && ip4[2] == 43:
		score += 40 // classic Android hotspot subnet
	case ip4[0] == 192 && ip4[1] == 168:
		score += 20
	case ip4[0] == 10:
		score += 10
	case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
		score += 5 // often Docker/virtual, but can be a real LAN
	}
	if ip4[3] == 1 {
		// *.1 is usually the gateway (the phone itself on its hotspot)
		// or a virtual host adapter — deprioritise, never exclude:
		// if the laptop hosts the hotspot, *.1 is its real address.
		score -= 15
	}
	return score
}

func sortCandidates(c []Candidate) {
	sort.SliceStable(c, func(i, j int) bool { return c[i].Score > c[j].Score })
}

// candidates lists every private IPv4 address on up, non-loopback
// interfaces, best first. Recomputed on demand so connecting the hotspot
// after starting Ym_Bridge (or an IP change) is picked up automatically.
func candidates() []Candidate {
	var out []Candidate
	seen := map[string]bool{}
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 == nil || !ip4.IsPrivate() || seen[ip4.String()] {
				continue // skips loopback, APIPA 169.254.*, public IPs
			}
			seen[ip4.String()] = true
			out = append(out, Candidate{
				IP:    ip4.String(),
				Iface: iface.Name,
				Score: scoreCandidate(iface.Name, iface.HardwareAddr.String(), ip4),
			})
		}
	}
	sortCandidates(out)
	if len(out) == 0 {
		out = []Candidate{{IP: "127.0.0.1", Iface: "loopback"}}
	}
	return out
}

func localIP() string { return candidates()[0].IP }

// pairURL encodes every candidate host; the phone tries them in order.
// The scheme is ymbridge (the app's current name); the phone also
// accepts the old textbridge scheme, so QR codes printed by older
// laptop builds keep working.
func pairURL(code string, cands []Candidate) string {
	hosts := make([]string, len(cands))
	for i, c := range cands {
		hosts[i] = c.IP
	}
	return fmt.Sprintf("ymbridge://pair?host=%s&hosts=%s&port=%d&code=%s",
		hosts[0], strings.Join(hosts, ","), httpPort, code)
}

// discoveryReply answers a UDP discovery probe, or returns "" for
// anything else. Both the current "YMBRIDGE?" and the legacy
// "TEXTBRIDGE?" probes are accepted, and the reply uses the matching
// prefix so old and new phone builds each hear what they expect.
func discoveryReply(probe string, cands []Candidate) string {
	var prefix string
	switch {
	case strings.HasPrefix(probe, "YMBRIDGE?"):
		prefix = "YMBRIDGE!"
	case strings.HasPrefix(probe, "TEXTBRIDGE?"):
		prefix = "TEXTBRIDGE!"
	default:
		return ""
	}
	hosts := make([]string, len(cands))
	for i, c := range cands {
		hosts[i] = c.IP
	}
	return fmt.Sprintf("%s %s %d %s", prefix, hosts[0], httpPort, strings.Join(hosts, ","))
}

// UDP discovery: phone broadcasts "YMBRIDGE?" (older builds:
// "TEXTBRIDGE?") and we reply with our address.
func discovery() {
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: udpPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		log.Println("discovery off:", err)
		return
	}
	defer conn.Close()
	buf := make([]byte, 256)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		// The phone trusts the packet's source address most (that is
		// by construction an interface it can reach); the ranked
		// candidate list follows as fallbacks.
		if reply := discoveryReply(string(buf[:n]), candidates()); reply != "" {
			_, _ = conn.WriteToUDP([]byte(reply), remote)
		}
	}
}

// App bundles everything the GUI / console front-end needs.
type App struct {
	hub      *Hub
	store    *Store
	files    *FileStore
	code     string
	dir      string // per-user data folder (see datadir.go), never beside the exe
	saveDir  string // where received files land
	settings Settings
}

// newMux builds the full HTTP surface: WebSocket sync, file transfer,
// and the info/QR/page endpoints used by the non-Windows front-end.
func (a *App) newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", a.hub.ws)
	mux.HandleFunc("/upload/status", a.files.handleUploadStatus)
	mux.HandleFunc("/upload", a.files.handleUpload)
	mux.HandleFunc("/upload/complete", a.files.handleUploadComplete)
	mux.HandleFunc("/download", a.files.handleDownload)
	// QR and address list are computed per request: if the hotspot is
	// connected after Ym_Bridge starts, or the IP changes, the page
	// (which polls /info.json) shows fresh values without a restart.
	mux.HandleFunc("/qr.png", func(w http.ResponseWriter, r *http.Request) {
		png, err := qrcode.Encode(pairURL(a.code, candidates()), qrcode.Medium, 320)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(png)
	})
	mux.HandleFunc("/info.json", func(w http.ResponseWriter, r *http.Request) {
		cands := candidates()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": a.code, "port": httpPort, "hosts": cands, "version": Version,
			"pair": pairURL(a.code, cands),
		})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, strings.ReplaceAll(pageHTML, "__CODE__", a.code))
	})
	return mux
}

// exeDir is the folder containing the executable. State files do
// NOT live here any more (see datadir.go); it is only used to find
// legacy state to migrate and as the update target folder. Under
// `go run`/tests it is the working directory.
func exeDir() string {
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	if strings.Contains(dir, "go-build") || strings.HasPrefix(dir, os.TempDir()) {
		dir, _ = os.Getwd()
	}
	return dir
}

func loadOrCreateCode(dir string) string {
	codePath := filepath.Join(dir, "pairing-code.txt")
	codeBytes, err := os.ReadFile(codePath)
	code := strings.TrimSpace(string(codeBytes))
	if err != nil || len(code) < 4 {
		b := make([]byte, 3)
		_, _ = rand.Read(b)
		code = strings.ToUpper(hex.EncodeToString(b))
		_ = os.WriteFile(codePath, []byte(code), 0600)
	}
	return code
}

func main() {
	primary, releaseInstance := acquireSingleInstance()
	if !primary {
		return // the running Ym_Bridge window was asked to show itself
	}
	defer releaseInstance()
	dir := dataDir()
	migrateLegacyState(dir) // move pre-2.3.1 state off the Desktop/exe folder
	code := loadOrCreateCode(dir)
	store := &Store{path: filepath.Join(dir, "notes.json")}
	store.load()
	hub := &Hub{conns: map[*client]bool{}, store: store, code: code}
	settings := loadSettings(dir)
	saveDir := resolveSaveDir(dir)
	if settings.SaveDir != "" && os.MkdirAll(settings.SaveDir, 0755) == nil {
		saveDir = settings.SaveDir // user's Settings-page choice wins
	}
	files := newFileStore(dir, saveDir, code, hub)
	app := &App{hub: hub, store: store, files: files, code: code, dir: dir, saveDir: saveDir, settings: settings}
	// Deleting a file note unregisters its transfer (the file itself
	// stays on disk); the phone can no longer download it.
	hub.onRemoved = func(removed []Note) {
		for _, n := range removed {
			if n.Kind == "file" && n.TransferID != "" {
				files.unregister(n.TransferID)
			}
		}
	}

	ln, err := listenAppPort()
	if err != nil {
		fatalStart(portBusyMessage(probeRunningYmBridge()))
		return
	}
	go discovery()
	go func() {
		if err := http.Serve(ln, app.newMux()); err != nil {
			log.Println("server stopped:", err)
		}
	}()
	runApp(app) // native GUI on Windows, console + browser elsewhere
}

// listenAppPort binds the app port. After a self-update restart
// (YMBRIDGE_AFTER_UPDATE=1) the old process may still be exiting and
// holding the port for a moment, so retry briefly instead of showing
// the "port busy" error; a normal launch fails fast as before.
func listenAppPort() (net.Listener, error) {
	addr := fmt.Sprintf(":%d", httpPort)
	ln, err := net.Listen("tcp", addr)
	if err == nil || os.Getenv("YMBRIDGE_AFTER_UPDATE") == "" {
		return ln, err
	}
	for i := 0; i < 40; i++ {
		time.Sleep(250 * time.Millisecond)
		if ln, err = net.Listen("tcp", addr); err == nil {
			return ln, nil
		}
	}
	return ln, err
}
