//go:build !windows

package main

import (
	"net"
	"os"
	"path/filepath"
	"time"
)

func listenLocal(addr string) (net.Listener, error) {
	os.Remove(addr) // stale socket; the caller already checked that no daemon answers
	l, err := net.Listen("unix", addr)
	if err == nil {
		err = os.Chmod(addr, 0o600)
	}
	return l, err
}

func dialLocal(addr string, timeout time.Duration) (net.Conn, error) {
	return net.DialTimeout("unix", addr, timeout)
}

func newIPCAddr(dir string) (string, error) { return filepath.Join(dir, "ipc.sock"), nil }
func ipcAddr(dir string) (string, error)    { return newIPCAddr(dir) }
