package remora

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestValidateBeforeConnecting(t *testing.T) {
	t.Setenv("REMORA_HOME", t.TempDir())
	t.Setenv("REMORA_TAB", "")
	existing := filepath.Join(t.TempDir(), "existing")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"run", `[{"op":"click","target":"OK","tabId":5}]`}, "unknown field"},
		{[]string{"run", `[{"op":"click","target":"OK"}] []`}, "one JSON array"},
		{[]string{"run", `[{"op":"wait","text":"Done","timeoutMs":1000}]`}, "unknown field"},
		{[]string{"run", `[{"op":"click","target":"OK"},{"op":"select","target":"城市"}]`}, "Step 2"},
		{[]string{"run", `[{"op":"click","target":"OK"},{"op":"wait","text":"Done","autoWait":10}]`}, "Step 2"},
		{[]string{"run", `[{"op":"click","target":"OK","autoWait":30001}]`}, "autoWait"},
		{[]string{"run", `[{"op":"click","target":"OK","compact":true}]`}, "compact"},
		{[]string{"click", "Save", "--auto-wait", "-1"}, "--auto-wait"},
		{[]string{"run", `[{"op":"press","key":"Enter"}]`, "--auto-wait", "30001"}, "--auto-wait"},
		{[]string{"press", "Enter", "--auto-wait", "200"}, "with a target"},
		{[]string{"config", "--auto-wait", "-1"}, "--auto-wait"},
		{[]string{"check", "保存", "--auto-wait", "30001"}, "--auto-wait"},
		{[]string{"goto", "https://example.org"}, "Select a tab"},
		{[]string{"reload"}, "Select a tab"},
		{[]string{"back"}, "Select a tab"},
		{[]string{"forward"}, "Select a tab"},
		{[]string{"goto", "file:///tmp/test", "--tab", "7"}, "HTTP(S)"},
		{[]string{"open", "https://example.org", "--timeout", "0"}, "--timeout"},
		{[]string{"scroll", "NaN"}, "finite"},
		{[]string{"scroll", "10", "--x", "Inf"}, "finite"},
		{[]string{"snapshot", "--within", "css="}, "CSS selector"},
		{[]string{"snapshot", "--context", "css= "}, "--context"},
		{[]string{"snapshot", "--context", "article", "--limit", "101"}, "--context"},
		{[]string{"snapshot", "--shared-context"}, "--context"},
		{[]string{"snapshot", "--attrs", "--limit", "101"}, "--attrs"},
		{[]string{"run", `[{"op":"snapshot","sharedContext":true}]`}, "--context"},
		{[]string{"run", `[{"op":"click","target":"css=button","attrs":true}]`}, "--attrs"},
		{[]string{"run", `[{"op":"click","target":"foo","context":"tr"}]`}, "--context"},
		{[]string{"run", `[{"op":"click","target":"css=#star","verify":""}]`}, "verify"},
		{[]string{"run", `[{"op":"click","target":"18","verify":".off"}]`}, "stable"},
		{[]string{"run", `[{"op":"click","target":"@bad","verify":".off"}]`}, "Invalid ref"},
		{[]string{"run", `[{"op":"click","target":"@1.1234567890.1","verify":".off"}]`, "--tab", "2"}, "different tabs"},
		{[]string{"run", `[{"op":"click","target":"css=button","verify":".off","within":"tr"}]`}, "within"},
		{[]string{"run", `[{"op":"click","target":"testid=star","verify":".off","timeout":30001}]`}, "timeout"},
		{[]string{"run", `[{"op":"wait","target":"css=button","verify":".off"}]`}, "verify"},
		{[]string{"screenshot", existing}, "Destination already exists"},
		{[]string{"source", "1", "--tab", "7", "--output", existing}, "Destination already exists"},
		{[]string{"download", "/report", existing, "--tab", "7"}, "Destination already exists"},
		{[]string{"screenshot", "test.png", "--full-page", "--target", "Save"}, "none of the others"},
		{[]string{"screenshot", "test.png", "--target", " "}, "--target"},
		{[]string{"screenshot", "test.png", "--frame", "editor"}, "--target"},
		{[]string{"screenshot", "test.png", "--tab", "7", "--target", "@8.0123456789.42"}, "different tabs"},
		{[]string{"run", `[{"op":"click","target":"Save","fullPage":true}]`}, "fullPage"},
		{[]string{"run", `[{"op":"click","target":"Save","within":"form"}]`}, "within"},
		{[]string{"press", "Shift+Shift+Tab"}, "modifier"},
		{[]string{"press", "Typo+Tab"}, "modifier"},
		{[]string{"wait", "Ready", "--target", "Save"}, "either text or a target"},
		{[]string{"wait", "--target", "@15.AAAA000000.9", "--tab", "12"}, "different tabs"},
		{[]string{"text", "--offset", "-1"}, "offset"},
		{[]string{"open", "https://example.org", "--tab", "4"}, "creates a new tab"},
		{[]string{"open", "file:///tmp/test"}, "HTTP(S)"},
		{[]string{"detach"}, "detach --tab"},
		{[]string{"detach", "--tab", "2", "--all"}, "detach --tab"},
		{[]string{"bind", "123"}, "starting with"},
		{[]string{"close"}, "close --tab"},
		{[]string{"wait", "--target", "OK", "--state", "wrong"}, "Unknown wait state"},
		{[]string{"wait", "OK", "--url", "/ok"}, "wait --url alone"},
		{[]string{"wait", "OK", "--state", "hidden"}, "requires --target"},
		{[]string{"wait", "OK", "--exact"}, "--url"},
		{[]string{"run", `[{"op":"focus","target":"OK"},{"op":"hover"}]`}, "Step 2"},
		{[]string{"watch", "start"}, "Select a tab"},
		{[]string{"scripts"}, "Select a tab"},
		{[]string{"source", "1"}, "Select a tab"},
		{[]string{"search", "更新"}, "Select a tab"},
		{[]string{"scripts", "--tab", "app", "--offset", "-1"}, "--offset"},
		{[]string{"search", " \n", "--tab", "1"}, "one line"},
		{[]string{"search", "发布", "--tab", "1", "--limit", "201"}, "--limit"},
		{[]string{"source", "not-id", "--tab", "app"}, "script ID"},
		{[]string{"source", "5", "--tab", "app", "--output", "x.js", "--compare", "y.js"}, "none of the others"},
		{[]string{"source", "5", "--tab", "app", "--output", "x.js", "--max-bytes", "100"}, "none of the others"},
		{[]string{"watch", "oops", "--tab", "app"}, "watch start"},
		{[]string{"network", "--body", "--tab", "app"}, "network ID"},
		{[]string{"network", "x", "--tab", "app"}, "positive request ID"},
		{[]string{"errors", "--limit", "201", "--tab", "app"}, "--limit"},
		{[]string{"request", "/api", "--tab", "1", "--json", "{"}, "Invalid --json"},
		{[]string{"request", "/api", "--tab", "1", "--json", "{}", "-X", "GET"}, "cannot send"},
		{[]string{"request", "/api", "--tab", "1", "--timeout", "30001"}, "--timeout"},
		{[]string{"request", "/api", "--tab", "1", "--max-bytes", "-1"}, "--max-bytes"},
		{[]string{"request", "/api", "--tab", "1", "-X", "OTHER"}, "Unsupported"},
		{[]string{"wait", "--idle", "0"}, "--idle"},
		{[]string{"wait", "--js", "true"}, "Select a tab"},
		{[]string{"wait", "--js", "  ", "--tab", "12"}, "JavaScript expression"},
		{[]string{"wait", "--js", "true", "--idle", "200", "--tab", "12"}, "no other condition"},
		{[]string{"wait", "--js", "true", "--timeout", "120001", "--tab", "12"}, "120000"},
		{[]string{"run", `[{"op":"click","target":"OK"},{"op":"wait","js":"true"}]`}, "Select a tab"},
		{[]string{"tabs", "--scope", "invalid/name"}, "--scope"},
		{[]string{"watch", "clear", "--sse", "--tab", "1"}, "watch start"},
		{[]string{"network", "12", "--sse", "--tab", "1"}, "list filters"},
		{[]string{"network", "12", "--method", "GET", "--tab", "1"}, "list filters"},
		{[]string{"network", "12", "--type", "XHR", "--tab", "1"}, "list filters"},
		{[]string{"network", "--status", "600", "--tab", "1"}, "--status"},
		{[]string{"network", "--status", "0", "--tab", "1"}, "--status"},
		{[]string{"route", "set", "https://example.org", "--header", "X-Group: dev"}, "Select a tab"},
		{[]string{"route", "set", "https://*.example.org", "--tab", "1"}, "absolute HTTP"},
		{[]string{"route", "set", "https://example.org/?secret", "--tab", "1"}, "absolute HTTP"},
		{[]string{"route", "set", "https://example.org", "--tab", "1", "--header", "Cookie: secret"}, "--header"},
		{[]string{"route", "set", "https://example.org", "--tab", "1", "--header", "X-Group: dev\r\nInjected: x"}, "--header"},
		{[]string{"route", "set", "https://example.org", "--tab", "1", "--header", "X-Group: dev", "--ttl", "0s"}, "--ttl"},
		{[]string{"route", "clear", "--tab", "1", "--ttl", "5m"}, "route status"},
		{[]string{"eval", "document.title"}, "Select a tab"},
		{[]string{"eval", " ", "--tab", "12"}, "JavaScript expression"},
		{[]string{"eval", "1", "--tab", "12", "--timeout", "0"}, "--timeout"},
		{[]string{"snapshot", "--frame", ""}, "frame ID"},
		{[]string{"upload", "css=#file", "input.txt"}, "--tab"},
		{[]string{"run", `[{"op":"upload","target":"css=#file","value":"input.txt"}]`}, "separately"},
		{[]string{"wait", "--idle", "500", "--url", "/ok"}, "--idle"},
	} {
		var result object
		cmd := commands(&result, -1)
		cmd.SetArgs(tc.args)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %s", tc.args, err, tc.want)
		}
	}
}

func TestCommandWireFormat(t *testing.T) {
	t.Setenv("REMORA_SCOPE", "")
	t.Setenv("CODEX_THREAD_ID", "thread-123")
	t.Setenv("REMORA_HOME", t.TempDir())
	t.Setenv("REMORA_TAB", "71")
	type task struct {
		Tab                       int
		Actions                   []step
		Scope                     string
		BudgetMs                  int
		KeepAliveMs               int64
		Op, Binding, Method, JSON string
	}
	requests := make(chan task, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/status" {
			fmt.Fprintf(w, `{"ok":true,"serviceVersion":%q}`, Version)
			return
		}
		var body task
		if r.URL.Path != "/run" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("Expected one browser command")
			w.WriteHeader(400)
			return
		}
		requests <- body
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer server.Close()
	t.Setenv("REMORA_PORT", strconv.Itoa(server.Listener.Addr().(*net.TCPAddr).Port))
	if _, err := install(); err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) task {
		t.Helper()
		var result object
		cmd := commands(&result, -1)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil || result["ok"] != true {
			t.Fatalf("%v: %v %v", args, result, err)
		}
		return <-requests
	}
	batch := call("select", "城市", "杭州", "--wait", "已更新", "--snapshot")
	if batch.Scope != "thread-123" {
		t.Fatal(batch)
	}
	if s := call("snapshot", "--context", "css=article").Actions[0]; s.Context != "article" {
		t.Fatal(s)
	}
	if s := call("snapshot", "--context", "article", "--shared-context", "--attrs").Actions[0]; !s.SharedContext || !s.Compact || !s.Attrs {
		t.Fatal(s)
	}
	refClick := call("run", `[{"op":"click","target":"@71.1234567890.55","verify":".off","within":"css=article"}]`)
	if s := refClick.Actions[0]; refClick.Tab != 71 || s.Ref == nil || s.Ref.Node != 55 || s.Target != "" || s.Within != "article" || *s.Verify != ".off" {
		t.Fatal(refClick)
	}
	verified := `[{"op":"click","target":"testid=star","verify":"css=.off","timeout":1500}]`
	if s := call("run", verified).Actions[0]; s.Verify == nil || *s.Verify != ".off" || s.Timeout != 1500 {
		t.Fatal(s)
	}
	t.Setenv("REMORA_SCOPE", "runner")
	if got := call("wait", "--js", "window.ready", "--timeout", "100000"); got.Scope != "runner" ||
		got.BudgetMs != 120000 || got.Actions[0].JS != "window.ready" || relayTimeout(got.BudgetMs).Seconds() != 130 {
		t.Fatal(got)
	}
	if got := call("tabs", "--scope", "explicit"); got.Scope != "explicit" {
		t.Fatal(got)
	}
	if batch.Tab != 71 || batch.KeepAliveMs != 120000 || len(batch.Actions) != 3 || batch.Actions[0].Value != "杭州" ||
		batch.Actions[1].Text != "已更新" || batch.Actions[2].Op != "snapshot" {
		t.Fatal(batch)
	}
	page := call("snapshot", "--tab", "72", "--filter", "save", "--limit", "3", "--offset", "5", "--text")
	if page.Tab != 72 || page.Actions[0].Offset != 5 || page.Actions[0].Filter != "save" || page.Actions[0].Limit != 3 ||
		page.Actions[1].Op != "text" {
		t.Fatal(page)
	}
	wait := call("wait", "--target", "@71.0123456789.5", "--timeout", "400")
	if wait.Actions[0].Ref.Node != 5 || wait.Actions[0].Timeout != 400 {
		t.Fatal(wait)
	}
	compact := call("snapshot", "--compact", "--text")
	if len(compact.Actions) != 2 || !compact.Actions[0].Compact || compact.Actions[1].Op != "text" {
		t.Fatal(compact)
	}
	batch = call("run", `[{"op":"click","target":"OK"},{"op":"press","key":"Enter"},{"op":"focus","target":"q","autoWait":500},{"op":"snapshot","filter":"list"}]`,
		"--auto-wait", "3000", "--compact", "--snapshot")
	if len(batch.Actions) != 4 || batch.Actions[0].AutoWait != 3000 || batch.Actions[1].AutoWait != 0 ||
		batch.Actions[2].AutoWait != 500 || !batch.Actions[3].Compact || batch.Actions[3].Filter != "list" {
		t.Fatal(batch)
	}
	for i, line := range []string{`["click","OK","--compact","--auto-wait","3000"]`, `["click","OK"]`} {
		if result := sessionCommand([]byte(line), "73", "default", -1); result["ok"] != true {
			t.Fatal(result)
		}
		actions := (<-requests).Actions
		if i == 0 && (len(actions) != 2 || !actions[1].Compact || actions[0].AutoWait != 3000) ||
			i == 1 && (len(actions) != 1 || actions[0].AutoWait != 0) {
			t.Fatal(actions)
		}
	}
	var result object
	cmd := commands(&result, -1)
	cmd.SetIn(strings.NewReader(`{"key":9007199254740993}`))
	cmd.SetArgs([]string{"request", "/api", "--tab", "app", "-X", "patch", "--json", "-"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := <-requests; got.Op != "request" || got.Binding != "app" || got.Method != "PATCH" || got.JSON != `{"key":9007199254740993}` {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		line string
		tab  int
	}{
		{`["text","--tab","92"]`, 92},
		{`["text"]`, 73},
	} {
		if result := sessionCommand([]byte(tc.line), "73", "default", -1); result["ok"] != true {
			t.Fatal(result)
		}
		if got := (<-requests).Tab; got != tc.tab {
			t.Fatalf("session tab %d, expected %d", got, tc.tab)
		}
	}
	if got := call("press", "Control+Shift+a", "q"); got.Actions[0].Modifiers != 10 || got.Actions[0].KeyCode != 65 || got.Actions[0].Key != "a" {
		t.Fatal(got)
	}
	for line, want := range map[string]int{`["click","OK"]`: 2000, `["click","OK","--auto-wait","0"]`: 0, `["fill","Name","foo","--auto-wait","1500"]`: 1500} {
		if result := sessionCommand([]byte(line), "73", "default", 2000); result["ok"] != true {
			t.Fatal(result)
		}
		if got := (<-requests).Actions[0].AutoWait; got != want {
			t.Fatalf("wait %d want %d", got, want)
		}
	}
}

func TestOldServiceCannotIgnoreVerify(t *testing.T) {
	t.Setenv("REMORA_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status" {
			t.Error("Unsafe request to old service", r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"serviceVersion":"0.12.3"}`)
	}))
	defer server.Close()
	t.Setenv("REMORA_PORT", strconv.Itoa(server.Listener.Addr().(*net.TCPAddr).Port))
	if _, err := install(); err != nil {
		t.Fatal(err)
	}
	resp := sessionCommand([]byte(`["run","[{\"op\":\"click\",\"target\":\"css=button\",\"verify\":\".off\"}]"]`), "42", "default", -1)
	if resp["ok"] != false || !strings.Contains(fmt.Sprint(resp["error"]), "setup --reload") {
		t.Fatal(resp)
	}
}

func TestSessionReadsOneCommandAtATime(t *testing.T) {
	if got := sessionCommand([]byte(`["close"]`), "123", "default", -1); !strings.Contains(fmt.Sprint(got["error"]), "close --tab") {
		t.Fatal("close must specify its own tab", got)
	}
	input := strings.NewReader(`not-json
["fill","name","-"]
["session"]
["snapshot","--help"]`)
	var output bytes.Buffer
	if err := runSession(input, &output, "", "default", -1); err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(output.Bytes()), []byte("\n"))
	if len(lines) != 4 {
		t.Fatalf("expected four lines: %s", output.String())
	}
	for i, line := range lines {
		var result object
		if json.Unmarshal(line, &result) != nil || result["ok"] != (i == 3) {
			t.Fatalf("unexpected result: %s", line)
		}
	}
}
