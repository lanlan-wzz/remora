package main

import (
	"bytes"
	"fmt"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func serveFrames(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	switch r.URL.Path {
	case "/frame-large":
		w.Header().Set("Content-Type", "application/octet-stream")
		chunk := make([]byte, 1<<20)
		for range 17 {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	case "/frame-main":
		fmt.Fprint(w, `<title>Remora frame test</title>
		<button onclick="this.textContent='错误页面'">提交</button>
		<div style="height:1400px"></div>
		<button disabled aria-label="标记" style="position:absolute;left:20px;top:1150px;width:120px;height:64px;background:#00ff00;border:0"></button>
		<iframe name="outer" style="margin:20px;width:550px;height:260px" src="/frame-outer"></iframe>
		<iframe name="duplicate" srcdoc="a"></iframe><iframe name="duplicate" srcdoc="b"></iframe>
		<iframe name="sandbox" sandbox srcdoc="different origin"></iframe>
		<p>主页面</p>`)
	case "/frame-outer":
		fmt.Fprint(w, `<div style="padding:18px;margin-top:800px">
		<iframe name="editor" style="border:5px solid blue;width:410px;height:160px" src="/frame-editor?private=hidden"></iframe>
		</div>`)
	case "/frame-editor":
		fmt.Fprint(w, `<title>内页</title><script>window.frameTest = 42</script>
		<label>姓名<input id="name"></label>
		<button onclick="document.querySelector('output').textContent=document.getElementById('name').value">提交</button>
		<output></output><p>编辑页面</p><a href="/frame-after">进入下一页</a>
		<input id="files" type="file" hidden multiple onchange="document.querySelector('#result').textContent=this.files.length+' files'">
		<input id="single" type="file" hidden><div id="result"></div>`)
	case "/frame-after":
		fmt.Fprint(w, `<p>框架已更新</p><button onclick="this.textContent='确认成功'">确认</button>`)
	}
}

func testPageTools(t *testing.T, exe, site string) {
	cli := testCLI(t, exe)
	opened := cli(true, "open", site+"/frame-main", "--wait", "主页面")
	id := strconv.Itoa(int(opened["tab"].(float64)))
	defer cli(true, "close", "--tab", id)
	page := func(ok bool, args ...string) object {
		t.Helper()
		return cli(ok, append(args, "--tab", id)...)
	}
	dir := t.TempDir()
	page(true, "eval", "window.scrollTo(0, 350)")
	for _, tc := range []struct {
		args []string
		x, y int
	}{
		{[]string{"--full-page"}, 80, 1182},
		{[]string{"--target", "标记"}, 60, 32},
	} {
		file := filepath.Join(dir, tc.args[0]+".png")
		page(true, append([]string{"screenshot", file}, tc.args...)...)
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		r, g, b, _ := img.At(tc.x, tc.y).RGBA()
		if r != 0 || g != 65535 || b != 0 || (tc.args[0] == "--target" && (img.Bounds().Dx() != 120 || img.Bounds().Dy() != 64)) {
			t.Fatal("Wrong PNG crop", tc.args, img.Bounds(), r, g, b)
		}
	}
	if got := page(true, "eval", "scrollY"); got["value"] != float64(350) {
		t.Fatal("Screenshot scrolled the page", got)
	}
	if got := page(false, "screenshot", filepath.Join(dir, "missing.png"), "--target", "css=button"); got["code"] != "AMBIGUOUS" {
		t.Fatal(got)
	}
	page(true, "eval", "window.scrollTo(0, 0)")

	// The next command must still work after a rejected or unresolved Promise.
	if got := page(true, "eval", "Promise.resolve({n: 42, name: document.title});"); got["value"].(map[string]any)["n"] != float64(42) {
		t.Fatal(got)
	}
	if got := page(true, "eval", "'中文😀'", "--max-bytes", "5"); got["truncated"] != true || got["preview"] != "\"中" {
		t.Fatal(got)
	}
	page(false, "eval", "Promise.reject(new Error('rejected'))")
	page(false, "eval", "new Promise(() => {})", "--timeout", "100")
	if got := page(true, "eval", "1+2"); got["value"] != float64(3) {
		t.Fatal(got)
	}

	page(true, "eval", "new Promise(resolve => setTimeout(() => { const until=performance.now()+90; while(performance.now()<until){} resolve() }, 0))")
	got := page(true, "perf")["metrics"].(map[string]any)
	if got["longTasks"] == float64(0) {
		t.Fatal("Missing buffered long task", got)
	}
	if got["ttfbMs"] == nil || got["nodes"] == nil || got["jsHeapUsedBytes"] == nil || got["resources"] == nil || got["visibility"] == nil {
		t.Error(got)
	}

	path := filepath.Join(t.TempDir(), "下载.bin")
	page(true, "download", "/api/result", path+".json")
	if b, err := os.ReadFile(path + ".json"); err != nil || string(b) != `{"signedIn":true}` {
		t.Fatal("Download did not use the browser's session", string(b), err)
	}
	page(true, "download", "/api/binary", path)
	page(false, "download", "/api/result", path)
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, []byte{0, 1}) {
		t.Fatal(b, err)
	}
	page(false, "download", "/api/fail", path+".failed")
	page(false, "download", "https://example.invalid/file", path+".failed")
	if result := page(false, "download", "/frame-large", path+".failed"); !strings.Contains(fmt.Sprint(result["error"]), "16 MiB") {
		t.Fatal(result)
	}
	if _, err := os.Stat(path + ".failed"); !os.IsNotExist(err) {
		t.Fatal("Failed download left a file", err)
	}
	frames := page(true, "frames")
	var editor string
	for _, f := range frames["frames"].([]any) {
		frame := f.(map[string]any)
		if frame["name"] == "editor" {
			editor = frame["id"].(string)
		}
	}
	if editor == "" || strings.Contains(fmt.Sprint(frames), "private=hidden") {
		t.Fatal(frames)
	}
	page(false, "snapshot", "--frame", "duplicate")
	page(false, "text", "--frame", "missing")
	page(false, "eval", "1", "--frame", "sandbox")
	page(true, "wait", "编辑页面", "--frame", editor, "--timeout", "1500")
	page(true, "wait", "--js", "window.frameTest === 42", "--frame", editor, "--timeout", "1500")
	if got := page(true, "eval", "window.frameTest", "--frame", "editor"); got["value"] != float64(42) {
		t.Fatal(got)
	}
	snap := page(true, "snapshot", "--frame", "editor", "--filter", "提交", "--context", "body", "--text")
	if snap["total"] != float64(1) || !strings.Contains(snap["text"].(string), "编辑页面") {
		t.Fatal(snap)
	}
	button := snap["controls"].([]any)[0].(map[string]any)["ref"].(string)
	if ctx := snap["controls"].([]any)[0].(map[string]any)["context"]; !strings.Contains(fmt.Sprint(ctx), "/frame-after") {
		t.Fatal("Wrong frame context", snap)
	}
	scoped := page(true, "snapshot", "--frame", "editor", "--within", "button")
	if scoped["total"] != float64(1) || scoped["controls"].([]any)[0].(map[string]any)["ref"] != button {
		t.Fatal("Wrong scoped frame control", scoped)
	}
	page(true, "fill", "姓名", "测试输入", "--frame", "editor")
	page(false, "click", button, "--frame", "outer")
	cli(true, "click", button, "--wait", "测试输入")
	cli(true, "screenshot", filepath.Join(t.TempDir(), "frame.png"), "--target", button)
	if hidden := page(false, "screenshot", filepath.Join(t.TempDir(), "hidden.png"), "--frame", "editor", "--target", "css=#files"); hidden["code"] != "HIDDEN" {
		t.Fatal(hidden)
	}
	if got := page(true, "text"); strings.Contains(got["text"].(string), "错误页面") {
		t.Fatal(got)
	}
	page(true, "watch", "start")
	page(true, "run", `[{"op":"fill","target":"css=#name","value":"新值"},{"op":"click","target":"提交"},{"op":"wait","text":"新值","timeout":1000}]`, "--frame", editor)
	page(true, "watch", "stop")
	file := filepath.Join(t.TempDir(), "样本.txt")
	if err := os.WriteFile(file, []byte("样本内容"), 0600); err != nil {
		t.Fatal(err)
	}
	page(false, "upload", "css=#single", file, file, "--frame", editor)
	page(false, "upload", "css=#name", file, "--frame", editor)
	result := page(true, "upload", "css=#files", file, file, "--frame", editor, "--wait", "2 files")
	if len(result["files"].([]any)) != 2 || strings.Contains(fmt.Sprint(result), filepath.Dir(file)) {
		t.Fatal(result)
	}
	if got := page(true, "eval", "document.querySelector('#files').files[0].text()", "--frame", editor); got["value"] != "样本内容" {
		t.Fatal(got)
	}
	page(true, "run", `[{"op":"click","target":"进入下一页"},{"op":"wait","text":"框架已更新","timeout":3000},{"op":"click","target":"确认"},{"op":"wait","text":"确认成功","timeout":1000}]`, "--frame", "editor")
	if got := page(false, "click", button); got["code"] != "STALE_REF" {
		t.Fatal("Ref survived frame navigation", got)
	}
	page(true, "eval", "document.querySelector('iframe').remove()")
	page(false, "click", button)
}

func TestFileLimits(t *testing.T) {
	dir := t.TempDir()
	if _, err := readUploads([]string{dir}); err == nil {
		t.Fatal("A directory was accepted as a file")
	}
	path := filepath.Join(dir, "large.bin")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, maxFileBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := readUploads([]string{path}); err == nil {
		t.Fatal("Oversized upload was accepted")
	}
	part := filepath.Join(dir, "partial")
	if _, err := saveBinary(object{"data": "YWJj!bad"}, part); err == nil {
		t.Fatal("Accepted invalid file bytes")
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatal("Partial file left behind", err)
	}
}
