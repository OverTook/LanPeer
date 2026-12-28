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
			fmt.Println("[정상] " + good)
		} else {
			bad++
			fmt.Println("[문제] " + fail)
		}
	}
	want := [3]int{2, 1, 224}
	if runtime.GOOS == "windows" {
		want[2] = 234
	}
	out, err := exec.Command("claude", "--version").Output()
	v := strings.TrimSpace(string(out))
	check(err == nil && versionAtLeast(v, want), "Claude Code "+v,
		fmt.Sprintf("Claude Code %d.%d.%d 이상이 필요합니다 (지금: %q)", want[0], want[1], want[2], v))

	path, err := exec.LookPath("lanpeer")
	check(err == nil, "PATH의 lanpeer: "+path, "lanpeer가 PATH에 없어 훅이 실행되지 않습니다")

	st, err := ipcCall(ipcReq{Op: "status"}, 2*time.Second)
	check(err == nil, "데몬 실행 중", fmt.Sprintf("데몬이 응답하지 않습니다. `lanpeer install`을 실행하세요 (%v)", err))
	if err == nil {
		// The daemon exits when it cannot bind, so a running one holds both ports.
		fmt.Printf("[정상] 포트 TCP %d, UDP %d 사용 중\n", st.TCPPort, st.UDPPort)
		check(st.HasKey, "비밀값 설정됨", "비밀값이 없습니다. 플러그인에 secret을 설정하고 새 세션을 시작하세요")
		check(len(st.Machines) > 0, fmt.Sprintf("다른 PC %d대, 세션 %d개 발견", len(st.Machines), len(st.Remotes)),
			"다른 PC를 찾지 못했습니다. 상대 데몬, 비밀값, 방화벽을 확인하고, 그래도 안 되면 config.toml에 peers를 지정하세요")
		for name, s := range st.Skew {
			check(false, "", fmt.Sprintf("%s의 시계가 %d초 어긋나 거절됩니다. 시각 동기화를 켜세요", name, s))
		}
	}
	if b, _ := os.ReadFile("/proc/version"); strings.Contains(strings.ToLower(string(b)), "microsoft") {
		fmt.Println("[안내] WSL입니다. NAT 모드에서는 LAN 탐색이 안 될 수 있습니다. mirrored 네트워크 모드를 쓰거나 peers를 지정하세요.")
	}
	firewallHelp()
	if bad > 0 {
		return fmt.Errorf("문제 %d건", bad)
	}
	return nil
}

// firewallHelp only prints commands; the user runs them.
func firewallHelp() {
	dir, _ := dataDir()
	cfg, err := loadConfig(dir)
	if err != nil {
		fmt.Println("[문제] config.toml:", err)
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
			fmt.Println("[안내] 방화벽 상태를 읽지 못했습니다:", err)
		}
		if strings.Contains(out, "block") {
			fmt.Println("[문제] Windows 방화벽에 lanpeer 차단 규칙이 있습니다. 차단은 허용보다 우선하니 '고급 보안이 포함된 Windows Defender 방화벽'에서 지우세요.")
		}
		if strings.Contains(out, "public") {
			fmt.Println("[안내] '공용'으로 설정된 네트워크가 있습니다. 아래 규칙은 '개인' 네트워크에만 적용됩니다.")
		}
		if strings.Contains(out, "allow") {
			fmt.Println("[정상] 방화벽 허용 규칙 있음")
			return
		}
		fmt.Println("[안내] 방화벽 허용 규칙이 없습니다. 관리자 PowerShell에서 직접 실행하세요:")
		for _, r := range []struct {
			proto string
			port  int
		}{{"UDP", cfg.UDPPort}, {"TCP", cfg.TCPPort}} {
			fmt.Printf("  New-NetFirewallRule -DisplayName 'lanpeer %s' -Direction Inbound -Action Allow -Profile Private -Protocol %s -LocalPort %d -Program %s\n",
				r.proto, r.proto, r.port, psQuote(exe))
		}
	case "darwin":
		fmt.Println("[안내] macOS가 로컬 네트워크 접근이나 수신 연결 허용을 물으면 허용하세요 (시스템 설정 > 개인정보 보호 및 보안 > 로컬 네트워크).")
	case "linux":
		if _, err := exec.LookPath("ufw"); err == nil {
			fmt.Printf("[안내] ufw를 쓴다면: sudo ufw allow %d/udp && sudo ufw allow %d/tcp\n", cfg.UDPPort, cfg.TCPPort)
		}
		if _, err := exec.LookPath("firewall-cmd"); err == nil {
			fmt.Printf("[안내] firewalld를 쓴다면: sudo firewall-cmd --permanent --add-port=%d/udp --add-port=%d/tcp && sudo firewall-cmd --reload\n", cfg.UDPPort, cfg.TCPPort)
		}
	}
}
