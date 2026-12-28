// lanpeer connects Claude Code sessions on the user's PCs over the LAN: daemon, hooks and CLI in one binary.
package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"time"
)

const usage = `Usage: lanpeer <command>
  install    Register the daemon as an OS service and start it
  uninstall  Remove the service, keys and plugin
  status     Show the daemon's state and the sessions on this PC
  peers      List the sessions found on the LAN
  inbox      Show held messages
  keygen     Generate a random secret
  doctor     Check for problems
`

func main() {
	cmd := ""
	if len(os.Args) == 2 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "hook":
		runHook(os.Stdin, os.Stdout, ipcCall)
	case "daemon":
		err = runDaemon()
	case "install":
		err = install()
	case "uninstall":
		err = uninstall()
	case "doctor":
		err = doctor()
	case "keygen":
		b := make([]byte, 32)
		rand.Read(b)
		fmt.Println(base64.RawURLEncoding.EncodeToString(b))
	case "status", "peers", "inbox":
		err = show(cmd)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "lanpeer:", err)
		os.Exit(1)
	}
}

func show(cmd string) error {
	st, err := ipcCall(ipcReq{Op: "status"}, 2*time.Second)
	if err != nil {
		return fmt.Errorf("cannot reach the daemon (start it with `lanpeer install`): %w", err)
	}
	switch cmd {
	case "status":
		fmt.Printf("Name %s · TCP %d · UDP %d · secret %s\n", st.Name, st.TCPPort, st.UDPPort,
			map[bool]string{true: "set", false: "not set"}[st.HasKey])
		fmt.Printf("Sessions on this PC: %d, other PCs: %d, held messages: %d\n", len(st.Sessions), len(st.Machines), len(st.Inbox))
		for _, s := range st.Sessions {
			fmt.Println("  " + s)
		}
	case "peers":
		for m, n := range st.Machines {
			fmt.Printf("%s: %d session(s)\n", m, n)
		}
		for _, r := range st.Remotes {
			fmt.Printf("  %s  ·  %s\n", r.Name, r.Folder)
		}
		if len(st.Machines) == 0 {
			fmt.Println("No other PC found. Run `lanpeer doctor` to check.")
		}
	case "inbox":
		for _, m := range st.Inbox {
			fmt.Printf("%s  %s → %s (%s)\n%s\n\n", m.At.Format("01-02 15:04:05"), m.From, m.To, m.Why, m.Body)
		}
		if len(st.Inbox) == 0 {
			fmt.Println("No held messages.")
		}
	}
	return nil
}
