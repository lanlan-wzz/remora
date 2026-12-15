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

	t.Run("ListControls", func(t *testing.T) {
		run(true, "eval", `(() => {
		  const list = document.createElement('section')
		  list.id = 'records'
		  list.innerHTML = '<article data-id="42"><a href="/item/42?private-query#private-hash">甲</a><input value="secret"><button aria-pressed="true">18</button></article>' +
		    '<article data-id="99"><span>乙</span><button aria-pressed="false">18</button></article>'
		  document.body.append(list)
		  window.clicked = []
		  list.onclick = e => {
		    const row = e.target.closest('article')
		    clicked.push(row.dataset.id)
		    if (row.dataset.id !== '42') return
		    list.append(row)
		    setTimeout(() => {
		      const next = row.cloneNode(true)
		      next.querySelector('button').setAttribute('aria-pressed','false')
		      next.querySelector('button').textContent = '17'
		      row.replaceWith(next)
		    }, 220)
		  }
		})()`)
		page := run(true, "snapshot", "--within", "#records", "--context", "article", "--filter", "18", "--limit", "1")
		row := page["controls"].([]any)[0].(map[string]any)["context"].(map[string]any)
		if page["total"] != float64(2) || page["nextOffset"] != float64(1) || row["data-id"] != "42" ||
			!strings.Contains(row["text"].(string), "甲") || row["links"].([]any)[0] != site+"/item/42" ||
			strings.Contains(fmt.Sprint(page), "secret") || strings.Contains(fmt.Sprint(page), "private-") {
			t.Fatal(page)
		}
		next := run(true, "run", `[{"op":"snapshot","context":"article","filter":"18","offset":1,"compact":true}]`)
		meta := next["controls"].([]any)[0].([]any)[3].(map[string]any)
		if meta["context"].(map[string]any)["data-id"] != "99" || meta["pressed"] == nil {
			t.Fatal(next)
		}
		scoped := run(true, "snapshot", "--within", "#records", "--context", "body", "--filter", "18")
		if scoped["controls"].([]any)[0].(map[string]any)["context"] != nil {
			t.Fatal("Context escaped --within", scoped)
		}
		if got := run(false, "snapshot", "--context", "["); got["code"] != "INVALID_SELECTOR" {
			t.Fatal(got)
		}
		if got := run(false, "run", `[{"op":"click","target":"css=article button","verify":"[aria-pressed=false]"}]`); got["code"] != "AMBIGUOUS" {
			t.Fatal(got)
		}
		if got := run(false, "run", `[{"op":"click","target":"css=[data-id='42'] button","verify":"["}]`); got["code"] != "INVALID_SELECTOR" {
			t.Fatal(got)
		}
		verified := run(true, "run", "--results", `[
			{"op":"click","target":"css=[data-id='42'] button","verify":"[aria-pressed=false]","timeout":3000},
			{"op":"click","target":"css=[data-id='99'] button","verify":"[aria-pressed=false]"},
			{"op":"click","target":"css=[data-id='42'] button","verify":"[aria-pressed=false]"}
		]`)
		for i, result := range verified["results"].([]any) {
			step := result.(map[string]any)
			if step["verified"] != true || step["changed"] != (i == 0) {
				t.Fatal(verified)
			}
		}
		plain := run(true, "run", `[
			{"op":"click","target":"css=[data-id='42'] button","verify":"[aria-pressed=false]"},
			{"op":"click","target":"css=#finish"}
		]`)
		if plain["verified"] != nil || plain["changed"] != nil {
			t.Fatal("Plain click inherited verification", plain)
		}
		failed := run(false, "run", "--results", "--auto-wait", "1000", `[
			{"op":"click","target":"css=[data-id='42'] button","verify":"[aria-pressed=false]"},
			{"op":"click","target":"css=[data-id='99'] button","verify":"[aria-pressed=true]","timeout":250},
			{"op":"click","target":"css=[data-id='42'] button"}
		]`)
		if failed["phase"] != "verify" || failed["inputSent"] != true || failed["code"] != "WAIT_TIMEOUT" ||
			failed["completed"] != float64(1) || failed["failedStep"] != float64(2) || len(failed["results"].([]any)) != 1 {
			t.Fatal(failed)
		}
		if got := run(true, "eval", "clicked.join(',')"); got["value"] != "42,99" {
			t.Fatal("Unexpected clicks after reordering, verification or timeout", got)
		}
	})

	t.Run("SharedContextAndVerifiedRefs", func(t *testing.T) {
		run(true, "eval", `(() => {
		  const list = document.createElement('section')
		  list.id = 'toggles'
		  list.innerHTML = [7,8,9].map(id => '<article data-id="'+id+'"><a href="/detail/'+id+'?private=yes#private">详情</a>' +
		    '<button class="vote" title="切换" aria-pressed="true" data-testid="star-'+id+'" value="secret" data-token="secret">18</button></article>').join('') +
		    '<button>外部</button>'
		  document.body.append(list)
		  window.votes = []
		  list.onclick = e => {
		    const button = e.target
		    const row = button.closest('article')
		    votes.push(row.dataset.id)
		    if (row.dataset.id === '7') setTimeout(() => button.setAttribute('aria-pressed','false'), 200)
		    if (row.dataset.id === '8') button.outerHTML = '<button aria-pressed="false">18</button>'
		    if (row.dataset.id === '9') { row.dataset.id = '10'; button.setAttribute('aria-pressed','false') }
		  }
		})()`)
		snap := run(true, "snapshot", "--within", "#toggles", "--context", "article", "--shared-context", "--attrs")
		contexts, controls := snap["contexts"].([]any), snap["controls"].([]any)
		if len(contexts) != 3 || len(controls) != 7 ||
			strings.Contains(fmt.Sprint(snap), "secret") || strings.Contains(fmt.Sprint(snap), "private") {
			t.Fatal(snap)
		}
		refs := map[string]string{}
		for _, entry := range controls {
			row := entry.([]any)
			if row[2] == "外部" {
				if len(row) != 3 {
					t.Fatal("Unrelated control received context", row)
				}
				continue
			}
			meta := row[3].(map[string]any)
			context := contexts[int(meta["ctx"].(float64))].(map[string]any)
			record := context["data-id"].(string)
			if meta["context"] != nil || context["links"].([]any)[0] != site+"/detail/"+record {
				t.Fatal(snap)
			}
			if row[2] == "18" {
				attrs := map[string]any{"class": "vote", "title": "切换", "aria-pressed": "true", "data-testid": "star-" + record}
				if !reflect.DeepEqual(meta["attrs"], attrs) {
					t.Fatal(meta)
				}
				refs[record] = fmt.Sprint(snap["refPrefix"], row[0])
			}
		}
		plain := run(true, "snapshot", "--within", "#toggles", "--filter", "18", "--attrs")
		if plain["controls"].([]any)[0].(map[string]any)["attrs"] == nil || plain["contexts"] != nil {
			t.Fatal(plain)
		}
		last := run(true, "run", `[{"op":"snapshot","within":"#toggles","context":"article","sharedContext":true,"attrs":true},{"op":"snapshot","within":"#toggles"}]`)
		if last["contexts"] != nil || last["refPrefix"] != nil || strings.Contains(fmt.Sprint(last), "attrs") {
			t.Fatal(last)
		}
		if got := run(false, "run", `[{"op":"click","target":"css=.missing","verify":".off"}]`); got["code"] != "NOT_FOUND" || !strings.Contains(fmt.Sprint(got["hint"]), "keep verify") {
			t.Fatal(got)
		}
		same := fmt.Sprintf(`[{"op":"click","target":"%s","verify":"[aria-pressed=false]"}]`, refs["7"])
		for _, changed := range []bool{true, false} {
			if result := run(true, "run", same); result["verified"] != true || result["changed"] != changed {
				t.Fatal(result)
			}
		}
		// Neither a replacement in the same row nor a recycled node in a different row is a match.
		for _, record := range []string{"8", "9"} {
			steps := fmt.Sprintf(`[{"op":"click","target":"%s","within":"[data-id='%s']","verify":"[aria-pressed=false]","timeout":1000},{"op":"click","target":"%s"}]`, refs[record], record, refs["7"])
			got := run(false, "run", steps)
			if got["code"] != "STALE_REF" || got["inputSent"] != true || got["phase"] != "verify" || got["failedStep"] != float64(1) {
				t.Fatal(got)
			}
			if again := run(false, "run", steps); again["code"] != "STALE_REF" || again["inputSent"] != nil {
				t.Fatal(again)
			}
		}
		if got := run(true, "eval", "votes.join(',')"); got["value"] != "7,8,9" {
			t.Fatal("Stale ref was replayed or redirected", got)
		}
	})
}
