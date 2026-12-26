package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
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

func runMCPToolCall(toolName, argsJSON string) {
	url := strings.TrimSpace(os.Getenv("CLANKR_MCP_URL"))
	token := strings.TrimSpace(os.Getenv("CLANKR_MCP_TOKEN"))
	if url == "" {
		fmt.Fprintln(os.Stderr, "CLANKR_MCP_URL is not set")
		os.Exit(1)
	}
	if strings.TrimSpace(argsJSON) == "" {
		argsJSON = "{}"
	}
	var argsObj any
	if err := json.Unmarshal([]byte(argsJSON), &argsObj); err != nil {
		fmt.Fprintf(os.Stderr, "invalid json args: %v\n", err)
		os.Exit(1)
	}
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": argsObj,
		},
	})
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var rpc struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &rpc); err != nil {
		fmt.Println(string(raw))
		return
	}
	if rpc.Error != nil {
		fmt.Fprintln(os.Stderr, rpc.Error.Message)
		os.Exit(1)
	}
	for _, c := range rpc.Result.Content {
		fmt.Println(c.Text)
	}
	if rpc.Result.IsError {
		os.Exit(1)
	}
}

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
	callTool := flag.String("call", "", "")
	flag.Parse()
	if *callTool != "" {
		argsJSON := "{}"
		if flag.NArg() > 0 {
			argsJSON = flag.Arg(0)
		}
		runMCPToolCall(*callTool, argsJSON)
		return
	}
	if *mcpURL != "" {
		runMCPStdioBridge(*mcpURL, *mcpToken)
		return
	}

	app, err := runtime.Open(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer app.Close()

	host := runtime.EnvOr("HOST", "127.0.0.1")
	port := runtime.EnvOr("PORT", "8787")
	srv := &http.Server{
		Addr:    host + ":" + port,
		Handler: app.Handler(runtime.EnvOr("CLANKR_WEB_DIR", "web/dist")),
	}

	var hookSrv *http.Server
	if hookPort := strings.TrimSpace(os.Getenv("WEBHOOK_PORT")); hookPort != "" {
		hookSrv = &http.Server{
			Addr:    host + ":" + hookPort,
			Handler: app.WebhookHandler(),
		}
		go func() {
			log.Printf("clankr webhook-only listener on http://%s", hookSrv.Addr)
			if err := hookSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatal(err)
			}
		}()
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
	if hookSrv != nil {
		_ = hookSrv.Close()
	}
	_ = srv.Close()
}
