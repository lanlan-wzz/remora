package main

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func serveDiagnostics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/diagnostics":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<title>Remora diagnostics</title>
		<script>
		console.error("before-recording")
		const realFetch = window.fetch.bind(window)
		window.fetch = () => {throw new Error('page shim')}
		function demo() {
		  console.warn("warning-sample")
		  console.error("failed-sample", 23)
		  realFetch("/api/result?private=query-secret").then(r=>r.text()).then(()=>document.querySelector('output').textContent='请求完成')
		  realFetch("/api/fail").then(r=>r.text())
		  throw new Error("exception-sample")
		}
		</script><button onclick="demo()">发起请求</button><output></output>`)
	case "/api/result":
		if _, err := r.Cookie("member"); err != nil {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("X-Private", "header-secret")
		fmt.Fprint(w, `{"signedIn":true}`)
	case "/api/echo":
		if r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(415)
			return
		}
		b, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, `{"method":"%s","data":%s}`, r.Method, b)
	case "/api/fail":
		w.WriteHeader(503)
		fmt.Fprint(w, `{"message":"unavailable"}`)
	case "/api/redirect":
		http.Redirect(w, r, "/api/result", 302)
	case "/api/slow":
		time.Sleep(500 * time.Millisecond)
		fmt.Fprint(w, "{}")
	case "/api/data":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "中文😀")
	case "/api/chunked":
		fmt.Fprint(w, `{"first":1,`)
		w.(http.Flusher).Flush()
		fmt.Fprint(w, `"second":2}`)
	case "/api/binary":
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write([]byte{0, 1})
	}
}

func testDiagnostics(t *testing.T, exe, site, other string) {
	cli := testCLI(t, exe)
	opened := cli(true, "open", site+"/diagnostics?private=page-secret", "--wait", "发起请求")
	id := strconv.Itoa(int(opened["tab"].(float64)))
	cli(true, "bind", "diag", "--tab", id)
	defer cli(true, "close", "--tab", id)
	run := func(ok bool, args ...string) object {
		t.Helper()
		return cli(ok, append(args, "--tab", "diag")...)
	}
	run(false, "network")
	run(false, "run", `[{"op":"click","target":"发起请求"},{"op":"wait","idle":200}]`)
	if run(true, "watch")["watching"] != false || strings.Contains(run(true, "text")["text"].(string), "请求完成") {
		t.Fatal("An unarmed wait triggered a click or enabled capture")
	}
	run(true, "watch", "start")
	defer func() {
		if t.Failed() && run(true, "watch")["watching"] == true {
			t.Log(run(true, "network"), run(true, "errors"))
		}
	}()
	run(true, "run", `[{"op":"click","target":"发起请求"},{"op":"wait","idle":200,"timeout":3000}]`)
	if got := run(true, "watch", "start"); got["requests"].(float64) < 2 {
		t.Fatal("Repeated start reset the recording", got)
	}
	network := run(true, "network", "--filter", "/api/result")
	if network["total"] != float64(1) {
		t.Fatal(network)
	}
	row := network["requests"].([]any)[0].(map[string]any)
	if row["url"] != site+"/api/result" || row["status"] != float64(200) || row["state"] != "finished" {
		t.Fatal(row)
	}
	requestID := fmt.Sprint(row["id"])
	detail := run(true, "network", requestID)
	if info := detail["request"].(map[string]any); info["protocol"] == nil || info["ttfbMs"] == nil {
		t.Fatal(detail)
	}
	if detail["body"] != nil || strings.Contains(fmt.Sprint(network, detail), "secret") {
		t.Fatal("Network metadata leaked body, query or header")
	}
	if got := run(true, "network", requestID, "--body"); got["body"] != `{"signedIn":true}` || got["truncated"] != false {
		t.Fatal(got)
	}
	if got := run(true, "network", requestID, "--body", "--max-bytes", "2"); got["body"] != `{"` || got["truncated"] != true {
		t.Fatal(got)
	}
	if failed := run(true, "network", "--failed", "--filter", "/api/"); failed["total"] != float64(1) {
		t.Fatal(failed)
	}
	if got := run(true, "network", "--filter", "/api/", "--method", "get", "--status", "503", "--type", "fetch", "--failed"); got["total"] != float64(1) {
		t.Fatal("Combined request filters", got)
	}
	for _, filter := range [][]string{{"--method", "POST"}, {"--status", "200"}, {"--type", "XHR"}} {
		if got := run(true, "network", "--filter", "/api/fail", filter[0], filter[1]); got["total"] != float64(0) {
			t.Fatal("Request ignored filter", filter, got)
		}
	}
	log := fmt.Sprint(run(true, "errors"))
	for _, needle := range []string{"warning-sample", "failed-sample", "exception-sample", "HTTP 503"} {
		if !strings.Contains(log, needle) {
			t.Fatal("Missing error", needle, log)
		}
	}
	if strings.Contains(log, "before-recording") || strings.Contains(log, "secret") {
		t.Fatal("Replayed or sensitive messages", log)
	}
	cli(true, "watch", "start", "--tab", other)
	cli(false, "network", requestID, "--tab", other)
	if otherLog := cli(true, "errors", "--tab", other, "--filter", "sample"); otherLog["total"] != float64(0) {
		t.Fatal(otherLog)
	}
	cli(true, "watch", "stop", "--tab", other)
	run(true, "watch", "clear")
	run(false, "network", requestID)
	if got := run(true, "watch"); got["requests"] != float64(0) || got["errors"] != float64(0) {
		t.Fatal(got)
	}
	run(true, "eval", "void realFetch('/api/slow').then(r=>r.text())")
	if got := run(true, "network", "--filter", "/api/slow"); got["total"] != float64(1) {
		t.Fatal(got)
	}
	run(true, "watch", "clear")
	if got := run(false, "wait", "--idle", "100", "--timeout", "240"); got["code"] != "WAIT_TIMEOUT" {
		t.Fatal("Clearing history forgot an in-flight request", got)
	}
	run(true, "wait", "--idle", "100", "--timeout", "2000")
	if got := run(true, "network", "--filter", "/api/slow"); got["total"] != float64(0) {
		t.Fatal("Cleared request reappeared", got)
	}
	if got := run(true, "request", "/api/result"); got["body"] != `{"signedIn":true}` {
		t.Fatal(got)
	}
	run(true, "wait", "--idle", "100", "--timeout", "1500")
	if got := run(true, "network", "--failed"); got["total"] != float64(0) {
		t.Fatal("A successful same-origin request was recorded as failed", got)
	}
	if got := run(true, "request", "/api/echo", "--json", `{"q":"中文"}`); got["body"] != `{"method":"POST","data":{"q":"中文"}}` {
		t.Fatal(got)
	}
	if got := run(true, "request", "/api/chunked"); got["body"] != `{"first":1,"second":2}` || got["truncated"] != false {
		t.Fatal(got)
	}
	if got := run(true, "request", "/api/data", "--max-bytes", "7"); got["body"] != "中文" || got["truncated"] != true {
		t.Fatal(got)
	}
	if got := run(true, "request", "/api/binary"); got["bodyOmitted"] != "binary" {
		t.Fatal(got)
	}
	if got := run(true, "network", "--failed"); got["total"] != float64(0) {
		t.Fatal("Truncating a response must not be reported as an HTTP failure", got)
	}
	if got := run(false, "request", "/api/fail"); got["status"] != float64(503) || got["body"] != `{"message":"unavailable"}` {
		t.Fatal(got)
	}
	run(false, "request", "/api/redirect")
	run(false, "request", "https://example.invalid/api")
	run(false, "request", "file:///tmp/invalid")
	if got := run(false, "request", "/api/slow", "--timeout", "100"); !strings.Contains(fmt.Sprint(got["error"]), "timed out") {
		t.Fatal(got)
	}
	run(true, "watch", "stop")
	run(false, "errors")
	if got := run(true, "watch"); got["watching"] != false {
		t.Fatal(got)
	}
	run(true, "request", "/api/result")
	run(false, "network")
}
