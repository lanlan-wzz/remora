package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func testAutomation(t *testing.T, exe, site string) {
	cli := testCLI(t, exe)
	first := fmt.Sprintf("%.0f", cli(true, "open", site+"/one", "--wait", "Welcome back")["tab"])
	second := fmt.Sprintf("%.0f", cli(true, "open", site+"/two", "--wait", "Welcome back")["tab"])
	defer cli(true, "close", "--tab", second, "--scope", "b")
	defer cli(true, "close", "--tab", first, "--scope", "a")
	cli(true, "bind", "app", "--scope", "a", "--tab", first)
	cli(true, "bind", "app", "--scope", "b", "--tab", second)
	a := func(ok bool, args ...string) object {
		t.Helper()
		return cli(ok, append(args, "--tab", "app", "--scope", "a")...)
	}
	cli(false, "text", "--tab", "app")
	if got := a(true, "eval", "location.pathname"); got["value"] != "/one" {
		t.Fatal(got)
	}
	if got := cli(true, "eval", "location.pathname", "--scope", "b", "--tab", "app"); got["value"] != "/two" {
		t.Fatal(got)
	}
	for _, item := range cli(true, "tabs", "--scope", "b")["tabs"].([]any) {
		row := item.(map[string]any)
		if (len(row["names"].([]any)) > 0) != (fmt.Sprintf("%.0f", row["id"]) == second) {
			t.Fatal(row)
		}
	}
	cmd := exec.Command(exe, "session", "--tab", "app", "--scope", "a")
	cmd.Stdin = strings.NewReader("[\"eval\",\"location.pathname\",\"--scope\",\"b\"]\n[\"eval\",\"location.pathname\"]\n")
	out, err := cmd.Output()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if err != nil || len(lines) != 2 || !strings.Contains(lines[0], "/two") || !strings.Contains(lines[1], "/one") {
		t.Fatal(string(out), err)
	}
	cli(true, "unbind", "app", "--scope", "b")
	a(true, "snapshot")
	cli(true, "detach", "--all", "--scope", "b")
	ids := cli(true, "detach", "--tab", first, "--scope", "b")["detached"].([]any)
	if len(ids) != 1 || fmt.Sprintf("%.0f", ids[0]) != first {
		t.Fatal("Explicit detach should release another scope's idle tab", ids)
	}
	a(true, "wait", "--js", "Promise.resolve(document.body)", "--timeout", "100000")
	a(true, "eval", "window.until = performance.now() + 300")
	if got := a(true, "wait", "--js", "performance.now() >= window.until", "--timeout", "3000"); got["waitedMs"].(float64) < 100 {
		t.Fatal(got)
	}
	if got := a(false, "wait", "--js", "Promise.reject(new Error('bad predicate'))"); got["code"] != "JS_ERROR" {
		t.Fatal(got)
	}
	if got := a(false, "wait", "--js", "new Promise(()=>{})", "--timeout", "125"); got["code"] != "WAIT_TIMEOUT" {
		t.Fatal(got)
	}
	a(true, "eval", "document.addEventListener('click', () => window.clicks = (window.clicks || 0) + 1)")
	got := a(false, "run", `[{"op":"click","target":"查找"},{"op":"wait","js":"false","timeout":150},{"op":"click","target":"查找"}]`, "--results")
	if got["code"] != "WAIT_TIMEOUT" || got["completed"] != float64(1) || got["failedStep"] != float64(2) {
		t.Fatal(got)
	}
	a(true, "wait", "--js", "window.clicks === 1", "--timeout", "500")

	finish := make(chan struct{})
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "X-Service-Group")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == "OPTIONS" {
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/stream") {
			fmt.Fprint(w, r.Header.Get("X-Service-Group"))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch r.URL.Path {
		case "/api/stream":
			fmt.Fprint(w, ": comment\r\nevent: delta\r\ndata: private-content\r\n\r\n")
			w.(http.Flusher).Flush()
			select {
			case <-finish:
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Second):
				return
			}
			fmt.Fprint(w, "data: {\"event\":\r\ndata: \"tool_error\"}\r\n\r\ndata: [DONE]\n\n")
		case "/api/stream-short":
			fmt.Fprint(w, "data: {\"type\":\"message_end\"}\n\n: keep-alive\r\n: heartbeat")
		case "/api/stream-partial":
			fmt.Fprint(w, "data: ok\n\n: heartbeat\ndata: unfinished")
		case "/api/stream-native":
			fmt.Fprint(w, "event: notice\ndata: private-content\n\n")
		}
	}))
	defer api.Close()
	url := api.URL
	header := "--header=X-Service-Group: test-routing"
	if got := a(true, "route", "set", url+"/api", header); got["routing"] != true || strings.Contains(fmt.Sprint(got), "test-routing") {
		t.Fatal(got)
	}
	a(false, "route", "set", url+"/api", header)
	for _, op := range []string{"text", "detach", "close", "route", "watch"} {
		if got := cli(false, op, "--tab", first, "--scope", "b"); got["code"] != "SCOPE_CONFLICT" {
			t.Fatal(got)
		}
	}
	cli(true, "detach", "--all", "--scope", "b")
	fetch := "fetch('" + url + "/api/group?q=hidden', {method:'POST',headers:{'x-service-group':'old'}}).then(r=>r.text())"
	xhr := "new Promise(resolve=>{const x=new XMLHttpRequest();x.open('GET','" + url + "/api');x.onload=()=>resolve(x.responseText);x.send()})"
	for _, expr := range []string{fetch, xhr} {
		if got := a(true, "eval", expr); got["value"] != "test-routing" {
			t.Fatal("route did not match", got)
		}
	}
	if got := a(true, "eval", strings.Replace(fetch, "/api/", "/apix/", 1)); got["value"] != "old" {
		t.Fatal("route escaped path", got)
	}
	if got := cli(true, "eval", fetch, "--scope", "b", "--tab", second); got["value"] != "old" {
		t.Fatal("route escaped tab", got)
	}
	if got := a(true, "route"); got["hits"] != float64(2) || got["errors"] != float64(0) {
		t.Fatal(got)
	}
	a(true, "watch", "start")
	a(true, "eval", "fetch('"+url+"/api/stream-short').then(r=>r.text())")
	if got := a(true, "network", "--sse"); got["total"] != float64(0) {
		t.Fatal(got)
	}
	a(true, "watch", "start", "--sse")
	a(true, "eval", "void (window.stream = fetch('"+url+"/api/stream',{method:'POST'}).then(r=>r.text()))")
	sse := func(filter string, total int) map[string]any {
		t.Helper()
		var got object
		for range 40 {
			got = a(true, "network", "--sse", "--filter", filter)
			if got["total"] == float64(1) {
				row := got["requests"].([]any)[0].(map[string]any)
				stats := row["sse"].(map[string]any)
				if stats["total"] == float64(total) && stats["partial"] == false && !strings.Contains(fmt.Sprint(row), "private-content") {
					return stats
				}
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatal("unexpected SSE stats", got)
		return nil
	}
	sse("/api/stream", 1)
	close(finish)
	a(true, "wait", "--js", "window.stream.then(text=>text.includes('[DONE]'))")
	if stats := sse("/api/stream", 3); stats["done"] != float64(1) || stats["errors"] != float64(1) || stats["eventCounts"].(map[string]any)["delta"] != float64(1) {
		t.Fatal(stats)
	}
	a(true, "eval", "fetch('"+url+"/api/stream-short').then(r=>r.text())")
	sse("stream-short", 1)
	a(true, "eval", "fetch('"+url+"/api/stream-partial').then(r=>r.text())")
	a(true, "wait", "--idle", "100")
	partial := a(true, "network", "--sse", "--filter", "stream-partial")["requests"].([]any)[0].(map[string]any)
	if partial["sse"].(map[string]any)["partial"] != true {
		t.Fatal("Unfinished event was not reported", partial)
	}
	a(true, "eval", "new Promise(resolve=>{const es=new EventSource('"+url+"/api/stream-native');es.addEventListener('notice',()=>{es.close();resolve(true)})})", "--timeout", "3000")
	sse("stream-native", 1)
	a(true, "watch", "stop")
	if got := a(true, "eval", fetch); got["value"] != "test-routing" {
		t.Fatal("watch stop removed routing", got)
	}
	a(true, "route", "clear")
	if got := a(true, "eval", fetch); got["value"] != "old" {
		t.Fatal("route not cleared", got)
	}
	a(true, "watch", "start")
	if got := cli(false, "detach", "--tab", first, "--scope", "b"); got["code"] != "SCOPE_CONFLICT" {
		t.Fatal("Another scope must not stop a watch", got)
	}
	a(true, "route", "set", url+"/api", header, "--ttl", "1s")
	time.Sleep(1100 * time.Millisecond)
	if got := a(true, "route"); got["routing"] != false || a(true, "watch")["watching"] != true {
		t.Fatal(got)
	}
	a(true, "watch", "stop")
	a(true, "route", "set", url+"/api", header)
	a(true, "goto", url+"/landing")
	if got := a(true, "route"); got["routing"] != false {
		t.Fatal("cross-origin navigation retained rule", got)
	}
}
