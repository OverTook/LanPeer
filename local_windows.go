package main

import (
	"crypto/rand"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"time"

	"github.com/Microsoft/go-winio"
)

func listenLocal(addr string) (net.Listener, error) {
	u, err := user.Current()
	if err != nil {
		return nil, err
	}
	return winio.ListenPipe(addr, &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;" + u.Uid + ")"})
}

func dialLocal(addr string, timeout time.Duration) (net.Conn, error) {
	return winio.DialPipe(addr, &timeout)
}

// Pipe names are machine-wide, so a fixed one could be squatted by another user to
// receive the secret. Use a random name, published in the user-only directory.
func newIPCAddr(dir string) (string, error) {
	addr := `\\.\pipe\lanpeer-` + rand.Text()
	return addr, os.WriteFile(filepath.Join(dir, "ipc"), []byte(addr), 0o600)
}

func ipcAddr(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "ipc"))
	return string(b), err
}
