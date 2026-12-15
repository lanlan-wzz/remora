package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func testScripts(t *testing.T, exe string) {
	const current = "window.version = '新版本';"
	old := "//旧版本😀\n" + strings.Repeat(" ", 20000) + "window.version = 'v1.*旧版'; window.label = 'v1.*旧版';"
	var requests atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		switch r.URL.Path {
		case "/app.js":
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			if requests.Add(1) == 1 {
				fmt.Fprint(w, old)
			} else {
				fmt.Fprint(w, current)
			}
		case "/":
			fmt.Fprint(w, `<title>Scripts</title><script src="/app.js?private=secret"></script>
				<script>window.inlineText = "inline-marker"</script>
				<iframe src="/child"></iframe><p>Ready</p>`)
		case "/child":
			fmt.Fprint(w, `<script>window.child = "child-marker"</script>`)
		case "/lazy.js":
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			fmt.Fprint(w, `export const label = "异步模块";`)
		case "/many":
			for i := 0; i < 17; i++ {
				fmt.Fprintf(w, `<script>window.part%d = () => "batch-match-%d"</script>`, i, i)
			}
			fmt.Fprint(w, "<p>Ready</p>")
		}
	}))
	defer site.Close()
	cli := testCLI(t, exe)
	tab := fmt.Sprintf("%.0f", cli(true, "open", site.URL+"/?private=secret", "--wait", "Ready")["tab"])
	defer cli(true, "close", "--tab", tab)
	page := func(ok bool, args ...string) object {
		t.Helper()
		return cli(ok, append(args, "--tab", tab)...)
	}
	scripts := page(true, "scripts", "--filter", "APP.JS")
	if scripts["total"] != float64(1) || strings.Contains(fmt.Sprint(scripts), "secret") {
		t.Fatal(scripts)
	}
	first := scripts["scripts"].([]any)[0].(map[string]any)
	id := first["id"].(string)
	if first["url"] != site.URL+"/app.js" || first["hash"] == "" || first["hash"] == nil {
		t.Fatal(first)
	}
	if got := page(true, "scripts", "--limit", "1"); got["total"] != float64(2) || got["nextOffset"] != float64(1) {
		t.Fatal(got)
	}
	if got := page(true, "scripts", "--offset", "1"); len(got["scripts"].([]any)) != 1 || got["nextOffset"] != nil {
		t.Fatal(got)
	}
	page(true, "detach")
	page(true, "watch", "start")
	found := page(true, "search", "v1.*旧版", "--filter", "app.js")
	matches := found["matches"].([]any)
	if len(matches) != 2 || found["truncated"] != false || found["scanned"] != float64(1) {
		t.Fatal(found)
	}
	m := matches[0].(map[string]any)
	if m["id"] != id || m["line"] != float64(2) || m["column"].(float64) < 20000 ||
		len(m["snippet"].(string)) > 400 || !strings.Contains(m["snippet"].(string), "v1.*旧版") {
		t.Fatal(m)
	}
	if got := page(true, "search", "v1.*旧版", "--limit", "1"); got["truncated"] != true || len(got["matches"].([]any)) != 1 {
		t.Fatal(got)
	}
	if got := page(true, "search", "inline-marker"); len(got["matches"].([]any)) != 1 {
		t.Fatal(got)
	}
	for _, q := range []string{"child-marker", "secret", "V1.*旧版", "新版本"} {
		if got := page(true, "search", q); len(got["matches"].([]any)) != 0 {
			t.Fatal(got)
		}
	}
	preview := page(true, "source", id, "--max-bytes", "6")
	if preview["source"] != "//旧" || preview["truncated"] != true || preview["sha256"] != fmt.Sprintf("%x", sha256.Sum256([]byte(old))) {
		t.Fatal(preview)
	}
	file := filepath.Join(t.TempDir(), "app.js")
	if got := page(true, "source", id, "--output", file); got["bytes"] != float64(len(old)) || got["source"] != nil || got["data"] != nil {
		t.Fatal(got)
	}
	page(false, "source", id, "--output", file)
	if b, err := os.ReadFile(file); err != nil || string(b) != old {
		t.Fatal("Incorrect exported source", err)
	}
	if got := page(true, "source", id, "--compare", file); got["same"] != true || got["source"] != nil {
		t.Fatal(got)
	}
	if err := os.WriteFile(file, []byte(current), 0600); err != nil {
		t.Fatal(err)
	}
	if got := page(true, "source", id, "--compare", file); got["same"] != false || requests.Load() != 1 {
		t.Fatal("Inspecting JavaScript fetched a new copy", got, requests.Load())
	}
	if got := page(false, "source", "99999999"); got["code"] != "SCRIPT_NOT_FOUND" {
		t.Fatal(got)
	}
	if got := page(true, "search", "异步模块"); len(got["matches"].([]any)) != 0 {
		t.Fatal("Unexpected lazy module before import", got)
	}
	page(true, "eval", "import('/lazy.js').then(m=>m.label)")
	if got := page(true, "search", "异步模块", "--filter", "lazy.js"); len(got["matches"].([]any)) != 1 {
		t.Fatal("Missing lazy module after import", got)
	}
	if got := page(true, "watch"); got["watching"] != true {
		t.Fatal("Script inspection stopped network watch")
	}
	page(true, "reload", "--wait", "Ready")
	next := page(true, "scripts", "--filter", "app.js")["scripts"].([]any)[0].(map[string]any)
	if got := page(true, "source", next["id"].(string), "--compare", file); got["same"] != true || first["hash"] == next["hash"] || requests.Load() != 2 {
		t.Fatal("Reload did not switch to the new script", got, requests.Load())
	}
	page(true, "watch", "stop")
	page(true, "goto", site.URL+"/many", "--wait", "Ready")
	all := page(true, "scripts")["scripts"].([]any)
	result := page(true, "search", "batch-match-")
	hits := result["matches"].([]any)
	if len(all) != 17 || len(hits) != len(all) || result["scanned"] != float64(17) || result["truncated"] != false {
		t.Fatal(result)
	}
	for i, hit := range hits {
		if hit.(map[string]any)["id"] != all[i].(map[string]any)["id"] {
			t.Fatal("Search changed script order", all, hits)
		}
	}
	short := page(true, "search", "batch-match-", "--limit", "9")
	if short["truncated"] != true || len(short["matches"].([]any)) != 9 {
		t.Fatal(short)
	}
}
