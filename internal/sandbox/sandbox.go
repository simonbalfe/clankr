package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxOutputBytes = 2 * 1024 * 1024

type ExecResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}

type Provider interface {
	Exec(ctx context.Context, botID, workdir, command string, timeout time.Duration) (ExecResult, error)
	ReadFile(botID, workdir, relPath string) (string, error)
	WriteFile(botID, workdir, relPath, content string) error
	ListFiles(botID, workdir, relPath string) ([]string, error)
	Stop(botID string) error
	StopAll()
}

type DockerProvider struct {
	Image       string
	BaseWorkdir string
	MemoryLimit string
	CPULimit    string

	mu         sync.Mutex
	containers map[string]string
}

func NewDocker(baseWorkdir, image string) *DockerProvider {
	if strings.TrimSpace(image) == "" {
		image = "python:3.12-slim"
	}
	if strings.TrimSpace(baseWorkdir) == "" {
		baseWorkdir = filepath.Join("data", "workspaces")
	}
	return &DockerProvider{
		Image:       image,
		BaseWorkdir: baseWorkdir,
		MemoryLimit: "512m",
		CPULimit:    "1",
		containers:  make(map[string]string),
	}
}

func (d *DockerProvider) resolveWorkdir(botID, workdir string) (string, error) {
	dir := strings.TrimSpace(workdir)
	if dir == "" {
		dir = filepath.Join(d.BaseWorkdir, safeID(botID))
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", err
	}
	return abs, nil
}

func safeID(id string) string {
	var sb strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		}
		if sb.Len() >= 12 {
			break
		}
	}
	if sb.Len() == 0 {
		return "bot"
	}
	return strings.ToLower(sb.String())
}

func (d *DockerProvider) containerName(botID string) string {
	return "clankr-sbx-" + safeID(botID)
}

func (d *DockerProvider) safePath(root, rel string) (string, error) {
	cleaned := filepath.Clean("/" + strings.TrimSpace(rel))
	full := filepath.Join(root, cleaned)
	r, err := filepath.Rel(root, full)
	if err != nil || strings.HasPrefix(r, "..") {
		return "", fmt.Errorf("path escapes workspace")
	}
	return full, nil
}

func (d *DockerProvider) ensureContainer(ctx context.Context, botID, absWorkdir string) (string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", fmt.Errorf("docker is not installed or not in PATH")
	}
	name := d.containerName(botID)

	d.mu.Lock()
	defer d.mu.Unlock()

	check := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.State.Running}}", name)
	if out, err := check.Output(); err == nil && strings.TrimSpace(string(out)) == "true" {
		d.containers[botID] = name
		return name, nil
	}

	_ = exec.CommandContext(ctx, "docker", "rm", "-f", name).Run()

	runArgs := []string{
		"run", "-d", "--rm",
		"--name", name,
		"--memory", d.MemoryLimit,
		"--cpus", d.CPULimit,
		"--pids-limit", "128",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"-v", absWorkdir + ":/workspace",
		"-w", "/workspace",
		d.Image,
		"sleep", "infinity",
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", runArgs...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("start sandbox container: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	d.containers[botID] = name
	return name, nil
}

func (d *DockerProvider) Exec(ctx context.Context, botID, workdir, command string, timeout time.Duration) (ExecResult, error) {
	if strings.TrimSpace(command) == "" {
		return ExecResult{}, fmt.Errorf("command is required")
	}
	if timeout <= 0 || timeout > 2*time.Minute {
		timeout = 30 * time.Second
	}
	absDir, err := d.resolveWorkdir(botID, workdir)
	if err != nil {
		return ExecResult{}, err
	}
	name, err := d.ensureContainer(ctx, botID, absDir)
	if err != nil {
		return ExecResult{}, err
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(runCtx, "docker", "exec", "-w", "/workspace", name, "sh", "-lc", command)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return ExecResult{}, err
		}
	}
	return ExecResult{
		Stdout:   truncateBytes(stdout.String(), maxOutputBytes),
		Stderr:   truncateBytes(stderr.String(), maxOutputBytes),
		ExitCode: exitCode,
	}, nil
}

func (d *DockerProvider) ReadFile(botID, workdir, relPath string) (string, error) {
	absDir, err := d.resolveWorkdir(botID, workdir)
	if err != nil {
		return "", err
	}
	full, err := d.safePath(absDir, relPath)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	return truncateBytes(string(raw), maxOutputBytes), nil
}

func (d *DockerProvider) WriteFile(botID, workdir, relPath, content string) error {
	absDir, err := d.resolveWorkdir(botID, workdir)
	if err != nil {
		return err
	}
	full, err := d.safePath(absDir, relPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, []byte(content), 0o644)
}

func (d *DockerProvider) ListFiles(botID, workdir, relPath string) ([]string, error) {
	absDir, err := d.resolveWorkdir(botID, workdir)
	if err != nil {
		return nil, err
	}
	start, err := d.safePath(absDir, relPath)
	if err != nil {
		return nil, err
	}
	out := []string{}
	err = filepath.WalkDir(start, func(p string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if p == absDir {
			return nil
		}
		rel, err := filepath.Rel(absDir, p)
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			rel += "/"
		}
		out = append(out, rel)
		if len(out) >= 200 {
			return fs.SkipAll
		}
		return nil
	})
	return out, err
}

func (d *DockerProvider) Stop(botID string) error {
	d.mu.Lock()
	name, ok := d.containers[botID]
	delete(d.containers, botID)
	d.mu.Unlock()
	if !ok {
		return nil
	}
	return exec.Command("docker", "rm", "-f", name).Run()
}

func (d *DockerProvider) StopAll() {
	d.mu.Lock()
	names := make([]string, 0, len(d.containers))
	for k, n := range d.containers {
		names = append(names, n)
		delete(d.containers, k)
	}
	d.mu.Unlock()
	for _, n := range names {
		_ = exec.Command("docker", "rm", "-f", n).Run()
	}
}

func truncateBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n...[truncated]"
}
