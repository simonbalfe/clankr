package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

func TestHelperACPProcess(t *testing.T) {
	if os.Getenv("CLANKR_ACP_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var msg rpcMessage
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
			continue
		}
		switch msg.Method {
		case "initialize":
			fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":1}}`+"\n", *msg.ID)
		case "session/new":
			fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"sessionId":"sess-42"}}`+"\n", *msg.ID)
		case "session/prompt":
			fmt.Printf(`{"jsonrpc":"2.0","id":99,"method":"session/request_permission","params":{"sessionId":"sess-42"}}` + "\n")
			sc.Scan()
			fmt.Printf(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess-42","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ACP owned session ok"}}}}` + "\n")
			fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"stopReason":"end_turn"}}`+"\n", *msg.ID)
		}
	}
	os.Exit(0)
}

func TestACPRunnerOwnsSessionAndStreamsUpdates(t *testing.T) {
	t.Setenv("CLANKR_ACP_HELPER", "1")
	var gotUpdate ACPUpdate
	runner := NewACPRunner(os.Args[0], "-test.run=TestHelperACPProcess")
	runner.OnUpdate = func(u ACPUpdate) {
		gotUpdate = u
	}
	out, err := runner.Run(context.Background(), Request{
		Workdir: t.TempDir(),
		Prompt:  "say hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out != "ACP owned session ok" {
		t.Fatalf("unexpected ACP output: %q", out)
	}
	if gotUpdate.SessionID != "sess-42" {
		t.Fatalf("expected sessionId=sess-42, got %q", gotUpdate.SessionID)
	}
}
