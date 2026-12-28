package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func powershell(script string) (string, error) {
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.Encoding]::UTF8; "+script).CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		return s, fmt.Errorf("powershell: %w: %s", err, s)
	}
	return s, nil
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func plistPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Library/LaunchAgents/com.lanpeer.daemon.plist")
}

func unitPath() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "systemd/user/lanpeer.service")
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func install() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	old, _ := ipcCall(ipcReq{Op: "quit"}, 2*time.Second) // replace a running daemon
	switch runtime.GOOS {
	case "windows":
		// conhost --headless: a console program started by a logon task would otherwise open a window.
		_, err = powershell(`$u=[Security.Principal.WindowsIdentity]::GetCurrent().Name
$a=New-ScheduledTaskAction -Execute "$env:SystemRoot\System32\conhost.exe" -Argument ` + psQuote(`--headless "`+exe+`" daemon`) + `
$t=New-ScheduledTaskTrigger -AtLogOn -User $u
$s=New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
$p=New-ScheduledTaskPrincipal -UserId $u -LogonType Interactive -RunLevel Limited
Register-ScheduledTask -TaskName lanpeer -Action $a -Trigger $t -Settings $s -Principal $p -Force | Out-Null
Start-ScheduledTask -TaskName lanpeer`)
	case "darwin":
		var esc strings.Builder
		xml.EscapeText(&esc, []byte(exe))
		err = writeFile(plistPath(), `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>com.lanpeer.daemon</string>
<key>ProgramArguments</key><array><string>`+esc.String()+`</string><string>daemon</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
</dict></plist>
`)
		if err == nil {
			domain := fmt.Sprintf("gui/%d", os.Getuid())
			run("launchctl", "bootout", domain+"/com.lanpeer.daemon") // not loaded on first install
			err = run("launchctl", "bootstrap", domain, plistPath())
		}
	case "linux":
		quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(exe)
		err = writeFile(unitPath(), "[Unit]\nDescription=lanpeer daemon\n\n[Service]\nExecStart=\""+quoted+
			"\" daemon\nRestart=on-failure\nRestartSec=5\n\n[Install]\nWantedBy=default.target\n")
		if err == nil {
			err = run("systemctl", "--user", "daemon-reload")
		}
		if err == nil {
			err = run("systemctl", "--user", "enable", "lanpeer")
		}
		if err == nil {
			err = run("systemctl", "--user", "restart", "lanpeer")
		}
	default:
		return errors.New("unsupported OS: " + runtime.GOOS)
	}
	if err != nil {
		return err
	}
	for range 20 {
		if _, err = ipcCall(ipcReq{Op: "status"}, time.Second); err == nil {
			for _, s := range old.Handover { // idle sessions would stay unknown until their next prompt
				ipcCall(ipcReq{Op: "restore", Session: &s}, time.Second)
			}
			fmt.Println("Installed. The daemon is running.")
			firewallHelp()
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	dir, _ := dataDir()
	return fmt.Errorf("the service is registered but the daemon is not responding, see %s: %w", filepath.Join(dir, "daemon.log"), err)
}

func uninstall() error {
	ipcCall(ipcReq{Op: "quit"}, 2*time.Second)
	var errs []error
	switch runtime.GOOS {
	case "windows":
		_, err := powershell(`if (Get-ScheduledTask -TaskName lanpeer -ErrorAction SilentlyContinue) { Stop-ScheduledTask -TaskName lanpeer; Unregister-ScheduledTask -TaskName lanpeer -Confirm:$false }`)
		errs = append(errs, err)
	case "darwin":
		run("launchctl", "bootout", fmt.Sprintf("gui/%d/com.lanpeer.daemon", os.Getuid()))
		errs = append(errs, removeFile(plistPath()))
	case "linux":
		if _, err := os.Stat(unitPath()); err == nil {
			errs = append(errs, run("systemctl", "--user", "disable", "--now", "lanpeer"), removeFile(unitPath()), run("systemctl", "--user", "daemon-reload"))
		}
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	for _, f := range []string{"state.json", "state.json.tmp", "ipc", "ipc.sock", "daemon.log"} {
		p := filepath.Join(dir, f)
		err := removeFile(p)
		for i := 0; err != nil && i < 10; i++ { // Windows: the stopping daemon still holds its log
			time.Sleep(200 * time.Millisecond)
			err = removeFile(p)
		}
		errs = append(errs, err)
	}
	os.Remove(dir) // keeps the folder if the user's config.toml is still there
	if err := errors.Join(errs...); err != nil {
		return err
	}
	fmt.Println("Removed the service and keys.")
	if out, err := exec.Command("claude", "plugin", "uninstall", "lanpeer@lanpeer").CombinedOutput(); err != nil {
		fmt.Printf("Could not remove the plugin: %v %s\n", err, strings.TrimSpace(string(out)))
	} else {
		fmt.Println("Removed this account's plugin (hooks and secret).")
	}
	fmt.Println("If other Claude Code accounts have the plugin, run this in each one: claude plugin uninstall lanpeer@lanpeer")
	if _, err := os.Stat(filepath.Join(dir, "config.toml")); err == nil {
		fmt.Println("Kept your own configuration:", filepath.Join(dir, "config.toml"))
	}
	if runtime.GOOS == "windows" {
		fmt.Println("If you added firewall rules, run this in an administrator PowerShell: Remove-NetFirewallRule -DisplayName lanpeer*")
	}
	return nil
}

func removeFile(p string) error {
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
