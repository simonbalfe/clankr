package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
	"github.com/simonbalfe/clankr/internal/sandbox"
)

var ptyUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func (s *Server) handleBotPTY(w http.ResponseWriter, r *http.Request) {
	bot, err := s.Store.GetBot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}

	cols := uint16(120)
	rows := uint16(34)
	if v, err := strconv.Atoi(r.URL.Query().Get("cols")); err == nil && v > 10 && v < 500 {
		cols = uint16(v)
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("rows")); err == nil && v > 4 && v < 200 {
		rows = uint16(v)
	}
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("cmd")))

	conn, err := ptyUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	var cmd *exec.Cmd
	if sbxProv, ok := s.Sup.Sandbox.(*sandbox.SBXProvider); ok {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("\x1b[90mConnecting to sbx microVM...\x1b[0m\r\n"))
		sbxName, err := sbxProv.EnsureSandboxName(r.Context(), bot.ID)
		if err != nil {
			_ = conn.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf("\x1b[31mFailed to boot sandbox: %s\x1b[0m\r\n", err)))
			return
		}
		sbxBin := "sbx"
		if p, err := exec.LookPath("sbx"); err == nil {
			sbxBin = p
		} else if home, err := os.UserHomeDir(); err == nil {
			candidate := home + "/.local/bin/sbx"
			if _, err := os.Stat(candidate); err == nil {
				sbxBin = candidate
			}
		}
		remoteCmd := "export PATH=\"$HOME/.local/bin:$PATH\"; command -v tmux >/dev/null 2>&1 && tmux new-session -A -s clankr || bash -l"
		if mode == "agy" {
			remoteCmd = "export PATH=\"$HOME/.local/bin:$PATH\"; if ! command -v agy >/dev/null 2>&1; then curl -fsSL https://antigravity.google/cli/install.sh | bash; fi; command -v tmux >/dev/null 2>&1 && tmux new-session -A -s clankr-agy 'export PATH=\"$HOME/.local/bin:$PATH\"; agy' || agy"
		} else if mode == "claude" {
			remoteCmd = "command -v tmux >/dev/null 2>&1 && tmux new-session -A -s clankr-claude 'claude' || claude"
		} else if mode == "pi" {
			remoteCmd = "command -v tmux >/dev/null 2>&1 && tmux new-session -A -s clankr-pi 'pi' || pi"
		}
		cmd = exec.Command(sbxBin, "connect", "--github", "-w", "/root", sbxName, "--", "sh", "-lc", remoteCmd)
	} else {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/zsh"
		}
		cmd = exec.Command(shell, "-l")
		if bot.Workdir != "" {
			cmd.Dir = bot.Workdir
		}
	}

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf("\x1b[31mFailed to start PTY: %s\x1b[0m\r\n", err)))
		return
	}
	defer func() {
		_ = ptmx.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	var writeMu sync.Mutex
	done := make(chan struct{})

	go func() {
		defer close(done)
		buf := make([]byte, 8192)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				writeMu.Lock()
				werr := conn.WriteMessage(websocket.BinaryMessage, buf[:n])
				writeMu.Unlock()
				if werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	go func() {
		for {
			msgType, data, err := conn.ReadMessage()
			if err != nil {
				_ = ptmx.Close()
				return
			}
			if msgType == websocket.TextMessage && len(data) > 0 && data[0] == '{' {
				var ctrl struct {
					Type string `json:"type"`
					Cols uint16 `json:"cols"`
					Rows uint16 `json:"rows"`
				}
				if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "resize" && ctrl.Cols > 0 && ctrl.Rows > 0 {
					_ = pty.Setsize(ptmx, &pty.Winsize{Cols: ctrl.Cols, Rows: ctrl.Rows})
					continue
				}
			}
			if _, err := ptmx.Write(data); err != nil {
				return
			}
		}
	}()

	<-done
}
