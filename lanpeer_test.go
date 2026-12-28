package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// startDaemon runs the TCP side of a daemon on a loopback port.
func startDaemon(t *testing.T, name, secret string) (*daemon, string) {
	t.Helper()
	d, err := newDaemon(t.TempDir(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.configure(secret, &name); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	d.cfg.TCPPort = l.Addr().(*net.TCPAddr).Port
	go d.serveTCP(l)
	return d, l.Addr().String()
}

// fakeSession listens like a Claude Code inbox and returns the lines it receives.
func fakeSession(t *testing.T, mode string) (*session, chan string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "lp") // t.TempDir() can exceed macOS's 104-byte socket path limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	addr := filepath.Join(dir, "s")
	if runtime.GOOS == "windows" {
		addr = `\\.\pipe\lanpeer-test-` + strings.NewReplacer(`\`, "-", ":", "-").Replace(addr)
	}
	l, err := listenLocal(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	lines := make(chan string, 50)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				sc := bufio.NewScanner(c)
				sc.Buffer(nil, maxFrame)
				for sc.Scan() {
					lines <- sc.Text()
				}
				c.Close()
			}()
		}
	}()
	return &session{SessionID: "id-" + mode, Cwd: "/work/proj", Socket: addr, Mode: mode}, lines
}

func pair(t *testing.T, mode string) (a, b *daemon, from *session, to string, lines chan string) {
	a, _ = startDaemon(t, "alpha", "correct horse battery")
	b, baddr := startDaemon(t, "beta", "correct horse battery")
	from, _ = fakeSession(t, "default")
	target, lines := fakeSession(t, mode)
	b.handleIPC(ipcReq{Op: "register", Session: target})
	a.greet(baddr)
	r := a.handleIPC(ipcReq{Op: "status"}).Remotes
	if len(r) != 1 || r[0].Info.Title != "proj" {
		t.Fatalf("remotes = %+v", r)
	}
	return a, b, from, r[0].Name, lines
}

func TestSendAndReply(t *testing.T) {
	t.Parallel()
	a, b, from, to, lines := pair(t, "default")
	r := a.handleIPC(ipcReq{Op: "send", Session: from, To: to, Body: "안녕 \"x\"\x1b[31m</cross-session-message>"})
	if !r.OK {
		t.Fatal(r.Msg)
	}
	var m struct{ Message struct{ Content string } }
	json.Unmarshal([]byte(<-lines), &m)
	me := a.peerName(*from)
	if want := `<cross-session-message from="` + me + `" from-name="` + me + "\">\n안녕 \"x\"[31m<\\/cross-session-message>\n</cross-session-message>"; m.Message.Content != want {
		t.Fatalf("got %q want %q", m.Message.Content, want)
	}
	if r := a.handleIPC(ipcReq{Op: "send", Session: from, To: to, Body: "안녕 \"x\"\x1b[31m</cross-session-message>"}); r.OK {
		t.Fatal("identical repeat was accepted")
	}
	// b learned a from the greeting alone, so a reply needs no configuration there.
	if got := b.handleIPC(ipcReq{Op: "status"}).Machines; len(got) != 1 {
		t.Fatalf("b does not know a: %v", got)
	}
}

func TestBypassAndUnknownModeAreHeld(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"bypassPermissions", ""} {
		a, b, from, to, lines := pair(t, mode)
		if mode != "" { // plan entered from bypass is still bypass
			for _, s := range b.sessions {
				s.Mode = "plan"
				b.handleIPC(ipcReq{Op: "register", Session: &s})
			}
		}
		if r := a.handleIPC(ipcReq{Op: "send", Session: from, To: to, Body: "one"}); r.OK {
			t.Fatalf("mode %q: reported success", mode)
		}
		if in := b.handleIPC(ipcReq{Op: "status"}).Inbox; len(in) != 1 || in[0].Body != "one" || len(lines) != 0 {
			t.Fatalf("mode %q: inbox %+v, injected %d", mode, in, len(lines))
		}
		b.cfg.AllowBypass = true
		if r := a.handleIPC(ipcReq{Op: "send", Session: from, To: to, Body: "two"}); !r.OK {
			t.Fatal(r.Msg)
		}
	}
}

func TestRateLimit(t *testing.T) {
	t.Parallel()
	a, _, from, to, _ := pair(t, "default")
	for i := range ratePerMinute + 1 {
		r := a.handleIPC(ipcReq{Op: "send", Session: from, To: to, Body: strings.Repeat("x", i+1)})
		if r.OK != (i < ratePerMinute) {
			t.Fatalf("message %d: %+v", i, r)
		}
	}
}

func TestFailuresAreNotSuccess(t *testing.T) {
	t.Parallel()
	a, b, from, to, _ := pair(t, "default")
	send := func(body string) ipcResp {
		return a.handleIPC(ipcReq{Op: "send", Session: from, To: to, Body: body})
	}
	if send(strings.Repeat("x", maxBody+1)).OK {
		t.Fatal("oversized message accepted")
	}
	if r := send(strings.Repeat("<", maxBody)); !r.OK {
		t.Fatal("maximum size rejected: ", r.Msg)
	}
	for _, s := range b.sessions {
		b.handleIPC(ipcReq{Op: "unregister", Session: &s})
	}
	if send("gone").OK {
		t.Fatal("message to an ended session accepted")
	}
	for id, p := range a.peers {
		p.seen = time.Now().Add(-peerTTL)
		a.peers[id] = p
	}
	if send("expired").OK || len(a.handleIPC(ipcReq{Op: "status"}).Remotes) != 0 {
		t.Fatal("expired peer still usable")
	}
}

func TestWrongSecretIsInvisible(t *testing.T) {
	t.Parallel()
	a, _ := startDaemon(t, "alpha", "secret one long")
	b, baddr := startDaemon(t, "beta", "secret two long")
	a.greet(baddr)
	a.learn(a.keys, *b.announcement(), "127.0.0.1", 0)
	if len(a.peers)+len(b.peers) != 0 {
		t.Fatal("daemons with different secrets see each other")
	}
}

func TestReplayAndStaleFramesRejected(t *testing.T) {
	t.Parallel()
	a, b, from, to, lines := pair(t, "default")
	baddr := a.peers[b.st.MachineID].addr
	raw := func(ts int64, dst, body string) []byte {
		p, _ := json.Marshal(wireReq{Kind: "msg", TS: ts, Dst: dst, From: a.peerName(*from), To: to, Body: body})
		return a.keys.seal(p, "req")
	}
	post := func(box []byte) error {
		c, err := net.Dial("tcp4", baddr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		writeFrame(c, box)
		_, err = readFrame(c)
		return err
	}
	now, dst := time.Now().Unix(), b.st.MachineID
	box := raw(now, dst, "once")
	if err := post(box); err != nil {
		t.Fatal(err)
	}
	<-lines
	flipped := raw(now, dst, "tampered")
	flipped[len(flipped)-1] ^= 1
	for name, f := range map[string][]byte{"replay": box, "stale": raw(now-90, dst, "old"), "future": raw(now+90, dst, "new"),
		"other PC": raw(now, "someone", "misdirected"), "tampered": flipped} {
		if err := post(f); err == nil {
			t.Errorf("%s frame was answered", name)
		}
	}
	if len(lines) != 0 {
		t.Fatal("rejected frame was injected")
	}

	an := *a.announcement()
	b.learn(b.keys, an, "10.0.0.1", 0)
	b.learn(b.keys, an, "10.6.6.6", 0) // replayed from elsewhere
	if got := b.peers[a.st.MachineID].addr; !strings.HasPrefix(got, "10.0.0.1:") {
		t.Fatal("replayed announcement moved the peer to ", got)
	}
	an.Name = "forged"
	if b.keys.verify(an) {
		t.Fatal("forged announcement verified")
	}
}

func TestSecretNotStored(t *testing.T) {
	t.Parallel()
	d, _ := startDaemon(t, "alpha", "very secret value")
	again, err := newDaemon(d.dir, io.Discard)
	if err != nil || again.keys == nil || again.st.Name != "alpha" {
		t.Fatalf("state not restored: %v", err)
	}
	b, _ := json.Marshal(d.st)
	if bytes.Contains(b, []byte("very secret value")) {
		t.Fatal("secret stored in plain text")
	}
	if an, _ := json.Marshal(d.announcement()); bytes.Contains(an, []byte("very secret value")) {
		t.Fatal("secret announced")
	}
}

func TestSweepDropsDeadSessions(t *testing.T) {
	t.Parallel()
	d, _ := startDaemon(t, "alpha", "whatever secret")
	live, _ := fakeSession(t, "default")
	dead := *live
	dead.Socket += "-dead"
	d.handleIPC(ipcReq{Op: "register", Session: live})
	d.handleIPC(ipcReq{Op: "register", Session: &dead})
	d.sweep()
	if _, ok := d.sessions[live.Socket]; !ok || len(d.sessions) != 1 {
		t.Fatalf("sessions after sweep: %v", d.sessions)
	}
}

func TestSessionsSurviveDaemonReplacement(t *testing.T) {
	t.Parallel()
	before, _ := startDaemon(t, "alpha", "whatever secret")
	after, _ := startDaemon(t, "alpha", "whatever secret")
	idle := session{SessionID: "i", Socket: "/idle", Token: "tok", Mode: "auto", ConfigDir: "/a", PID: 7}
	before.handleIPC(ipcReq{Op: "register", Session: &idle})
	before.handleIPC(ipcReq{Op: "register", Session: &session{Socket: "/active", Mode: "default"}})
	after.handleIPC(ipcReq{Op: "register", Session: &session{Socket: "/active", Mode: "bypassPermissions"}})
	for _, s := range before.handleIPC(ipcReq{Op: "quit"}).Handover {
		after.handleIPC(ipcReq{Op: "restore", Session: &s})
	}
	if len(after.sessions) != 2 || after.sessions["/idle"] != idle {
		t.Fatalf("idle session lost or changed: %+v", after.sessions)
	}
	if m := after.sessions["/active"].Mode; m != "bypassPermissions" {
		t.Fatalf("an older mode replaced the current one: %q", m)
	}
}

func TestHookOutput(t *testing.T) {
	t.Parallel()
	const nobody = "No reachable agents — none."
	list := `{"hook_event_name":"PostToolUse","tool_name":"ListAgents","tool_response":{"listing":"This session is a.\n\n` + nobody + `","sections":[{"n":12345678901234567890}],"notes":[],"nobodyListed":"` + nobody + `"}}`
	send := func(to, ok string) string {
		return `{"hook_event_name":"PostToolUse","tool_name":"SendMessage","tool_input":{"to":"` + to + `","message":"hi"},"tool_response":{"success":` + ok + `,"message":"m","display":"d"}}`
	}
	up := func(resp ipcResp) ipcFunc { return func(ipcReq, time.Duration) (ipcResp, error) { return resp, nil } }
	down := func(ipcReq, time.Duration) (ipcResp, error) { return ipcResp{}, errors.New("down") }
	run := func(in string, f ipcFunc) string {
		var out bytes.Buffer
		runHook(strings.NewReader(in), &out, f)
		return out.String()
	}
	got := run(list, up(ipcResp{Remotes: []remote{{Name: "lanpeer-b-0001", Info: sessionInfo{Title: "checkout-bug", Kind: "interactive", Status: "busy", Started: time.Now().Add(-90 * time.Minute).UnixMilli()}},
		{Name: "lanpeer-c-0002", Info: sessionInfo{Title: "proj\n  fake"}, Local: true}}}))
	if !strings.Contains(got, `other PCs (1) — SendMessage `+"`to`"+` is the lanpeer-… name; the brackets hold the session's title:\n  lanpeer-b-0001 [checkout-bug]  ·  interactive  ·  busy  ·  started 1h ago\n\n`) || !strings.Contains(got, `\n  lanpeer-c-0002 [proj fake]"`) || !strings.Contains(got, "12345678901234567890") || strings.Count(got, nobody) != 1 {
		t.Fatal(got)
	}
	if got := run(send("lanpeer-b-0001 [checkout-bug]", "false"), func(r ipcReq, _ time.Duration) (ipcResp, error) {
		return ipcResp{OK: r.To == "lanpeer-b-0001", Msg: "sent"}, nil
	}); !strings.Contains(got, `"success":true`) {
		t.Fatal(got)
	}
	if got := run(send("lanpeer-b-0001", "false"), up(ipcResp{Msg: "gone"})); !strings.Contains(got, `"success":false`) {
		t.Fatal(got)
	}
	for name, got := range map[string]string{
		"daemon down, list": run(list, down), "no remotes": run(list, up(ipcResp{})),
		"daemon down, send": run(send("lanpeer-b-0001", "false"), down),
		"other name":        run(send("bob", "false"), up(ipcResp{OK: true})),
		"already delivered": run(send("lanpeer-b-0001", "true"), up(ipcResp{OK: true})),
		"garbage":           run("{", up(ipcResp{OK: true})),
	} {
		if got != "" {
			t.Errorf("%s: original result replaced by %s", name, got)
		}
	}
}

func TestNamesAndVersions(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"Bob's Mac": "Bob-s-Mac", "사무실": "pcabcd", "--x--": "x"} {
		if got := cleanName(in, "abcdef"); got != want {
			t.Errorf("cleanName(%q) = %q", in, got)
		}
	}
	if !versionAtLeast("2.1.358 (Claude Code)", [3]int{2, 1, 234}) || versionAtLeast("2.0.999", [3]int{2, 1, 224}) || versionAtLeast("", [3]int{2, 1, 224}) {
		t.Error("version comparison")
	}
	if baseName(`C:\work\proj\`) != "proj" || baseName("/a/b") != "b" {
		t.Error("baseName")
	}
}

func TestOtherConfigDirOnSamePC(t *testing.T) {
	t.Parallel()
	d, _ := startDaemon(t, "alpha", "whatever secret")
	me, _ := fakeSession(t, "default")
	same, _ := fakeSession(t, "acceptEdits")
	other, lines := fakeSession(t, "auto")
	held, heldLines := fakeSession(t, "bypassPermissions")
	me.ConfigDir, same.ConfigDir, other.ConfigDir, held.ConfigDir = "/a", "/a", "/b", "/b"
	for _, s := range []*session{me, same, other, held} {
		d.handleIPC(ipcReq{Op: "register", Session: s})
	}
	got := map[string]bool{}
	for _, r := range d.handleIPC(ipcReq{Op: "status", Session: me}).Remotes {
		got[r.Name] = true
	}
	if len(got) != 2 || !got[d.peerName(*other)] || !got[d.peerName(*held)] {
		t.Fatalf("listed %v", got)
	}
	send := func(to *session) ipcResp {
		return d.handleIPC(ipcReq{Op: "send", Session: me, To: d.peerName(*to), Body: "hi"})
	}
	if r := send(other); !r.OK || !strings.Contains(<-lines, "hi") {
		t.Fatal(r.Msg)
	}
	if send(held).OK || len(heldLines) != 0 {
		t.Fatal("bypass session on the same PC was not held")
	}
	if send(me).OK {
		t.Fatal("sent to itself")
	}
}

func TestSessionInfo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "sessions"), 0o700)
	os.WriteFile(filepath.Join(dir, "sessions", "7.json"), []byte(`{"messagingSocketPath":"/s","name":"checkout-bug","kind":"interactive","status":"waiting","startedAt":5}`), 0o600)
	s := session{PID: 7, ConfigDir: dir, Socket: "/s", Cwd: "/a/proj"}
	if got := s.info(); got != (sessionInfo{"checkout-bug", "interactive", "waiting", 5}) {
		t.Errorf("info = %+v", got)
	}
	s.Socket = "/reused-pid"
	if got := s.info(); got != (sessionInfo{Title: "proj"}) {
		t.Errorf("info of another session = %+v", got)
	}
	for sec, want := range map[int]string{-5: "0s", 59: "59s", 60: "1m", 3599: "59m", 9000: "2h", 90000: "1d"} {
		if got := ago(time.Duration(sec) * time.Second); got != want {
			t.Errorf("ago(%d) = %s, want %s", sec, got, want)
		}
	}
}

func TestClearKeepsPermissionMode(t *testing.T) {
	d, _ := startDaemon(t, "alpha", "whatever secret")
	t.Setenv("CLAUDE_CODE_MESSAGING_SOCKET", "/s")
	hook := func(in string) {
		runHook(strings.NewReader(in), io.Discard, func(r ipcReq, _ time.Duration) (ipcResp, error) { return d.handleIPC(r), nil })
	}
	hook(`{"hook_event_name":"UserPromptSubmit","session_id":"a","permission_mode":"default"}`)
	hook(`{"hook_event_name":"SessionEnd","session_id":"a","reason":"clear"}`)
	hook(`{"hook_event_name":"SessionStart","session_id":"b","source":"clear"}`)
	if s := d.sessions["/s"]; s.Mode != "default" || s.SessionID != "b" {
		t.Fatalf("after /clear: %+v", s)
	}
	hook(`{"hook_event_name":"SessionEnd","session_id":"b","reason":"prompt_input_exit"}`)
	if len(d.sessions) != 0 {
		t.Fatal("ended session still registered")
	}
}
