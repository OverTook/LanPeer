package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/ipv4"
)

const (
	protocol      = 2 // raise when the wire format changes; different versions ignore each other
	announceEvery = 5 * time.Second
	peerTTL       = 30 * time.Second
	maxSkew       = 60 * time.Second
	nonceTTL      = 3 * time.Minute // a frame stays acceptable for at most 2*maxSkew
	maxBody       = 64 << 10
	maxFrame      = 6*maxBody + 4096 // JSON escaping grows a byte to at most 6
	ratePerMinute = 10
	maxInbox      = 100
)

var multicastGroup = net.IPv4(239, 255, 71, 80)

type session struct {
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	Socket    string `json:"socket"`
	ConfigDir string `json:"config_dir"`      // Claude Code lists only sessions that share this
	Token     string `json:"token,omitempty"` // Windows only, never written to disk
	Mode      string `json:"mode,omitempty"`
	PID       int    `json:"pid,omitempty"`
}

// shortID comes from the socket, not the session ID, so the name survives /clear and /resume.
func (s session) shortID() string {
	h := sha256.Sum256([]byte(s.Socket))
	return hex.EncodeToString(h[:2])
}

type peer struct {
	name     string
	addr     string
	sessions map[string]sessionInfo // by short ID
	seen     time.Time
}

type heldMsg struct {
	At   time.Time `json:"at"`
	From string    `json:"from"`
	To   string    `json:"to"`
	Why  string    `json:"why"`
	Body string    `json:"body"`
}

type recentMsg struct {
	at  time.Time
	sum [32]byte
}

type daemon struct {
	dir string
	log *log.Logger

	mu       sync.Mutex
	cfg      config
	st       state
	keys     *keys
	sessions map[string]session // by socket
	peers    map[string]peer    // by machine ID
	nonces   map[string]time.Time
	attempts map[string][]time.Time
	accepted map[string][]recentMsg
	inbox    []heldMsg
	skew     map[string]int64 // machine name -> seconds, for doctor
}

func newDaemon(dir string, logw io.Writer) (*daemon, error) {
	cfg, err := loadConfig(dir)
	if err != nil {
		return nil, fmt.Errorf("config.toml: %w", err)
	}
	st, err := loadState(dir)
	if err != nil {
		return nil, fmt.Errorf("state.json: %w", err)
	}
	if st.MachineID == "" {
		st.MachineID = strings.ToLower(rand.Text())
		host, _ := os.Hostname()
		st.Name = cleanName(host, st.MachineID)
		if err := saveState(dir, st); err != nil {
			return nil, err
		}
	}
	d := &daemon{dir: dir, log: log.New(logw, "", log.LstdFlags), cfg: cfg, st: st,
		sessions: map[string]session{}, peers: map[string]peer{}, nonces: map[string]time.Time{},
		attempts: map[string][]time.Time{}, accepted: map[string][]recentMsg{}, skew: map[string]int64{}}
	if len(st.Key) > 0 {
		if d.keys, err = newKeys(st.Key); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func (d *daemon) peerName(s session) string { return "lanpeer-" + d.st.Name + "-" + s.shortID() }

// ---- local IPC ----

type ipcReq struct {
	Op          string   `json:"op"`
	Session     *session `json:"session,omitempty"`
	Secret      string   `json:"secret,omitempty"`
	MachineName *string  `json:"machine_name,omitempty"`
	To          string   `json:"to,omitempty"`
	Body        string   `json:"body,omitempty"`
}

type remote struct {
	Name  string      `json:"name"`
	Info  sessionInfo `json:"info"`
	Local bool        `json:"local,omitempty"`
}

type ipcResp struct {
	OK       bool             `json:"ok"`
	Msg      string           `json:"msg,omitempty"`
	Name     string           `json:"name,omitempty"`
	HasKey   bool             `json:"has_key,omitempty"`
	UDPPort  int              `json:"udp_port,omitempty"`
	TCPPort  int              `json:"tcp_port,omitempty"`
	Remotes  []remote         `json:"remotes,omitempty"`
	Machines map[string]int   `json:"machines,omitempty"` // "name (addr)" -> session count
	Sessions []string         `json:"sessions,omitempty"`
	Inbox    []heldMsg        `json:"inbox,omitempty"`
	Skew     map[string]int64 `json:"skew,omitempty"`
	Handover []session        `json:"handover,omitempty"` // answer to "quit", for the next daemon
}

func (d *daemon) serveIPC(l net.Listener, quit func()) error {
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer c.Close()
			c.SetDeadline(time.Now().Add(15 * time.Second))
			var r ipcReq
			if json.NewDecoder(c).Decode(&r) != nil {
				return
			}
			json.NewEncoder(c).Encode(d.handleIPC(r))
			if r.Op == "quit" {
				quit()
			}
		}()
	}
}

func (d *daemon) handleIPC(r ipcReq) ipcResp {
	if r.Op == "send" {
		return d.send(r)
	}
	if r.Secret != "" || r.MachineName != nil {
		if err := d.configure(r.Secret, r.MachineName); err != nil {
			d.log.Print("configure: ", err)
			return ipcResp{Msg: err.Error()}
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch r.Op {
	case "register":
		d.register(r.Session)
	case "restore": // from the previous daemon; a hook that already reached this one knows better
		if r.Session != nil && d.sessions[r.Session.Socket].Socket == "" {
			d.register(r.Session)
		}
	case "unregister":
		// After /clear the new session may already own this socket.
		if r.Session != nil && d.sessions[r.Session.Socket].SessionID == r.Session.SessionID {
			delete(d.sessions, r.Session.Socket)
		}
	case "status":
		out := ipcResp{OK: true, Name: d.st.Name, HasKey: d.keys != nil, UDPPort: d.cfg.UDPPort, TCPPort: d.cfg.TCPPort,
			Remotes: d.remotes(r.Session), Machines: map[string]int{}, Skew: map[string]int64{}, Inbox: append([]heldMsg(nil), d.inbox...)}
		for _, p := range d.peers {
			if time.Since(p.seen) < peerTTL {
				out.Machines[p.name+" ("+p.addr+")"] = len(p.sessions)
			}
		}
		for _, s := range d.sessions {
			mode := s.Mode
			if mode == "" {
				mode = "mode unknown"
			}
			out.Sessions = append(out.Sessions, s.info().line(d.peerName(s))+"  ·  "+mode)
		}
		sort.Strings(out.Sessions)
		for k, v := range d.skew {
			out.Skew[k] = v
		}
		return out
	case "quit":
		out := ipcResp{OK: true}
		for _, s := range d.sessions {
			out.Handover = append(out.Handover, s)
		}
		return out
	default:
		return ipcResp{Msg: "unknown op"}
	}
	return ipcResp{OK: true}
}

// configure stores the derived key and machine name handed over by the SessionStart hook.
func (d *daemon) configure(secret string, name *string) error {
	var master []byte
	var ks *keys
	if secret != "" {
		var err error
		if master, err = deriveMaster(secret); err != nil {
			return err
		}
		if ks, err = newKeys(master); err != nil {
			return err
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	st := d.st
	if name != nil {
		n := *name
		if n == "" {
			n, _ = os.Hostname()
		}
		st.Name = cleanName(n, st.MachineID)
	}
	if ks != nil {
		st.Key = master
	}
	if st.Name == d.st.Name && bytes.Equal(st.Key, d.st.Key) {
		return nil
	}
	if err := saveState(d.dir, st); err != nil {
		return err
	}
	if !bytes.Equal(st.Key, d.st.Key) {
		d.keys, d.peers = ks, map[string]peer{}
		d.log.Print("key updated")
	}
	d.st = st
	return nil
}

func (d *daemon) register(s *session) {
	if s == nil || s.Socket == "" {
		return
	}
	old := d.sessions[s.Socket]
	if s.Mode == "" {
		s.Mode = old.Mode
	}
	// Claude Code treats plan mode entered from a bypassing session as bypassing.
	if s.Mode == "plan" && old.Mode == "bypassPermissions" {
		s.Mode = old.Mode
	}
	d.sessions[s.Socket] = *s
}

// remotes lists what viewer's own ListAgents cannot show: other PCs, and sessions here under another config folder.
func (d *daemon) remotes(viewer *session) []remote {
	var out []remote
	for _, s := range d.sessions {
		if viewer != nil && s.ConfigDir != viewer.ConfigDir {
			out = append(out, remote{d.peerName(s), s.info(), true})
		}
	}
	for _, p := range d.peers {
		if time.Since(p.seen) >= peerTTL {
			continue
		}
		for id, info := range p.sessions {
			out = append(out, remote{"lanpeer-" + p.name + "-" + id, info, false})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ---- wire ----

type wireReq struct {
	Kind     string    `json:"kind"` // "hello" or "msg"
	TS       int64     `json:"ts"`
	Dst      string    `json:"dst,omitempty"` // machine ID, so a frame cannot be replayed to another PC
	Announce *announce `json:"announce,omitempty"`
	From     string    `json:"from,omitempty"`
	To       string    `json:"to,omitempty"`
	Body     string    `json:"body,omitempty"`
}

type wireResp struct {
	OK       bool      `json:"ok"`
	Msg      string    `json:"msg,omitempty"`
	Announce *announce `json:"announce,omitempty"`
}

func writeFrame(w io.Writer, b []byte) error {
	_, err := w.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...))
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var n uint32
	if err := binary.Read(r, binary.BigEndian, &n); err != nil {
		return nil, err
	}
	if n > maxFrame {
		return nil, errors.New("frame too large")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

// call sends one sealed request; the reply is bound to it through the request nonce.
func call(k *keys, addr string, req wireReq) (resp wireResp, err error) {
	c, err := net.DialTimeout("tcp4", addr, 3*time.Second)
	if err != nil {
		return resp, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(8 * time.Second))
	req.TS = time.Now().Unix()
	b, _ := json.Marshal(req)
	box := k.seal(b, "req")
	if err = writeFrame(c, box); err != nil {
		return resp, err
	}
	rb, err := readFrame(c)
	if err != nil {
		return resp, fmt.Errorf("no answer from the other PC (its secret or clock may differ): %w", err)
	}
	plain, _, err := k.open(rb, "resp"+string(box[:24]))
	if err != nil {
		return resp, err
	}
	return resp, json.Unmarshal(plain, &resp)
}

// fresh checks the clock window and records the nonce. Call with d.mu held, after authentication.
func (d *daemon) fresh(ts int64, nonce string) bool {
	if skew := time.Since(time.Unix(ts, 0)); skew > maxSkew || skew < -maxSkew {
		return false
	}
	if _, dup := d.nonces[nonce]; dup {
		return false
	}
	d.nonces[nonce] = time.Now()
	return true
}

func (d *daemon) serveTCP(l net.Listener) error {
	slots := make(chan struct{}, 32)
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		slots <- struct{}{}
		go func() {
			defer func() { c.Close(); <-slots }()
			c.SetDeadline(time.Now().Add(10 * time.Second))
			d.handleConn(c)
		}()
	}
}

// handleConn hangs up without a word on anything that is not authentic, current and new.
func (d *daemon) handleConn(c net.Conn) {
	d.mu.Lock()
	k := d.keys
	d.mu.Unlock()
	if k == nil {
		return
	}
	box, err := readFrame(c)
	if err != nil {
		return
	}
	plain, nonce, err := k.open(box, "req")
	if err != nil {
		return
	}
	var r wireReq
	if json.Unmarshal(plain, &r) != nil {
		return
	}
	d.mu.Lock()
	ok := d.fresh(r.TS, nonce)
	me := d.st.MachineID
	d.mu.Unlock()
	if !ok {
		return
	}
	var resp wireResp
	switch {
	case r.Kind == "hello" && r.Announce != nil:
		host, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		d.learn(k, *r.Announce, host, 0)
		a := d.announcement()
		resp = wireResp{OK: true, Announce: a}
	case r.Kind == "msg" && r.Dst == me:
		resp.OK, resp.Msg = d.receive(r)
	default:
		return
	}
	b, _ := json.Marshal(resp)
	writeFrame(c, k.seal(b, "resp"+nonce))
}

// ---- sending ----

func (d *daemon) send(r ipcReq) ipcResp {
	fail := func(m string) ipcResp { return ipcResp{Msg: m} }
	if r.Session == nil || r.Session.Socket == "" {
		return fail("This session has no messaging socket, so it cannot send.")
	}
	if len(r.Body) > maxBody {
		return fail(fmt.Sprintf("The message is too large (%d bytes, the limit is %d).", len(r.Body), maxBody))
	}
	d.mu.Lock()
	d.register(r.Session)
	req := wireReq{Kind: "msg", From: d.peerName(*r.Session), To: r.To, Body: r.Body}
	k, addr, matches, local := d.keys, "", 0, false
	for _, s := range d.sessions {
		if d.peerName(s) == r.To {
			matches++
			local = true
		}
	}
	for id, p := range d.peers {
		if time.Since(p.seen) >= peerTTL {
			continue
		}
		for sid := range p.sessions {
			if "lanpeer-"+p.name+"-"+sid == r.To {
				matches++
				addr, req.Dst = p.addr, id
			}
		}
	}
	d.mu.Unlock()
	switch {
	case r.To == req.From:
		return fail("A session cannot send to itself.")
	case local && matches == 1:
		ok, msg := d.receive(req)
		return ipcResp{OK: ok, Msg: msg}
	case k == nil:
		return fail("No lanpeer secret is set.")
	case matches == 0:
		return fail("'" + r.To + "' is not reachable right now. Check ListAgents again.")
	case matches > 1:
		return fail("'" + r.To + "' matches more than one session. Give each PC a different machine_name.")
	}
	resp, err := call(k, addr, req)
	if err != nil {
		return fail("Delivery was not confirmed: " + err.Error())
	}
	return ipcResp{OK: resp.OK, Msg: resp.Msg}
}

// ---- receiving ----

var peerNameRe = regexp.MustCompile(`^lanpeer-[A-Za-z0-9-]{1,64}$`)

func (d *daemon) receive(r wireReq) (bool, string) {
	if !peerNameRe.MatchString(r.From) || len(r.Body) > maxBody {
		return false, "Invalid message."
	}
	// Bodies reach a terminal through `lanpeer inbox`: drop control characters.
	body := dropControls(r.Body)
	id := r.To[strings.LastIndex(r.To, "-")+1:]
	now := time.Now()
	sum := sha256.Sum256([]byte(r.To + "\x00" + body))

	d.mu.Lock()
	var s session
	for _, c := range d.sessions {
		if c.shortID() == id {
			s = c
		}
	}
	if s.Socket == "" {
		d.mu.Unlock()
		return false, "That session no longer exists on the receiving PC. Check ListAgents again."
	}
	tries := d.attempts[r.From][:0]
	for _, t := range d.attempts[r.From] {
		if now.Sub(t) < time.Minute {
			tries = append(tries, t)
		}
	}
	d.attempts[r.From] = append(tries, now)
	if len(tries) >= ratePerMinute {
		d.attempts[r.From] = tries
		d.mu.Unlock()
		return false, fmt.Sprintf("Dropped: over the limit of %d messages a minute. Try again shortly.", ratePerMinute)
	}
	for _, m := range d.accepted[r.From] {
		if m.sum == sum && now.Sub(m.at) < time.Minute {
			d.mu.Unlock()
			return false, "Dropped: the same message was already received within the last minute."
		}
	}
	d.accepted[r.From] = append(d.accepted[r.From], recentMsg{now, sum})
	if (s.Mode == "" || s.Mode == "bypassPermissions") && !d.cfg.AllowBypass {
		why := "the session is in bypassPermissions mode"
		if s.Mode == "" {
			why = "the session's permission mode is not known yet"
		}
		d.inbox = append(d.inbox, heldMsg{now, r.From, r.To, why, body})
		if len(d.inbox) > maxInbox {
			d.inbox = d.inbox[1:]
		}
		d.mu.Unlock()
		return false, "Not delivered: held on the receiving PC (" + why + "). The user can read it there with `lanpeer inbox`, so do not send it again."
	}
	d.mu.Unlock()

	if err := deliver(s, envelope(r.From, body)); err != nil {
		d.log.Printf("deliver to %s: %v", id, err)
		d.mu.Lock() // allow a retry of the same text
		kept := d.accepted[r.From][:0]
		for _, m := range d.accepted[r.From] {
			if m.sum != sum {
				kept = append(kept, m)
			}
		}
		d.accepted[r.From] = kept
		d.mu.Unlock()
		return false, "Could not write to the receiving session's socket."
	}
	return true, "The receiving lanpeer wrote the message to the session's socket. This does not mean it was read."
}

// envelope wraps a message like the built-in SendMessage does, so Claude Code shows who sent it (undocumented, seen in 2.1.358).
// from-mode is left out: it vouches for the sender's permission mode, which lanpeer does not know for sure.
func envelope(from, body string) string {
	body = strings.ReplaceAll(body, "</cross-session-message", `<\/cross-session-message`)
	return fmt.Sprintf("<cross-session-message from=\"%s\" from-name=\"%s\">\n%s\n</cross-session-message>", from, from, body)
}

// deliver writes one message line to a session's inbox (undocumented format, seen in 2.1.358).
func deliver(s session, text string) error {
	c, err := dialLocal(s.Socket, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf) // Encode ends each value with a newline
	if s.Token != "" {
		enc.Encode(map[string]string{"type": "auth", "token": s.Token})
	}
	enc.Encode(map[string]any{"type": "user", "message": map[string]string{"role": "user", "content": text}})
	if _, err := c.Write(buf.Bytes()); err != nil {
		return err
	}
	// A rejected token shows up only as a hang-up.
	c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := bufio.NewReader(c).ReadByte(); err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		var ne net.Error
		if !errors.As(err, &ne) || !ne.Timeout() {
			return fmt.Errorf("session closed the connection: %w", err)
		}
	}
	return nil
}

// ---- discovery ----

func (d *daemon) announcement() *announce {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.keys == nil {
		return nil
	}
	a := announce{V: protocol, MachineID: d.st.MachineID, Name: d.st.Name, Port: d.cfg.TCPPort,
		TS: time.Now().Unix(), Nonce: rand.Text(), Sessions: []annoSession{}}
	for _, s := range d.sessions {
		info, _ := json.Marshal(s.info())
		a.Sessions = append(a.Sessions, annoSession{s.shortID(), d.keys.seal(info, "info")})
	}
	a.HMAC = d.keys.mac(a)
	return &a
}

// learn records a peer from an announcement. port overrides the advertised one when non-zero.
func (d *daemon) learn(k *keys, a announce, host string, port int) {
	if !k.verify(a) {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if k != d.keys || a.MachineID == d.st.MachineID {
		return
	}
	name := cleanName(a.Name, a.MachineID)
	if s := time.Now().Unix() - a.TS; s > 60 || s < -60 {
		d.skew[name] = s
	} else {
		delete(d.skew, name)
	}
	if !d.fresh(a.TS, a.Nonce) {
		return
	}
	if port == 0 {
		port = a.Port
	}
	p := peer{name: name, addr: net.JoinHostPort(host, strconv.Itoa(port)), sessions: map[string]sessionInfo{}, seen: time.Now()}
	for _, s := range a.Sessions {
		var info sessionInfo
		if b, _, err := k.open(s.Info, "info"); err == nil && json.Unmarshal(b, &info) == nil {
			p.sessions[cleanName(s.ID, a.MachineID)] = info
		}
	}
	d.peers[a.MachineID] = p
}

func (d *daemon) listenUDP(pc net.PacketConn) error {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := pc.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if err != nil { // Windows reports ICMP unreachable here
			time.Sleep(10 * time.Millisecond)
			continue
		}
		d.mu.Lock()
		k := d.keys
		d.mu.Unlock()
		var a announce
		if k != nil && json.Unmarshal(buf[:n], &a) == nil {
			d.learn(k, a, from.(*net.UDPAddr).IP.String(), 0)
		}
	}
}

func (d *daemon) broadcast(pc net.PacketConn, a *announce) {
	b, _ := json.Marshal(a)
	p4 := ipv4.NewPacketConn(pc)
	d.mu.Lock()
	port := d.cfg.UDPPort
	d.mu.Unlock()
	ifs, _ := net.Interfaces()
	for _, ifi := range ifs {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		if ifi.Flags&net.FlagMulticast != 0 {
			g := &net.UDPAddr{IP: multicastGroup, Port: port}
			p4.JoinGroup(&ifi, g) // repeated for interfaces that appeared later; fails harmlessly when joined
			if p4.SetMulticastInterface(&ifi) == nil {
				pc.WriteTo(b, g)
			}
		}
		addrs, _ := ifi.Addrs()
		for _, ad := range addrs {
			if n, ok := ad.(*net.IPNet); ok && n.IP.To4() != nil && len(n.Mask) == 4 && ifi.Flags&net.FlagBroadcast != 0 {
				ip := make(net.IP, 4)
				for i := range ip {
					ip[i] = n.IP.To4()[i] | ^n.Mask[i]
				}
				pc.WriteTo(b, &net.UDPAddr{IP: ip, Port: port})
			}
		}
	}
}

func (d *daemon) greet(addr string) {
	d.mu.Lock()
	k := d.keys
	d.mu.Unlock()
	host, port, err := net.SplitHostPort(addr)
	if err != nil || k == nil {
		return
	}
	resp, err := call(k, addr, wireReq{Kind: "hello", Announce: d.announcement()})
	if err == nil && resp.Announce != nil {
		p, _ := strconv.Atoi(port)
		d.learn(k, *resp.Announce, host, p)
	}
}

func (d *daemon) tick(pc net.PacketConn) {
	d.sweep()
	if cfg, err := loadConfig(d.dir); err != nil {
		d.log.Print("config.toml: ", err)
	} else {
		d.mu.Lock() // ports and bind need a restart
		d.cfg.Peers, d.cfg.AllowBypass = cfg.Peers, cfg.AllowBypass
		d.mu.Unlock()
	}
	a := d.announcement()
	if a == nil {
		return
	}
	d.broadcast(pc, a)
	d.mu.Lock()
	manual := d.cfg.Peers
	d.mu.Unlock()
	for _, p := range manual {
		go d.greet(p)
	}
}

// sweep forgets sessions that died without SessionEnd, and expired bookkeeping.
func (d *daemon) sweep() {
	d.mu.Lock()
	socks := make([]string, 0, len(d.sessions))
	for s := range d.sessions {
		socks = append(socks, s)
	}
	d.mu.Unlock()
	for _, s := range socks {
		c, err := dialLocal(s, time.Second)
		if err == nil {
			c.Close()
		} else if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
			d.mu.Lock()
			delete(d.sessions, s)
			d.mu.Unlock()
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	for n, t := range d.nonces {
		if now.Sub(t) > nonceTTL {
			delete(d.nonces, n)
		}
	}
	for id, p := range d.peers {
		if now.Sub(p.seen) >= peerTTL {
			delete(d.peers, id)
		}
	}
	for f, ts := range d.attempts {
		if now.Sub(ts[len(ts)-1]) > time.Minute {
			delete(d.attempts, f)
			delete(d.accepted, f)
		}
	}
}

// baseName handles both separators: a folder may come from either OS family.
func baseName(p string) string {
	p = strings.TrimRight(p, `/\`)
	return p[strings.LastIndexAny(p, `/\`)+1:]
}

func runDaemon() error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := ipcCall(ipcReq{Op: "status"}, time.Second); err == nil {
		return errors.New("already running")
	}
	logf, err := os.Create(filepath.Join(dir, "daemon.log"))
	if err != nil {
		return err
	}
	defer logf.Close()
	d, err := newDaemon(dir, io.MultiWriter(logf, os.Stderr))
	if err != nil {
		fmt.Fprintln(logf, err)
		return err
	}
	fatal := func(err error) error { d.log.Print(err); return err }
	tcp, err := net.Listen("tcp4", net.JoinHostPort(d.cfg.Bind, strconv.Itoa(d.cfg.TCPPort)))
	if err != nil {
		return fatal(err)
	}
	udp, err := net.ListenPacket("udp4", net.JoinHostPort(d.cfg.Bind, strconv.Itoa(d.cfg.UDPPort)))
	if err != nil {
		return fatal(err)
	}
	addr, err := newIPCAddr(dir)
	if err != nil {
		return fatal(err)
	}
	ipc, err := listenLocal(addr)
	if err != nil {
		return fatal(err)
	}
	d.log.Printf("started as %s, tcp %d, udp %d", d.st.Name, d.cfg.TCPPort, d.cfg.UDPPort)
	done := make(chan error, 4)
	go func() { done <- d.serveTCP(tcp) }()
	go func() { done <- d.listenUDP(udp) }()
	go func() { done <- d.serveIPC(ipc, func() { done <- nil }) }()
	go func() {
		for {
			d.tick(udp)
			time.Sleep(announceEvery)
		}
	}()
	err = <-done
	ipc.Close()
	return err
}

func ipcCall(r ipcReq, timeout time.Duration) (out ipcResp, err error) {
	dir, err := dataDir()
	if err != nil {
		return out, err
	}
	addr, err := ipcAddr(dir)
	if err != nil {
		return out, err
	}
	c, err := dialLocal(addr, min(timeout, time.Second))
	if err != nil {
		return out, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	if err = json.NewEncoder(c).Encode(r); err != nil {
		return out, err
	}
	return out, json.NewDecoder(c).Decode(&out)
}
