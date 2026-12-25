package browser

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/simonbalfe/clankr/internal/sandbox"
)

func TestSandboxBrowserLiveSBX(t *testing.T) {
	if os.Getenv("CLANKR_TEST_SBX_LIVE") != "1" {
		t.Skip("set CLANKR_TEST_SBX_LIVE=1 to run live sbx browser test")
	}
	sbx := sandbox.NewSBX("", "", "")
	if sbx.APIKey == "" {
		t.Fatal("no SBX key found")
	}
	botID := "browser-live-check"
	defer func() {
		_ = sbx.Delete(context.Background(), botID)
	}()

	br := NewSandboxBrowser(sbx)
	snap, err := br.Open(context.Background(), botID, "https://example.com")
	if err != nil {
		t.Fatalf("browser open failed: %v", err)
	}
	if !strings.Contains(snap.Title, "Example Domain") {
		t.Fatalf("expected Example Domain title, got %+v", snap)
	}
	t.Logf("sbx browser ok: title=%q url=%q interactive=%d", snap.Title, snap.URL, len(snap.Interactive))
}
