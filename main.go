// lanpeer connects Claude Code sessions on the user's PCs over the LAN: daemon, hooks and CLI in one binary.
package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"time"
)

const usage = `사용법: lanpeer <명령>
  install    데몬을 OS 서비스로 등록하고 시작
  uninstall  서비스, 키, 플러그인 제거
  status     데몬 상태와 이 PC의 세션
  peers      LAN에서 찾은 세션
  inbox      보류된 메시지
  keygen     무작위 비밀값 생성
  doctor     문제 점검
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
		return fmt.Errorf("데몬에 연결할 수 없습니다 (`lanpeer install`로 시작): %w", err)
	}
	switch cmd {
	case "status":
		fmt.Printf("이름 %s · TCP %d · UDP %d · 비밀값 %s\n", st.Name, st.TCPPort, st.UDPPort,
			map[bool]string{true: "설정됨", false: "없음"}[st.HasKey])
		fmt.Printf("이 PC의 세션 %d개, 다른 PC %d대, 보류된 메시지 %d건\n", len(st.Sessions), len(st.Machines), len(st.Inbox))
		for _, s := range st.Sessions {
			fmt.Println("  " + s)
		}
	case "peers":
		for m, n := range st.Machines {
			fmt.Printf("%s: 세션 %d개\n", m, n)
		}
		for _, r := range st.Remotes {
			fmt.Printf("  %s  ·  %s\n", r.Name, r.Folder)
		}
		if len(st.Machines) == 0 {
			fmt.Println("찾은 PC가 없습니다. `lanpeer doctor`로 점검하세요.")
		}
	case "inbox":
		for _, m := range st.Inbox {
			fmt.Printf("%s  %s → %s (%s)\n%s\n\n", m.At.Format("01-02 15:04:05"), m.From, m.To, m.Why, m.Body)
		}
		if len(st.Inbox) == 0 {
			fmt.Println("보류된 메시지가 없습니다.")
		}
	}
	return nil
}
