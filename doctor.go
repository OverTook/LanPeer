package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var versionRe = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

func versionAtLeast(v string, want [3]int) bool {
	m := versionRe.FindStringSubmatch(v)
	if m == nil {
		return false
	}
	for i, w := range want {
		if n, _ := strconv.Atoi(m[i+1]); n != w {
			return n > w
		}
	}
	return true
}

func doctor() error {
	bad := 0
	check := func(ok bool, good, fail string) {
		if ok {
			fmt.Println("[ok] " + good)
		} else {
			bad++
			fmt.Println("[problem] " + fail)
		}
	}
	want := [3]int{2, 1, 224}
	if runtime.GOOS == "windows" {
		want[2] = 234
	}
	out, err := exec.Command("claude", "--version").Output()
	v := strings.TrimSpace(string(out))
	check(err == nil && versionAtLeast(v, want), "Claude Code "+v,
		fmt.Sprintf("Claude Code %d.%d.%d or later is required (found: %q)", want[0], want[1], want[2], v))

	path, err := exec.LookPath("lanpeer")
	check(err == nil, "lanpeer on PATH: "+path, "lanpeer is not on PATH, so the hooks cannot run")

	st, err := ipcCall(ipcReq{Op: "status"}, 2*time.Second)
	check(err == nil, "Daemon is running", fmt.Sprintf("The daemon is not responding. Run `lanpeer install` (%v)", err))
	if err == nil {
		// The daemon exits when it cannot bind, so a running one holds both ports.
		fmt.Printf("[ok] Listening on TCP %d, UDP %d\n", st.TCPPort, st.UDPPort)
		check(st.HasKey, "Secret is set", "No secret is set. Set it in the plugin's options and start a new session")
		if len(st.Machines) > 0 {
			fmt.Printf("[ok] Other PCs found: %d, sessions: %d\n", len(st.Machines), len(st.Remotes))
		} else {
			fmt.Println("[note] No other PC found. This is normal if lanpeer runs only on this PC. Otherwise check the other PC's daemon, secret and firewall, or set peers in config.toml")
		}
		for name, s := range st.Skew {
			check(false, "", fmt.Sprintf("%s is rejected because its clock is off by %d seconds. Turn on time synchronization", name, s))
		}
	}
	if b, _ := os.ReadFile("/proc/version"); strings.Contains(strings.ToLower(string(b)), "microsoft") {
		fmt.Println("[note] This is WSL. LAN discovery may not work in NAT mode. Use mirrored networking or set peers.")
	}
	firewallHelp()
	if bad > 0 {
		return fmt.Errorf("%d problem(s) found", bad)
	}
	return nil
}

// firewallHelp only prints commands; the user runs them.
func firewallHelp() {
	dir, _ := dataDir()
	cfg, err := loadConfig(dir)
	if err != nil {
		fmt.Println("[problem] config.toml:", err)
		return
	}
	switch runtime.GOOS {
	case "windows":
		exe, _ := os.Executable()
		out, err := powershell(`$ProgressPreference='SilentlyContinue'
if (Get-NetFirewallRule -DisplayName 'lanpeer*' -ErrorAction SilentlyContinue | Where-Object {$_.Enabled -eq 'True' -and $_.Action -eq 'Allow'}) {'allow'}
if (Get-NetFirewallApplicationFilter -Program ` + psQuote(exe) + ` -ErrorAction SilentlyContinue | Get-NetFirewallRule | Where-Object {$_.Enabled -eq 'True' -and $_.Action -eq 'Block'}) {'block'}
if (Get-NetConnectionProfile | Where-Object {$_.NetworkCategory -eq 'Public'}) {'public'}`)
		if err != nil {
			fmt.Println("[note] Could not read the firewall state:", err)
		}
		if strings.Contains(out, "block") {
			fmt.Println("[problem] Windows Firewall has a rule that blocks lanpeer. Block rules override allow rules, so delete it in 'Windows Defender Firewall with Advanced Security'.")
		}
		if strings.Contains(out, "public") {
			fmt.Println("[note] A connected network is set to Public. lanpeer's firewall rules apply to Private networks only.")
		}
		if strings.Contains(out, "allow") {
			fmt.Println("[ok] Firewall allow rule found")
			return
		}
		fmt.Println("[note] No firewall allow rule found. Run these yourself in an administrator PowerShell:")
		for _, r := range []struct {
			proto string
			port  int
		}{{"UDP", cfg.UDPPort}, {"TCP", cfg.TCPPort}} {
			fmt.Printf("  New-NetFirewallRule -DisplayName 'lanpeer %s' -Direction Inbound -Action Allow -Profile Private -Protocol %s -LocalPort %d -Program %s\n",
				r.proto, r.proto, r.port, psQuote(exe))
		}
	case "darwin":
		fmt.Println("[note] If macOS asks about local network access or incoming connections, allow them (System Settings > Privacy & Security > Local Network).")
	case "linux":
		if _, err := exec.LookPath("ufw"); err == nil {
			fmt.Printf("[note] If you use ufw: sudo ufw allow %d/udp && sudo ufw allow %d/tcp\n", cfg.UDPPort, cfg.TCPPort)
		}
		if _, err := exec.LookPath("firewall-cmd"); err == nil {
			fmt.Printf("[note] If you use firewalld: sudo firewall-cmd --permanent --add-port=%d/udp --add-port=%d/tcp && sudo firewall-cmd --reload\n", cfg.UDPPort, cfg.TCPPort)
		}
	}
}
