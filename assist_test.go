package main

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const assistPage = `<!doctype html><title>Remora Assist</title>
<button onclick="start()">开始</button>
<select id="choice" aria-label="城市" disabled onchange="changes++;setTimeout(()=>mask.remove(),150)">
  <option>北京</option><option>杭州</option>
</select>
<span style="position:relative;display:inline-block">
  <button id="send" onclick="clicks++;setTimeout(()=>finish.hidden=false,150)">提交查询</button>
  <i id="mask" style="position:absolute;inset:0"></i>
</span>
<button id="finish" hidden onclick="this.textContent='已完成'">查看结果</button>
<button onclick="this.remove()">重名</button><button>重名</button>
<input type="checkbox" checked aria-label="勾选">
<script>
let inputs=0, changes=0, clicks=0
function start(){
  setTimeout(()=>{
    const field = document.createElement('input')
    field.id = 'query'
    field.oninput = () => { inputs++;setTimeout(()=>choice.disabled=false,150) }
    document.body.append(field)
  },150)
}
</script>`

func testAssistedActions(t *testing.T, exe, site string) {
	cli := testCLI(t, exe)
	opened := cli(true, "open", site+"/assist?private-query=yes#private-hash", "--wait", "开始", "--compact")
	id := strconv.Itoa(int(opened["tab"].(float64)))
	defer cli(true, "close", "--tab", id)
	run := func(ok bool, args ...string) object {
		t.Helper()
		return cli(ok, append(args, "--tab", id)...)
	}
	for _, filter := range []string{"ORA ASSIST", "/assist", "private-query", "private-hash"} {
		tabs := cli(true, "tabs", "--filter", filter)["tabs"].([]any)
		if strings.HasPrefix(filter, "private-") {
			if len(tabs) != 0 {
				t.Fatal("Filter searched a hidden part of the URL", tabs)
			}
		} else if len(tabs) != 1 || tabs[0].(map[string]any)["id"] != opened["tab"] {
			t.Fatal(filter, tabs)
		}
	}
	full := run(true, "snapshot")
	rows := opened["controls"].([]any)
	if len(rows) < 6 || len(rows) != len(full["controls"].([]any)) {
		t.Fatal(opened, full)
	}
	for i, entry := range rows {
		row := entry.([]any)
		el := map[string]any{"ref": fmt.Sprint(opened["refPrefix"], row[0]), "role": row[1], "name": row[2]}
		if len(row) == 4 {
			for k, v := range row[3].(map[string]any) {
				el[k] = v
			}
		}
		if !reflect.DeepEqual(el, full["controls"].([]any)[i]) {
			t.Fatal("Compact control lost data", el, full["controls"].([]any)[i])
		}
	}
	page := run(true, "snapshot", "--compact", "--text", "--filter", "重名", "--limit", "1")
	if page["total"] != float64(2) || page["nextOffset"] != float64(1) || page["completed"] != float64(2) ||
		!strings.Contains(page["text"].(string), "开始") {
		t.Fatal(page)
	}
	for target, code := range map[string]string{
		"css=#choice": "DISABLED", "css=#finish": "HIDDEN", "提交查询": "COVERED",
		"css=[": "INVALID_SELECTOR", "css=": "INVALID_SELECTOR", "css=.missing": "NOT_FOUND",
		"text=   ": "INVALID_SELECTOR",
	} {
		got := run(false, "click", target, "--auto-wait", "110")
		if got["code"] != code || got["completed"] != float64(0) || got["hint"] == nil ||
			(code != "INVALID_SELECTOR" && got["waitedMs"] == nil) || (code == "COVERED" && got["blocker"] != "i") {
			t.Fatal(target, got)
		}
	}
	missing := run(false, "fill", "查询", "test-private-value")
	if missing["code"] != "NOT_FOUND" || missing["matches"] != float64(0) || strings.Contains(fmt.Sprint(missing), "test-private-value") ||
		missing["candidates"].([]any)[0].(map[string]any)["name"] != "提交查询" {
		t.Fatal(missing)
	}
	duplicate := run(false, "click", "重名", "--auto-wait", "3000")
	if duplicate["code"] != "AMBIGUOUS" || duplicate["matches"] != float64(2) || len(duplicate["candidates"].([]any)) != 2 {
		t.Fatal(duplicate)
	}
	ref := duplicate["candidates"].([]any)[0].(map[string]any)["ref"].(string)
	run(true, "click", ref)
	if stale := run(false, "click", ref, "--auto-wait", "3000"); stale["code"] != "STALE_REF" {
		t.Fatal(stale)
	}
	missingRef := opened["refPrefix"].(string) + "99999999"
	if stale := run(false, "click", missingRef); stale["code"] != "STALE_REF" {
		t.Fatal(stale)
	}
	run(true, "wait", "--target", missingRef, "--state", "detached", "--timeout", "500")
	batch := run(true, "run", `[
		{"op":"click","target":"开始"},
		{"op":"fill","target":"css=#query","value":"测试"},
		{"op":"select","target":"城市","value":"杭州"},
		{"op":"click","target":"提交查询"},
		{"op":"click","target":"查看结果"},
		{"op":"snapshot","filter":"已完成"}
	]`, "--auto-wait", "4000", "--compact")
	if batch["completed"] != float64(6) || batch["refPrefix"] == nil || batch["total"] != float64(1) {
		t.Fatal(batch)
	}
	failed := run(false, "run", `[{"op":"click","target":"提交查询"},{"op":"wait","text":"不存在","timeout":120},{"op":"click","target":"提交查询"}]`,
		"--auto-wait", "3000")
	if failed["completed"] != float64(1) || failed["failedStep"] != float64(2) || failed["code"] != "WAIT_TIMEOUT" || failed["hint"] == nil {
		t.Fatal(failed)
	}
	counts := run(true, "eval", "[inputs,changes,clicks].join(',')")
	if counts["value"] != "1,1,2" {
		t.Fatal("An action was skipped or replayed", counts)
	}
}
