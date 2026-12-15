package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lanlan-wzz/remora/internal/remora"
)

type object map[string]any

func testCLI(t *testing.T, exe string) func(bool, ...string) object {
	return func(success bool, args ...string) object {
		t.Helper()
		b, err := exec.Command(exe, args...).CombinedOutput()
		var result object
		if json.Unmarshal(b, &result) != nil || result["ok"] != success || (err == nil) != success {
			t.Fatalf("%v: %s %v", args, b, err)
		}
		return result
	}
}

// Use a disposable profile and a local site. No personal data or external site is needed.
func TestChrome(t *testing.T) {
	chrome := os.Getenv("REMORA_CHROME")
	if chrome == "" {
		t.Skip("set REMORA_CHROME to a Chrome for Testing executable")
	}
	home := t.TempDir()
	t.Setenv("REMORA_HOME", home)
	t.Setenv("REMORA_TAB", "")
	t.Setenv("REMORA_SCOPE", "default")
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("REMORA_PORT", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
	listener.Close()
	exe := filepath.Join(home, "remora")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", exe, "..").CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	cli := testCLI(t, exe)
	setup := cli(true, "setup")
	defer cli(true, "stop")
	if setup["connected"] != false {
		t.Fatal("Expected an unpaired service")
	}
	rawCfg, err := os.ReadFile(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct{ Port int }
	if err := json.Unmarshal(rawCfg, &cfg); err != nil || cfg.Port == 0 {
		t.Fatal("Invalid config.json", string(rawCfg), err)
	}
	res, err := http.Post("http://127.0.0.1:"+strconv.Itoa(cfg.Port)+"/status", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Error("Unauthenticated HTTP accepted")
	}

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/workspace" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, workspacePage)
			return
		}
		if r.URL.Path == "/assist" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, assistPage)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/frame-") {
			serveFrames(w, r)
			return
		}
		if r.URL.Path == "/diagnostics" || strings.HasPrefix(r.URL.Path, "/api/") {
			serveDiagnostics(w, r)
			return
		}
		if r.URL.Path == "/controls" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<title>后台测试</title>
			<label for="field">姓名</label><input id="field" placeholder="请输入" data-testid="field"
				onfocus="document.querySelector('#state').textContent='聚焦成功'">
			<button onmouseenter="document.querySelector('#hint').hidden=false">更多操作</button>
			<button id="submit" onclick="document.querySelector('#state').textContent=document.querySelector('#field').value;
				document.querySelector('#busy').remove(); location.hash='done'"><span>提交</span></button>
			<p id="hint" hidden>提示</p><p id="busy" hidden>请求中</p><p id="state"></p>
			<button onclick="this.remove()">移除</button>
			<button disabled>禁用按钮</button><button>重名</button><button>重名</button>
			<div id="scroll" style="width:120px;height:70px;overflow:auto">
				<div style="width:1000px;height:1000px"></div></div>
			<section id="host"></section>
			<script>document.querySelector('#host').attachShadow({mode:'open'}).innerHTML =
				'<button data-testid="shadow" onclick="this.textContent=123">嵌套按钮</button>'</script>`)
			return
		}
		if r.URL.Path == "/slow" {
			time.Sleep(400 * time.Millisecond)
			fmt.Fprint(w, "<title>Slow page</title><p>加载成功</p><button>完成</button>")
			return
		}
		if r.URL.Path == "/signin" {
			http.SetCookie(w, &http.Cookie{Name: "member", Value: "yes", Path: "/", HttpOnly: true})
			http.Redirect(w, r, "/items?private=query", 302)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if _, err := r.Cookie("member"); err == nil {
			fmt.Fprintln(w, "<p>Welcome back</p>")
		}
		fmt.Fprint(w, `<title>Remora fixture</title><label>搜索<input id="q" value="old"></label>
          <button onclick="setTimeout(()=>document.querySelector('output').textContent=document.querySelector('#q').value,120)">查找</button>
          <button>More</button><button>More</button><output></output>
          <input type="password" value="never-print-this"><a href="/next">Next</a>
          <button id="late" disabled onclick="this.textContent='已处理'">继续</button>
          <button onclick="setTimeout(()=>document.querySelector('#late').disabled=false, 300)">启用</button>
          <button onclick="document.querySelector('#flag').textContent='不应执行'">最后一步</button><p id="flag"></p>
          <select aria-label="城市" onchange="document.getElementById('changed').textContent='changed:'+this.value">
            <option value="beijing">北京</option><option value="hz">杭州</option><option disabled>禁用</option>
          </select><p id="changed"></p>
          <div contenteditable="true" role="textbox" aria-label="留言">原内容</div>
          <button onclick="setTimeout(()=>window.close(),50)">关闭测试页</button>
          <p id="unicode">😀中🌐🍎文</p>`)
		if r.URL.Path == "/next" {
			fmt.Fprint(w, "<p>Next page</p>")
		}
	}))
	defer site.Close()
	dir := setup["extension"].(string)
	// Simulate a toolbar opt-in only in this test's temporary extension copy.
	worker, err := os.OpenFile(filepath.Join(dir, "worker.js"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(worker, "\nchrome.runtime.onInstalled.addListener(() => chrome.storage.local.set({ enabled: true }))")
	worker.Close()
	// Match a user-loaded unpacked extension. Without developer mode Chrome
	// disables command-line extensions when chrome.runtime.reload() runs.
	profile := filepath.Join(home, "chrome", "Default")
	if err := os.MkdirAll(profile, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "Preferences"), []byte(`{"extensions":{"ui":{"developer_mode":true}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	browser := exec.Command(chrome, "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check", "--disable-dev-shm-usage",
		"--user-data-dir="+filepath.Join(home, "chrome"), "--disable-extensions-except="+dir, "--load-extension="+dir, site.URL+"/signin")
	if err := browser.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		// Let Chrome finish writing the temporary profile before TempDir removes it.
		if err := browser.Process.Signal(syscall.SIGTERM); err != nil {
			browser.Process.Kill()
		}
		browser.Wait()
	}()
	awaitConnection := func() {
		t.Helper()
		for i := 0; i < 80; i++ {
			state := cli(true, "status")
			if state["connected"] == true {
				if state["extensionVersion"] != remora.Version || state["serviceVersion"] != remora.Version || state["cliVersion"] != remora.Version {
					t.Fatal(state)
				}
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("Chrome extension did not connect")
	}
	awaitConnection()
	cli(true, "wait", "Welcome back")
	if status := cli(true, "reload-extension"); status["connected"] != true || status["extensionVersion"] != remora.Version {
		t.Fatal("Expected a reloaded extension", status)
	}
	cli(true, "wait", "Welcome back")
	tabs := cli(true, "tabs")["tabs"].([]any)
	if len(tabs) != 1 || tabs[0].(map[string]any)["url"] != site.URL+"/items" {
		t.Fatalf("unexpected tabs %v", tabs)
	}
	id := strconv.Itoa(int(cli(true, "open", site.URL+"/other")["tab"].(float64)))
	cli(true, "wait", "Welcome back", "--tab", id)
	snap := cli(true, "snapshot", "--text", "--tab", id)
	raw, _ := json.Marshal(snap)
	if bytes.Contains(raw, []byte("never-print-this")) {
		t.Fatal("Input values exposed in snapshot")
	}
	refs := map[string]string{}
	for _, entry := range snap["controls"].([]any) {
		el := entry.(map[string]any)
		refs[el["name"].(string)] = el["ref"].(string)
	}
	cli(true, "fill", refs["搜索"], "苹果")
	cli(true, "click", refs["查找"], "--wait", "苹果")
	if strings.Contains(cli(true, "text")["text"].(string), "苹果") {
		t.Fatal("Wrong tab changed")
	}
	if !strings.Contains(cli(false, "click", "More", "--tab", id)["error"].(string), "Matched 2") {
		t.Fatal("Ambiguity not detected")
	}
	batch := cli(true, "run", `[{"op":"fill","target":"搜索","value":"梨"},{"op":"click","target":"role=button:查找"},{"op":"wait","text":"梨"}]`, "--tab", id, "--snapshot")
	if batch["completed"] != float64(4) {
		t.Fatal(batch)
	}
	cli(true, "press", "Tab", "css=#q", "--tab", id)
	shot := filepath.Join(home, "screen.png")
	cli(true, "screenshot", shot, "--tab", id)
	b, err := os.ReadFile(shot)
	if err != nil || !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Fatal("Invalid screenshot", err)
	}
	cli(true, "click", refs["Next"], "--wait", "Next page")
	if stale := cli(false, "click", refs["查找"]); !strings.Contains(stale["error"].(string), "Page changed") || stale["code"] != "STALE_REF" {
		t.Fatal("Stale ref not rejected", stale)
	}

	slowID := strconv.Itoa(int(cli(true, "open", site.URL+"/slow")["tab"].(float64)))
	cli(true, "wait", "加载成功", "--tab", slowID, "--timeout", "3000")

	t.Run("FilterAndPage", func(t *testing.T) {
		cli := testCLI(t, exe)
		first := cli(true, "snapshot", "--filter", "more", "--limit", "1", "--text")
		next := cli(true, "snapshot", "--filter", "More", "--offset", "1", "--limit", "1")
		if first["total"] != float64(2) || first["nextOffset"] != float64(1) || next["nextOffset"] != nil ||
			first["url"] != site.URL+"/items" || first["controls"].([]any)[0].(map[string]any)["ref"] == next["controls"].([]any)[0].(map[string]any)["ref"] {
			t.Fatal(first, next)
		}
		all := first["text"].(string)
		offset := len([]rune(strings.Split(all, "😀")[0]))
		part := cli(true, "text", "--offset", strconv.Itoa(offset), "--limit", "1")
		if part["text"] != "😀" || part["nextTextOffset"] != float64(offset+1) {
			t.Fatal(part)
		}
		part = cli(true, "text", "--target", "css=#unicode", "--offset", "2", "--limit", "2")
		if part["text"] != "🌐🍎" || part["textLength"] != float64(5) || part["nextTextOffset"] != float64(4) {
			t.Fatal(part)
		}
		last := cli(true, "text", "--target", "css=#unicode", "--offset", "4", "--limit", "1")
		if last["text"] != "文" || last["nextTextOffset"] != nil {
			t.Fatal(last)
		}
	})
	t.Run("FormControls", func(t *testing.T) {
		cli := testCLI(t, exe)
		cli(true, "select", "城市", "杭州", "--wait", "changed:hz")
		cli(true, "select", "城市", "beijing", "--wait", "changed:beijing")
		cli(false, "select", "城市", "禁用")
		cli(true, "fill", "留言", "新内容 🖊", "--wait", "新内容 🖊")
		if strings.Contains(cli(true, "text")["text"].(string), "原内容") {
			t.Error("contenteditable text was appended")
		}
		cli(true, "fill", "留言", "")
		if strings.Contains(cli(true, "text")["text"].(string), "新内容") {
			t.Error("contenteditable text was not cleared")
		}
	})
	t.Run("WaitForEnabled", func(t *testing.T) {
		cli := testCLI(t, exe)
		cli(false, "wait", "--target", "css=#late", "--timeout", "100")
		cli(true, "run", `[{"op":"click","target":"启用"},{"op":"wait","target":"role=button:继续","timeout":3000},{"op":"click","target":"继续"}]`, "--wait", "已处理")
		cli(true, "wait", "--target", "css=#late", "--timeout", "500")
	})
	t.Run("StopOnFailure", func(t *testing.T) {
		cli := testCLI(t, exe)
		failed := cli(false, "run", `[{"op":"fill","target":"搜索","value":"private-test-value"},{"op":"wait","text":"不存在的内容","timeout":120},{"op":"click","target":"最后一步"}]`)
		if failed["completed"] != float64(1) || failed["failedStep"] != float64(2) || failed["action"] != "wait" || strings.Contains(fmt.Sprint(failed), "private-test-value") {
			t.Fatal(failed)
		}
		cli(false, "run", `[{"op":"click","target":"最后一步"},{"op":"wait","text":"OK","timeoutMs":5}]`)
		if strings.Contains(cli(true, "text")["text"].(string), "不应执行") {
			t.Fatal("unexpected extra click")
		}
	})
	t.Run("OpenAndWait", func(t *testing.T) {
		cli := testCLI(t, exe)
		opened := cli(true, "open", site.URL+"/slow?private=omit", "--wait", "加载成功", "--snapshot")
		if opened["total"] != float64(1) || opened["url"] != site.URL+"/slow" {
			t.Fatal(opened)
		}
	})
	t.Run("NamedBackgroundTab", func(t *testing.T) {
		cli := testCLI(t, exe)
		opened := cli(true, "open", site.URL+"/controls?test=1", "--wait", "更多操作", "--snapshot")
		tab := strconv.Itoa(int(opened["tab"].(float64)))
		cli(true, "bind", "测试页", "--tab", tab)
		run := func(ok bool, args ...string) object {
			t.Helper()
			return cli(ok, append(args, "--tab", "测试页")...)
		}
		if targets := cli(true, "targets")["targets"].([]any); len(targets) != 1 || targets[0].(map[string]any)["tab"] != opened["tab"] {
			t.Fatal(targets)
		}
		run(false, "click", refs["查找"])
		for _, control := range opened["controls"].([]any) {
			entry := control.(map[string]any)
			if entry["name"] == "移除" {
				remove := entry["ref"].(string)
				run(true, "click", remove)
				run(true, "wait", "--target", remove, "--state", "detached", "--timeout", "800")
			}
		}
		cli(false, "text", "--tab", "missing")
		run(true, "wait", "--target", "禁用按钮", "--state", "visible")
		run(false, "wait", "--target", "禁用按钮", "--state", "enabled", "--timeout", "100")
		run(true, "wait", "--target", "css=#busy", "--state", "attached")
		run(true, "wait", "--target", "css=#hint", "--state", "hidden")
		run(true, "hover", "更多操作", "--wait", "提示")
		run(true, "focus", "testid=field", "--wait", "聚焦成功")
		run(true, "fill", "label=姓名", "初始值")
		run(true, "fill", "placeholder=请输入", "😀提交成功")
		run(false, "click", "text=重名")
		run(true, "run", `[{"op":"click","target":"text=提交"},{"op":"wait","url":"#done"},{"op":"wait","target":"css=#busy","state":"detached"}]`)
		run(true, "wait", "--url", site.URL+"/controls?test=1#done", "--exact")
		run(false, "wait", "--url", "#done", "--exact", "--timeout", "100")
		if got := run(true, "text", "--target", "css=#state", "--limit", "1"); got["text"] != "😀" || got["nextTextOffset"] != float64(1) {
			t.Fatal(got)
		}
		if got := run(true, "html", "--target", "css=#state"); got["html"] != `<p id="state">😀提交成功</p>` {
			t.Fatal(got)
		}
		if got := run(true, "html", "--limit", "6"); got["html"] != "<html>" || got["nextHtmlOffset"] != float64(6) {
			t.Fatal(got)
		}
		run(true, "click", "testid=shadow")
		if got := run(true, "text", "--target", "testid=shadow"); got["text"] != "123" {
			t.Fatal(got)
		}
		if got := run(true, "scroll", "150", "--x", "100", "--target", "css=#scroll"); got["scrollX"] != float64(100) || got["scrollY"] != float64(150) {
			t.Fatal(got)
		}
		run(true, "detach")
		run(true, "text")
		cli(true, "unbind", "测试页")
		run(false, "text")
		cli(true, "bind", "测试页", "--tab", tab)
		run(true, "close")
		if targets := cli(true, "targets")["targets"].([]any); len(targets) != 0 {
			t.Fatal("Binding survived closing a tab", targets)
		}
		cli(false, "text", "--tab", tab)
	})
	t.Run("Diagnostics", func(t *testing.T) {
		testDiagnostics(t, exe, site.URL, id)
	})
	t.Run("Scripts", func(t *testing.T) {
		testScripts(t, exe)
	})
	t.Run("Automation", func(t *testing.T) {
		testAutomation(t, exe, site.URL)
	})
	t.Run("PageTools", func(t *testing.T) {
		testPageTools(t, exe, site.URL)
	})
	t.Run("AssistedActions", func(t *testing.T) {
		testAssistedActions(t, exe, site.URL)
	})
	t.Run("Workspace", func(t *testing.T) {
		testWorkspace(t, exe, site.URL)
	})
	t.Run("DebuggerReuse", func(t *testing.T) {
		cli := testCLI(t, exe)
		state := func() map[string]any {
			t.Helper()
			return cli(true, "status")["debugger"].(map[string]any)
		}
		cli(true, "config", "--keep-alive", "0")
		cli(false, "watch", "start", "--tab", id)
		cli(false, "route", "set", site.URL, "--header", "X-Group: test", "--tab", id)
		if debug := state(); len(debug["attachedTabs"].([]any)) != 0 {
			t.Fatal("Changing to per-call mode did not release idle tabs", debug)
		}
		before := state()
		for range 2 {
			cli(true, "text", "--tab", id)
		}
		once := state()
		if len(once["attachedTabs"].([]any)) != 0 || once["attaches"].(float64) != before["attaches"].(float64)+2 {
			t.Fatal("Expected an attach for each call", before, once)
		}
		cli(true, "config", "--keep-alive", "always")
		cli(true, "snapshot", "--tab", id)
		cli(false, "click", "More", "--tab", id)
		cli(true, "text", "--tab", id)
		warm := state()
		if warm["attaches"].(float64) != once["attaches"].(float64)+1 || warm["reuses"].(float64) != once["reuses"].(float64)+2 {
			t.Fatalf("Expected reuse across commands and a locator error: %v -> %v", once, warm)
		}
		cli(true, "text", "--tab", slowID)
		cli(true, "detach", "--tab", id)
		if ids := state()["attachedTabs"].([]any); len(ids) != 1 || fmt.Sprint(int(ids[0].(float64))) != slowID {
			t.Fatal("detach affected the wrong tab", ids)
		}
		cli(true, "detach", "--all")
		if len(state()["attachedTabs"].([]any)) != 0 {
			t.Fatal("detach --all did not release all tabs")
		}
		cli(true, "config", "--keep-alive", "250ms")
		cli(true, "watch", "start", "--tab", id)
		timedOut := cli(false, "wait", "never-present", "--timeout", "500", "--tab", id)
		if !strings.Contains(timedOut["error"].(string), "Timed out") || len(state()["attachedTabs"].([]any)) != 1 {
			t.Fatal("Idle timeout affected an active command", timedOut)
		}
		for i := 0; len(state()["attachedTabs"].([]any)) != 0; i++ {
			if i >= 30 {
				t.Fatal("Idle tab never detached")
			}
			time.Sleep(50 * time.Millisecond)
		}
		if state := cli(true, "watch", "--tab", id); state["watching"] != false {
			t.Fatal("Watch survived debugger expiry", state)
		}
		cli(true, "config", "--keep-alive", "always")
		// window.close() is only allowed on a tab with no navigation history.
		fresh := cli(true, "open", site.URL+"/close", "--wait", "Welcome back")["tab"]
		cli(true, "click", "关闭测试页", "--tab", strconv.Itoa(int(fresh.(float64))))
		for i := 0; len(state()["attachedTabs"].([]any)) != 0; i++ {
			if i >= 60 {
				t.Fatal("Closed tab remained attached", state(), cli(true, "tabs"))
			}
			time.Sleep(50 * time.Millisecond)
		}
		for _, tab := range cli(true, "tabs")["tabs"].([]any) {
			if tab.(map[string]any)["id"] == fresh {
				t.Error("Test tab is still open")
			}
		}
	})
	t.Run("Session", func(t *testing.T) {
		cmd := exec.Command(exe, "session", "--tab", slowID)
		cmd.Stdin = strings.NewReader("[\"text\"]\n[\"click\",\"Missing\"]\n[\"snapshot\"]\n")
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
		if len(lines) != 3 || !bytes.Contains(lines[0], []byte("加载成功")) ||
			!bytes.Contains(lines[1], []byte(`"ok":false`)) || !bytes.Contains(lines[2], []byte("完成")) {
			t.Fatal(string(out))
		}
	})
	cli(true, "config", "--keep-alive", "always")
	cli(true, "bind", "temporary", "--tab", id)
	cli(true, "stop")
	cli(true, "start")
	awaitConnection()
	if len(cli(true, "targets")["targets"].([]any)) != 0 {
		t.Error("A stale name survived a new connection")
	}
	state := cli(true, "status")
	if state["keepAlive"] != "always" || len(state["debugger"].(map[string]any)["attachedTabs"].([]any)) != 0 {
		t.Fatal("Restart should preserve settings but release debugger connections", state)
	}
	cli(true, "wait", "Welcome back")
	if state := cli(true, "setup", "--reload"); state["connected"] != true || state["extensionVersion"] != remora.Version {
		t.Fatal("setup --reload did not reconnect", state)
	}
}
