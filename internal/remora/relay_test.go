package remora

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestStopWaitsForLegacyRelay(t *testing.T) {
	released := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		json.NewEncoder(w).Encode(object{"ok": true, "stopped": true})
		w.(http.Flusher).Flush()
		// Older relays closed the listener after flushing the response.
		time.Sleep(30 * time.Millisecond)
		close(released)
	}))
	defer server.Close()
	t.Setenv("REMORA_HOME", t.TempDir())
	t.Setenv("REMORA_PORT", strconv.Itoa(server.Listener.Addr().(*net.TCPAddr).Port))
	if _, err := install(); err != nil {
		t.Fatal(err)
	}
	if got, err := request("stop", nil); err != nil || got["stopped"] != true {
		t.Fatal(got, err)
	}
	select {
	case <-released:
	default:
		t.Fatal("Stop returned before the old relay finished its response")
	}
}

func TestRelayRoutesRepliesAndReportsDisconnect(t *testing.T) {
	r := &relay{config: config{BrowserKey: "test-only"}, pending: make(map[uint64]chan json.RawMessage), readTimeout: 300 * time.Millisecond}
	server := httptest.NewServer(http.HandlerFunc(r.connect))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dial := func(key string) *websocket.Conn {
		t.Helper()
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"?nonce=test", &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": {"chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.CloseNow() })
		var hello struct{ Proof, Challenge string }
		if err := wsjson.Read(ctx, ws, &hello); err != nil || hello.Proof != proof(r.BrowserKey, "server:test") {
			t.Fatalf("server handshake: %v", err)
		}
		if err := wsjson.Write(ctx, ws, object{"proof": proof(key, "browser:"+hello.Challenge), "version": Version}); err != nil {
			t.Fatal(err)
		}
		return ws
	}
	wrong := dial("wrong")
	if _, _, err := wrong.Read(ctx); err == nil || ctx.Err() != nil || r.status()["connected"] != false {
		t.Fatal("Bad pairing was not rejected promptly")
	}
	ws := dial(r.BrowserKey)
	for r.status()["connected"] != true {
		if ctx.Err() != nil {
			t.Fatal("No paired browser")
		}
		time.Sleep(time.Millisecond)
	}
	// A 0.3 worker would ignore "binding" and click the currently active tab.
	r.mu.Lock()
	r.extensionVersion = "0.3.0"
	r.mu.Unlock()
	if _, err := r.run(ctx, json.RawMessage(`{"binding":"app","actions":[{"op":"click","target":"OK"}]}`)); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("Incompatible worker accepted a named action: %v", err)
	}
	r.mu.Lock()
	r.extensionVersion = Version
	r.mu.Unlock()
	if _, err := r.run(ctx, json.RawMessage(`{"op":"tabs"},"id":999`)); err == nil {
		t.Fatal("Relay accepted trailing data in a task")
	}
	type response struct {
		result json.RawMessage
		err    error
	}
	invoke := func() (uint64, <-chan response) {
		t.Helper()
		ch := make(chan response, 1)
		go func() {
			data, err := r.run(ctx, json.RawMessage(`{"op":"tabs"}`))
			ch <- response{data, err}
		}()
		var msg struct {
			ID   uint64
			Task struct{ Op string }
		}
		if err := wsjson.Read(ctx, ws, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Task.Op != "tabs" {
			t.Fatal("Missing task in relay message", msg)
		}
		return msg.ID, ch
	}
	first, a := invoke()
	second, b := invoke()
	for _, id := range []uint64{second, first} {
		if err := wsjson.Write(ctx, ws, object{"id": id, "result": id}); err != nil {
			t.Fatal(err)
		}
	}
	for id, ch := range map[uint64]<-chan response{first: a, second: b} {
		result := <-ch
		var got uint64
		if result.err != nil || json.Unmarshal(result.result, &got) != nil || got != id {
			t.Fatalf("Wrong response for %d: %s %v", id, result.result, result.err)
		}
	}
	_, pending := invoke()
	// Keep the TCP stream open but stop sending heartbeats.
	if result := <-pending; result.err == nil || !strings.Contains(result.err.Error(), "disconnected") {
		t.Fatalf("Pending request did not receive disconnect: %v", result.err)
	}
	ws = dial(r.BrowserKey)
	for r.status()["connected"] != true {
		if ctx.Err() != nil {
			t.Fatal("Browser could not reconnect after missed heartbeats")
		}
		time.Sleep(time.Millisecond)
	}
	for range 4 {
		time.Sleep(100 * time.Millisecond)
		if err := wsjson.Write(ctx, ws, object{}); err != nil {
			t.Fatal("Heartbeat did not renew read deadline", err)
		}
	}
	_, pending = invoke()
	ws.CloseNow()
	if result := <-pending; result.err == nil || !strings.Contains(result.err.Error(), "disconnected") {
		t.Fatal("Explicit close did not release pending requests", result)
	}
}
