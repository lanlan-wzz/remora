package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const workspacePage = `<!doctype html><title>Remora workspace</title>
<h1>表单测试</h1>
<button>保存</button><div role="dialog" aria-label="编辑">
<input type="checkbox" aria-label="选中" onchange="toggles++">
<button onclick="this.textContent='已保存'">保存</button>
<div role="menuitemcheckbox" aria-checked="false" onclick="this.setAttribute('aria-checked','true')">菜单多选</div>
<div role="menuitemradio" aria-checked="true">菜单单选</div></div>
<button role="switch" aria-checked="false" onclick="this.ariaChecked=String(this.ariaChecked!=='true');toggles++">开关</button>
<label>城市<select id="city"><option>北京</option><option>成都</option></select></label>
<input type="number" id="amount"><input type="date" id="day">
<input type="time" id="hour"><input type="datetime-local" id="stamp">
<input id="keys" value="demo">
<button onclick="setTimeout(()=>late.innerHTML='<input type=file id=file hidden>',350)">准备上传</button>
<div id="late"></div><section id="host"><span>插槽</span></section>
<p style="width:160px"><a href="#link" onclick="this.textContent='链接成功'">短<br>跨行链接示例</a></p>
<script>
let toggles=0, updates=0, events=[]
for(const el of [amount,day,hour,stamp]) el.onchange=()=>updates++
keys.onkeydown=e=>events.push([e.key,e.shiftKey,e.ctrlKey,e.metaKey])
host.attachShadow({mode:'open'}).innerHTML='<button id="slotted" onclick="this.textContent=123"><slot></slot></button>'
</script>`

func testWorkspace(t *testing.T, exe, site string) {
	cli := testCLI(t, exe)
	opened := cli(true, "open", site+"/workspace", "--timeout", "3000", "--wait", "表单测试")
	id := strconv.Itoa(int(opened["tab"].(float64)))
	defer cli(true, "close", "--tab", id)
	cli(true, "bind", "work", "--tab", id)
	run := func(ok bool, args ...string) object {
		t.Helper()
		return cli(ok, append([]string{"--tab", "work"}, args...)...)
	}
	run(true, "watch", "start")
	tab := cli(true, "tabs", "--filter", "/workspace")["tabs"].([]any)[0].(map[string]any)
	if fmt.Sprint(tab["names"]) != "[work]" || tab["attached"] != true || tab["watching"] != true {
		t.Fatal(tab)
	}
	run(true, "watch", "stop")
	shadow := run(true, "snapshot", "--within", "#host")
	if shadow["total"] != float64(1) || shadow["controls"].([]any)[0].(map[string]any)["name"] != "插槽" {
		t.Fatal(shadow)
	}
	snap := run(true, "snapshot", "--within", "css=[role=dialog]", "--compact")
	if snap["total"] != float64(4) || !strings.Contains(fmt.Sprint(snap), "menuitemradio") || !strings.Contains(fmt.Sprint(snap), "menuitemcheckbox") {
		t.Fatal(snap)
	}
	save := run(true, "snapshot", "--within", "[role=dialog]", "--filter", "保存")
	if save["total"] != float64(1) {
		t.Fatal(save)
	}
	// Adding hidden descendants switches to the full tree without changing the visible controls.
	run(true, "eval", `late.innerHTML = '<div><div><button>嵌套</button></div></div><select><option>城市一</option></select><button disabled>末尾</button>'`)
	small := run(true, "snapshot", "--within", "#late", "--compact")
	run(true, "eval", `late.insertAdjacentHTML('beforeend','<button hidden>不可见</button>'.repeat(70))`)
	large := run(true, "snapshot", "--within", "#late", "--compact")
	if small["total"] != float64(4) || fmt.Sprint(large["controls"]) != fmt.Sprint(small["controls"]) || large["refPrefix"] != small["refPrefix"] {
		t.Fatal(small, large)
	}
	run(true, "eval", `late.replaceChildren()`)
	run(true, "click", save["controls"].([]any)[0].(map[string]any)["ref"].(string), "--wait", "已保存")
	run(false, "snapshot", "--within", "button")
	run(false, "snapshot", "--within", "#missing")
	if got := run(true, "snapshot", "--within", "css=[role=dialog]", "--text"); !strings.Contains(got["text"].(string), "菜单单选") || strings.Contains(got["text"].(string), "表单测试") {
		t.Fatal(got)
	}
	for _, target := range []string{"选中", "开关"} {
		for _, op := range []string{"check", "uncheck"} {
			for _, changed := range []bool{true, false} {
				result := run(true, op, target, "--auto-wait", "1500")
				if result["checked"] != (op == "check") || result["changed"] != changed {
					t.Fatal(result)
				}
			}
		}
	}
	run(false, "check", "保存")
	run(true, "check", "菜单多选")
	run(true, "select", "label=城市", "成都")
	for target, value := range map[string]string{"amount": "-2.5", "day": "2026-10-01", "hour": "09:30", "stamp": "2026-10-01T09:30"} {
		run(true, "fill", "--", "css=#"+target, value)
	}
	run(false, "fill", "css=#day", "2026-02-30")
	values := run(true, "eval", "[amount.value,day.value,hour.value,stamp.value,toggles,updates,city.value].join('|')")
	if values["value"] != "-2.5|2026-10-01|09:30|2026-10-01T09:30|4|4|成都" {
		t.Fatal(values)
	}
	for _, key := range []string{"Shift+Tab", "Control+Enter", "Meta+Enter", "PageDown", "PageUp", "Control+a"} {
		run(true, "press", key, "css=#keys")
	}
	if got := run(true, "eval", "events.map(([k,s,c,m])=>k+Number(s)+Number(c)+Number(m)).join(',')"); got["value"] != "Tab100,Enter010,Enter001,PageDown000,PageUp000,a010" {
		t.Fatal(got)
	}
	if got := run(true, "eval", "keys.selectionEnd-keys.selectionStart"); got["value"] != float64(4) {
		t.Fatal("Control+a did not select all", got)
	}
	run(true, "click", "css=#slotted")
	if got := run(true, "text", "--target", "css=#slotted"); got["text"] != "123" {
		t.Fatal(got)
	}
	run(true, "click", "css=a", "--wait", "链接成功")
	file := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	run(true, "click", "准备上传")
	run(true, "upload", "css=#file", file, "--auto-wait", "3000")
	got := run(true, "run", `[{"op":"snapshot","compact":true},{"op":"snapshot","within":"[role=dialog]"}]`)
	if got["refPrefix"] != nil || got["total"] != float64(4) {
		t.Fatal(got)
	}
	out := run(true, "run", `[{"op":"text","target":"css=h1"},{"op":"text","target":"css=a"}]`, "--results")
	rows := out["results"].([]any)
	if rows[0].(map[string]any)["text"] != "表单测试" || rows[1].(map[string]any)["text"] != "链接成功" {
		t.Fatal(out)
	}
	next := run(true, "goto", site+"/next?q=private", "--wait", "Next page", "--compact")
	if next["tab"] != opened["tab"] || next["url"] != site+"/next" || next["refPrefix"] == nil {
		t.Fatal(next)
	}
	run(true, "back", "--wait", "表单测试", "--timeout", "4000")
	run(true, "forward", "--wait", "Next page", "--timeout", "4000")
	run(true, "reload", "--wait", "Next page", "--timeout", "4000")
	run(false, "forward")
	if got := run(false, "goto", site+"/slow", "--timeout", "75"); got["code"] != "WAIT_TIMEOUT" {
		t.Fatal(got)
	}
	run(true, "wait", "加载成功", "--timeout", "3000")
	if got := cli(true, "config", "--auto-wait", "180"); got["autoWait"] != float64(180) {
		t.Fatal(got)
	}
	defer cli(true, "config", "--auto-wait", "0")
	if got := run(false, "click", "missing"); got["waitedMs"] == nil {
		t.Fatal(got)
	}
	if got := run(false, "click", "missing", "--auto-wait", "0"); got["waitedMs"] != nil {
		t.Fatal(got)
	}
}
