package main

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/simonbalfe/clankr/internal/runtime"
)

func runMCPStdioBridge(url, token string) {
	client := &http.Client{Timeout: 5 * time.Minute}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(line))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 {
			_, _ = os.Stdout.Write(append(trimmed, '\n'))
		}
	}
}

func main() {
	mcpURL := flag.String("mcp-bridge-url", "", "")
	mcpToken := flag.String("mcp-bridge-token", "", "")
	flag.Parse()
	if *mcpURL != "" {
		runMCPStdioBridge(*mcpURL, *mcpToken)
		return
	}

	app, err := runtime.Open(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer app.Close()

	port := runtime.EnvOr("PORT", "8787")
	srv := &http.Server{
		Addr:    "127.0.0.1:" + port,
		Handler: app.Handler(runtime.EnvOr("CLANKR_WEB_DIR", "web/dist")),
	}

	go func() {
		log.Printf("clankr listening on http://%s (storage=%s)", srv.Addr, app.StorageMode)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	_ = srv.Close()
}
