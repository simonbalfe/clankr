package sandbox

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestDockerSandboxZeroCredentialsAndLifecycle(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not installed")
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("docker daemon not running")
	}

	t.Setenv("OPENROUTER_API_KEY", "sk-secret-must-not-leak")
	work := t.TempDir()
	sbx := NewDocker(work, "python:3.12-slim")
	botID := "testbot-sandbox-1"
	defer sbx.Stop(botID)

	if err := sbx.WriteFile(botID, work, "hello.py", "print(6 * 7)\n"); err != nil {
		t.Fatal(err)
	}
	got, err := sbx.ReadFile(botID, work, "hello.py")
	if err != nil || strings.TrimSpace(got) != "print(6 * 7)" {
		t.Fatalf("unexpected read: %q err=%v", got, err)
	}

	res, err := sbx.Exec(context.Background(), botID, work, "python3 /workspace/hello.py", 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 0 || strings.TrimSpace(res.Stdout) != "42" {
		t.Fatalf("expected 42, got %+v", res)
	}

	envRes, err := sbx.Exec(context.Background(), botID, work, "env", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(envRes.Stdout, "sk-secret-must-not-leak") {
		t.Fatal("host secret leaked into sandbox container!")
	}

	if err := sbx.Stop(botID); err != nil {
		t.Fatal(err)
	}
}
