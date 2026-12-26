package executor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type MCPServerSpec struct {
	Name        string
	URL         string
	BearerToken string
}

type Request struct {
	Workdir     string
	SessionFile string
	Prompt      string
	Model       string
	IsResume    bool
	MCPServers  []MCPServerSpec
	OnStart     func(pid int)
	OnSessionID func(sessionID string)
}

type Runner interface {
	Run(ctx context.Context, req Request) (string, error)
}

type PiRunner struct {
	Bin string
}

func NewPiRunner(bin string) *PiRunner {
	if bin == "" {
		bin = "pi"
	}
	return &PiRunner{Bin: bin}
}

func (p *PiRunner) Run(ctx context.Context, req Request) (string, error) {
	if req.SessionFile != "" {
		if err := os.MkdirAll(filepath.Dir(req.SessionFile), 0o755); err != nil {
			return "", err
		}
	}
	if req.Workdir != "" {
		if err := os.MkdirAll(req.Workdir, 0o755); err != nil {
			return "", err
		}
	}
	prompt := req.Prompt
	if req.IsResume {
		if _, err := os.Stat(req.SessionFile); err == nil {
			prompt = "Continue from where you left off on the previous task: " + req.Prompt
		}
	}
	args := []string{"--print"}
	if req.SessionFile != "" {
		args = append(args, "--session", req.SessionFile)
	}
	args = append(args, prompt)

	cmd := exec.CommandContext(ctx, p.Bin, args...)
	if req.Workdir != "" {
		cmd.Dir = req.Workdir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start %s: %w", p.Bin, err)
	}
	if req.OnStart != nil && cmd.Process != nil {
		req.OnStart(cmd.Process.Pid)
	}
	err := cmd.Wait()
	out := strings.TrimSpace(stdout.String())
	if err != nil {
		errText := strings.TrimSpace(stderr.String())
		if errText != "" {
			return out, fmt.Errorf("%w: %s", err, errText)
		}
		return out, err
	}
	return out, nil
}
