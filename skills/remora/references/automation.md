# 页面自动化

## 动态列表与批量修改

### 先区分有数据、空列表和加载错误

首次加载、刷新或清空后，同时等候记录、空态或错误提示。把示例中的 `#feed`、`aria-busy` 和各分支选择器换成目标页实际标志。只等记录出现会让已清空的列表一直等到超时。

```bash
remora run --tab 123 --results - <<'JSON'
[
  {"op":"wait","js":"[...document.querySelectorAll('#feed:not([aria-busy=true]) :is(article[data-id], .empty, .error)')].some(el => el.checkVisibility({checkVisibilityCSS:true,checkOpacity:true}))"},
  {"op":"text","target":"css=#feed","limit":180}
]
JSON
```

`ok=true` 仅说明步骤完成。读 `results[1].text` 核对分支。报错或要求登录时停止写入。有记录则继续核对目标。只有加载结束、没有目标记录且出现明确空态（如「暂无数据」）才可判空。0 行、超时、滚动到底或提示「没有更多」都不足以判空。结果冲突或截断时，先局部复查。

### 定位与状态判断

```bash
remora snapshot --tab 123 --context article --shared-context --filter button --limit 8
```

- 将 `article` 换成实际行容器。首次辨认控件时可将 `--limit 8` 换成 `--limit 2 --attrs`，从 `row[3].attrs` 看属性。确认结构后省略 `--attrs`，仅在结构变化或定位失败时重新探查。
- 用 `contexts[row[3].ctx]` 找所属记录。`ctx` 从 0 开始，只在本次快照内有效，缺失时不能推断归属。按业务 ID 或唯一详情链接去重，不能按下标拼接 DOM 和快照。计数、作者和行号都可能重复。快照链接省略查询与片段，可能与原始 `href` 不同。
- 复选框和开关优先用 `check`、`uncheck`。其他切换按钮优先核对 `aria-pressed`、`data-state` 或明确的业务状态类。状态在子节点时可用 `:has(.state-off)`。必要时用只读 `eval` 比对一两条的状态字段，少读 HTML 和 SVG。颜色和图标仅作辅助，缺少可靠状态时先核实。

### 先验证一条，再小批量处理

下例取消记录 42 的选中状态。用当前 `refPrefix` 加节点编号替换示例引用。虚拟列表可能复用节点，用 `within` 限定具体记录，点击前和验证时都会检查。

```bash
remora run --tab 123 --results - <<'JSON'
[
  {"op":"click","target":"@123.abcdef0123.57","within":"[data-id='42']","verify":"[aria-pressed=false]","timeout":5000}
]
JSON
```

`verify` 在控件自身匹配 CSS。引用只跟踪原节点。若页面会替换节点，改用切换前后都唯一的 `css=[data-id='42'] button` 或 `testid=`，省略 `within`。遇到 `NOT_FOUND` 重新取快照，保留验证。结果在别处出现时，用单独的 `wait` 步骤。

### 中断后按记录恢复

- 提交前记下每步对应的 ID。对带 `verify` 的点击，按 `results` 核对，`verified=true` 且 `changed=true` 才计为本次更改，`changed=false` 单列为跳过。另行核实持久化结果。
- 例如 7 步中 `completed=6`、`failedStep=7` 且 `code=STALE_REF`，保留前 6 步结果。先只读核对第 7 条。若 `phase=verify`、`inputSent=true` 或断连，点击可能已生效，不能凭 `completed` 判断是否发送。结果不明时暂停写入。
- 重新取快照，按 ID 核对失败项和未执行项，只为仍需修改的记录重建带 `verify` 的步骤。不要重放整批或复用旧引用。
- 懒加载用 `remora scroll 500 --target 'css=.results' --tab 123`，向上用 `remora scroll --tab 123 -- -500`。边修改边翻页可能漏项，结束前从头复核。连续无进展就停止，报告已核实的范围。

## 选择执行方式

- 同一标签页串行操作，遇到 `TAB_BUSY` 等上一条完成。步骤已知用 `run --results`，最多 20 步，失败即停，不回滚。`failedStep` 从 1 开始。
- 需要逐步决策时用单条命令，或保持 `remora session --tab 123 --auto-wait 2000` 运行。每行发一个字符串数组，如 `["snapshot","--compact"]`，读结果再决定下一步。某行失败后会话仍会处理下一行。
- `wait --target … --state hidden` 包括元素不存在。`wait --js` 和批次中 `wait` 步骤的 `js` 字段会反复求值，只传可信、无副作用的表达式。默认 10 秒，最长 120 秒，外层超时要更长。等待返回 `waitedMs`，需要读值时用 `eval` 查看 `value`。

## 表单、文件与页面切换

- `fill 'label=搜索' 自行车` 可按标签定位，日期时间用 HTML 格式。敏感输入避免写进命令行。`select 城市 杭州` 适用于原生下拉框，自定义菜单用 `hover` 或 `click` 展开再选择。`press Enter 搜索` 指向控件，`press Shift+Tab` 使用当前焦点。
- `remora frames --tab 123` 确认 `sameOrigin` 后，给相关命令加 `--frame ID`。需要核对结构时用 `html --target` 限定范围，避免返回整页表单数据。
- `upload 'css=#file' ./a.txt` 可能立即触发上传。`download /api/export ./report.csv` 发起同源 GET，保存到新文件。两者均需指定标签页，单独执行，不能放入 `run`。
- `open` 新建后台页。获准在原页导航时用 `goto URL`、`reload`、`back` 或 `forward`，先检查未保存内容和重复提交风险。`close` 要显式指定 `--tab`，仅关闭允许关闭的页面。

更多命令见 `remora help automation`。
