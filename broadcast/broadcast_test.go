package broadcast

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHubFakeAndPrivateAuth(t *testing.T) {
	hub := NewHub(func(r *http.Request, ch string) bool {
		return r.Header.Get("Authorization") == "Bearer ok"
	})

	reqBad := httptest.NewRequest(http.MethodGet, "/ws", nil)
	if err := hub.Subscribe(reqBad, "private-orders", nil); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	rec := hub.Fake()
	if err := hub.Broadcast(context.Background(), "orders", "OrderCreated", map[string]int{"id": 1}); err != nil {
		t.Fatalf("Broadcast: %v", err)
	}
	msgs := rec.Messages()
	if len(msgs) != 1 || msgs[0].Channel != "orders" || msgs[0].Event != "OrderCreated" {
		t.Fatalf("unexpected messages: %+v", msgs)
	}
}

func TestWebSocketUpgradeAndBroadcast(t *testing.T) {
	hub := NewHub(nil)
	srv := httptest.NewServer(hub)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/?channel=chat"
	req, _ := http.NewRequest(http.MethodGet, strings.Replace(wsURL, "ws://", "http://", 1), nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")

	// Dial raw TCP to verify real RFC 6455 handshake + frame delivery.
	addr := strings.TrimPrefix(srv.URL, "http://")
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("net.Dial: %v", err)
	}
	defer nc.Close()

	if err := req.Write(nc); err != nil {
		t.Fatalf("req.Write: %v", err)
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		t.Fatalf("ReadResponse: %v", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101", resp.StatusCode)
	}

	// Wait briefly until subscription is registered, then broadcast.
	for range 50 {
		hub.mu.RLock()
		n := len(hub.channels["chat"])
		hub.mu.RUnlock()
		if n > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if err := hub.Broadcast(context.Background(), "chat", "MessageSent", map[string]string{"text": "hi"}); err != nil {
		t.Fatalf("Broadcast: %v", err)
	}

	clientConn := &Conn{netConn: nc, br: br}
	op, payload, err := clientConn.ReadFrame()
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if op != 0x1 {
		t.Fatalf("opcode = %d, want 1", op)
	}
	var got Message
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Channel != "chat" || got.Event != "MessageSent" {
		t.Fatalf("got = %+v", got)
	}
}
