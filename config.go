package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// config is the user-edited config.toml.
type config struct {
	Peers       []string `toml:"peers"`
	AllowBypass bool     `toml:"allow_bypass"`
	UDPPort     int      `toml:"udp_port"`
	TCPPort     int      `toml:"tcp_port"`
	Bind        string   `toml:"bind"`
}

// state is written by the daemon. Key is the scrypt output, never the secret itself.
type state struct {
	MachineID string `json:"machine_id"`
	Name      string `json:"name"`
	Key       []byte `json:"key,omitempty"`
}

func dataDir() (string, error) {
	if d := os.Getenv("LANPEER_DIR"); d != "" {
		return d, nil
	}
	d, err := os.UserConfigDir()
	return filepath.Join(d, "lanpeer"), err
}

func loadConfig(dir string) (config, error) {
	c := config{UDPPort: 47800, TCPPort: 47801, Bind: "0.0.0.0"}
	_, err := toml.DecodeFile(filepath.Join(dir, "config.toml"), &c)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return c, err
}

func loadState(dir string) (s state, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	return s, err
}

func saveState(dir string, s state) error {
	b, _ := json.Marshal(s)
	tmp := filepath.Join(dir, "state.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "state.json"))
}

var badName = regexp.MustCompile(`[^A-Za-z0-9]+`)

// cleanName keeps letters, digits and single hyphens; a name with none falls back to the machine ID.
func cleanName(name, machineID string) string {
	n := badName.ReplaceAllString(name, "-")
	n = strings.Trim(n[:min(len(n), 32)], "-")
	if n == "" {
		n = "pc" + machineID[:min(len(machineID), 4)]
	}
	return n
}
