package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

type ArtifactsNamespace struct {
	Namespace string `json:"namespace"`
	RepoCount int    `json:"repo_count"`
}

type ArtifactsRepo struct {
	Name          string `json:"name"`
	Namespace     string `json:"namespace,omitempty"`
	DefaultBranch string `json:"default_branch"`
	ReadOnly      bool   `json:"read_only"`
	Remote        string `json:"remote,omitempty"`
}

type ArtifactsToken struct {
	ID        string `json:"id"`
	Plaintext string `json:"plaintext"`
	Scope     string `json:"scope"`
	ExpiresAt string `json:"expires_at"`
}

type ArtifactsClient struct {
	AccountID   string
	WranglerBin string
}

func NewArtifacts(accountID string) *ArtifactsClient {
	if strings.TrimSpace(accountID) == "" {
		accountID = strings.TrimSpace(os.Getenv("CLOUDFLARE_ACCOUNT_ID"))
	}
	if accountID == "" {
		accountID = strings.TrimSpace(os.Getenv("R2_ACCOUNT_ID"))
	}
	bin := strings.TrimSpace(os.Getenv("WRANGLER_BIN"))
	if bin == "" {
		bin = "wrangler"
	}
	return &ArtifactsClient{
		AccountID:   accountID,
		WranglerBin: bin,
	}
}

func (a *ArtifactsClient) RemoteURL(namespace, repo string) string {
	return fmt.Sprintf("https://%s.artifacts.cloudflare.net/git/%s/%s.git", a.AccountID, namespace, repo)
}

func (a *ArtifactsClient) runWrangler(ctx context.Context, args ...string) ([]byte, error) {
	if a.AccountID == "" {
		return nil, fmt.Errorf("CLOUDFLARE_ACCOUNT_ID (or R2_ACCOUNT_ID) is required for Cloudflare Artifacts")
	}
	cmd := exec.CommandContext(ctx, a.WranglerBin, args...)
	cmd.Env = append(os.Environ(), "CLOUDFLARE_ACCOUNT_ID="+a.AccountID)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return nil, fmt.Errorf("wrangler %s: %w: %s", strings.Join(args, " "), err, msg)
	}
	return stdout.Bytes(), nil
}

func extractJSONPayload(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	for i, b := range trimmed {
		if b == '{' || b == '[' {
			return trimmed[i:]
		}
	}
	return trimmed
}

func (a *ArtifactsClient) ListNamespaces(ctx context.Context) ([]ArtifactsNamespace, error) {
	raw, err := a.runWrangler(ctx, "artifacts", "namespaces", "list", "--json")
	if err != nil {
		return nil, err
	}
	var out []ArtifactsNamespace
	if err := json.Unmarshal(extractJSONPayload(raw), &out); err != nil {
		return nil, fmt.Errorf("parse artifacts namespaces: %w", err)
	}
	return out, nil
}

func (a *ArtifactsClient) ListRepos(ctx context.Context, namespace string) ([]ArtifactsRepo, error) {
	if strings.TrimSpace(namespace) == "" {
		return nil, fmt.Errorf("namespace is required")
	}
	raw, err := a.runWrangler(ctx, "artifacts", "repos", "list", "--namespace", namespace, "--json")
	if err != nil {
		return nil, err
	}
	var repos []ArtifactsRepo
	if err := json.Unmarshal(extractJSONPayload(raw), &repos); err != nil {
		return nil, fmt.Errorf("parse artifacts repos: %w", err)
	}
	for i := range repos {
		repos[i].Namespace = namespace
		if repos[i].Remote == "" {
			repos[i].Remote = a.RemoteURL(namespace, repos[i].Name)
		}
	}
	return repos, nil
}

func (a *ArtifactsClient) CreateRepo(ctx context.Context, namespace, repo string) (ArtifactsRepo, error) {
	if strings.TrimSpace(namespace) == "" || strings.TrimSpace(repo) == "" {
		return ArtifactsRepo{}, fmt.Errorf("namespace and repo are required")
	}
	raw, err := a.runWrangler(ctx, "artifacts", "repos", "create", repo, "--namespace", namespace, "--json")
	if err != nil {
		return ArtifactsRepo{}, err
	}
	var out ArtifactsRepo
	if err := json.Unmarshal(extractJSONPayload(raw), &out); err != nil {
		return ArtifactsRepo{}, fmt.Errorf("parse created artifacts repo: %w", err)
	}
	out.Namespace = namespace
	if out.Remote == "" {
		out.Remote = a.RemoteURL(namespace, repo)
	}
	return out, nil
}

func (a *ArtifactsClient) IssueToken(ctx context.Context, namespace, repo, scope string, ttlSec int) (ArtifactsToken, error) {
	if strings.TrimSpace(namespace) == "" || strings.TrimSpace(repo) == "" {
		return ArtifactsToken{}, fmt.Errorf("namespace and repo are required")
	}
	if scope != "read" && scope != "write" {
		scope = "write"
	}
	if ttlSec <= 0 {
		ttlSec = 1800
	}
	raw, err := a.runWrangler(ctx, "artifacts", "repos", "issue-token", repo, "--namespace", namespace, "--scope", scope, "--ttl", fmt.Sprintf("%d", ttlSec), "--json")
	if err != nil {
		return ArtifactsToken{}, err
	}
	var tok ArtifactsToken
	if err := json.Unmarshal(extractJSONPayload(raw), &tok); err != nil {
		return ArtifactsToken{}, fmt.Errorf("parse artifacts token: %w", err)
	}
	if tok.Plaintext == "" {
		return ArtifactsToken{}, fmt.Errorf("artifacts token response missing plaintext token")
	}
	return tok, nil
}

func ParseArtifactsRef(ref string) (namespace, repo string, ok bool) {
	trimmed := strings.TrimSpace(ref)
	trimmed = strings.TrimPrefix(trimmed, "artifacts:")
	trimmed = strings.TrimPrefix(trimmed, "cf:")
	if strings.Contains(trimmed, "://") {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], strings.TrimSuffix(parts[1], ".git"), true
}
