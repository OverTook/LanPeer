package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type hookInput struct {
	Event     string          `json:"hook_event_name"`
	SessionID string          `json:"session_id"`
	Cwd       string          `json:"cwd"`
	Mode      string          `json:"permission_mode"`
	AgentID   string          `json:"agent_id"`
	Tool      string          `json:"tool_name"`
	Input     json.RawMessage `json:"tool_input"`
	Response  json.RawMessage `json:"tool_response"`
}

type ipcFunc func(ipcReq, time.Duration) (ipcResp, error)

// runHook never fails: with no output, Claude Code keeps the tool's original result.
func runHook(in io.Reader, out io.Writer, ipc ipcFunc) {
	var h hookInput
	if json.NewDecoder(in).Decode(&h) != nil {
		return
	}
	s := &session{SessionID: h.SessionID, Cwd: h.Cwd, Mode: h.Mode, Socket: os.Getenv("CLAUDE_CODE_MESSAGING_SOCKET"), ConfigDir: claudeConfigDir()}
	if runtime.GOOS == "windows" {
		s.Token = os.Getenv("CLAUDE_CODE_MESSAGING_TOKEN")
	}
	if h.AgentID != "" {
		s.Mode = "" // a subagent's mode is not the session's
	}
	switch h.Event {
	case "SessionStart":
		name := os.Getenv("CLAUDE_PLUGIN_OPTION_MACHINE_NAME")
		_, err := ipc(ipcReq{Op: "register", Session: s, Secret: os.Getenv("CLAUDE_PLUGIN_OPTION_SECRET"), MachineName: &name}, 4*time.Second)
		if err != nil {
			json.NewEncoder(out).Encode(map[string]string{"systemMessage": "Cannot reach the lanpeer daemon. Run `lanpeer install` or `lanpeer doctor`."})
		}
	case "SessionEnd":
		ipc(ipcReq{Op: "unregister", Session: s}, time.Second)
	case "UserPromptSubmit", "PreToolUse":
		ipc(ipcReq{Op: "register", Session: s}, time.Second)
	case "PostToolUse":
		var res any
		switch h.Tool {
		case "ListAgents":
			res = listResult(h.Response, s, ipc)
		case "SendMessage":
			res = sendResult(h, s, ipc)
		}
		if res != nil {
			json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]any{
				"hookEventName": "PostToolUse", "updatedToolOutput": res}})
		}
	}
}

func claudeConfigDir() string {
	d := os.Getenv("CLAUDE_CONFIG_DIR")
	if d == "" {
		h, _ := os.UserHomeDir()
		d = filepath.Join(h, ".claude")
	}
	d = filepath.Clean(d)
	if runtime.GOOS == "windows" {
		d = strings.ToLower(d)
	}
	return d
}

// listResult appends remote sessions to the listing text and leaves every other field as it was.
func listResult(raw json.RawMessage, s *session, ipc ipcFunc) any {
	var m map[string]json.RawMessage
	var listing, nobody string
	if json.Unmarshal(raw, &m) != nil || json.Unmarshal(m["listing"], &listing) != nil {
		return nil
	}
	st, err := ipc(ipcReq{Op: "status", Session: s}, 2*time.Second)
	if err != nil || len(st.Remotes) == 0 {
		return nil
	}
	if json.Unmarshal(m["nobodyListed"], &nobody) == nil && nobody != "" {
		listing = strings.TrimSpace(strings.Replace(listing, nobody, "", 1))
	}
	var b strings.Builder
	b.WriteString(listing + "\n\nSessions on the user's other PCs, or under another account on this PC (send with SendMessage, using the exact name as `to`):")
	for _, r := range st.Remotes {
		b.WriteString("\n  " + r.Name + "  ·  " + r.Folder)
	}
	m["listing"], _ = json.Marshal(b.String())
	return m
}

func sendResult(h hookInput, s *session, ipc ipcFunc) any {
	var in struct{ To, Message string }
	var orig struct{ Success bool }
	if json.Unmarshal(h.Input, &in) != nil || !strings.HasPrefix(in.To, "lanpeer-") {
		return nil
	}
	if json.Unmarshal(h.Response, &orig) != nil || orig.Success {
		return nil // already delivered by Claude Code itself
	}
	r, err := ipc(ipcReq{Op: "send", Session: s, To: in.To, Body: in.Message}, 13*time.Second)
	if err != nil {
		return nil
	}
	return map[string]any{"success": r.OK, "message": r.Msg, "display": r.Msg}
}
