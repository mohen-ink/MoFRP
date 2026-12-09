package node

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAgentExitsPromptlyOnContextCancel(t *testing.T) {
	connected := make(chan struct{}, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		select {
		case connected <- struct{}{}:
		default:
		}
		// Keep WS open indefinitely without sending messages (simulating Master waiting for node restart)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	agent, err := NewAgent(srv.URL, 1, "test-secret")
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- agent.Run(ctx)
	}()

	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("node agent failed to connect to mock master WS")
	}

	// Simulate OTA requestRestart() / SIGTERM canceling context
	start := time.Now()
	cancel()

	select {
	case <-done:
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("agent took too long to exit on cancel: %s", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("agent hung in ReadJSON after context cancel")
	}
}

func TestPrecheckBindPortsDetectsConflictWithoutLeaking(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen occupied port: %v", err)
	}
	defer occupied.Close()
	occPort := occupied.Addr().(*net.TCPAddr).Port

	freeLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen free port: %v", err)
	}
	freePort := freeLn.Addr().(*net.TCPAddr).Port
	_ = freeLn.Close()

	// Checking freePort + occPort must fail on occPort AND release freePort immediately.
	err = precheckBindPorts("127.0.0.1", freePort, occPort)
	if err == nil {
		t.Fatal("expected precheckBindPorts to fail on occupied port")
	}
	if !strings.Contains(err.Error(), "端口") {
		t.Fatalf("expected descriptive port error, got: %v", err)
	}

	// Verify freePort was NOT leaked
	rebind, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strings.TrimPrefix(occupied.Addr().String(), "127.0.0.1:")))
	if err == nil {
		_ = rebind.Close()
		t.Fatal("occupied port should still be busy")
	}
	rebindFree, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: freePort})
	if err != nil {
		t.Fatalf("freePort %d was leaked after failed precheck: %v", freePort, err)
	}
	_ = rebindFree.Close()
}

func TestNodeLogBufferCaptureAndTail(t *testing.T) {
	buf := NewNodeLogBuffer(5)
	_, _ = buf.Write([]byte("line 1 info\nline 2 [W] warn msg\nline 3 [E] failed: bind error\n"))
	buf.Append("info", "line 4")
	buf.Append("info", "line 5")
	buf.Append("info", "line 6")

	all := buf.Tail(10)
	if len(all) != 5 {
		t.Fatalf("expected ring buffer max 5 entries, got %d", len(all))
	}
	if all[0].Message != "line 2 [W] warn msg" || all[0].Level != "warn" {
		t.Fatalf("unexpected oldest entry: %+v", all[0])
	}
	if all[1].Level != "error" {
		t.Fatalf("expected error level detection, got: %+v", all[1])
	}
	tail2 := buf.Tail(2)
	if len(tail2) != 2 || tail2[1].Message != "line 6" {
		t.Fatalf("unexpected tail(2): %+v", tail2)
	}
}
