# 页面自动化

## 动态列表与批量修改

1. 先确认范围和期望状态。用业务 ID、详情链接等稳定标识区分记录。必要时用只读 `eval` 从每个行容器同时取出标识和状态。禁止按下标拼接 DOM 列表和快照，它们的顺序、过滤条件和更新时间都可能不同。
2. 每次操作前重新定位这一条，检查它的当前状态。可以用 `remora snapshot --tab 123 --within "css=[data-id='42']" --compact` 核对控件。列表重排或虚拟滚动后，同一个位置甚至同一个节点都可能代表另一条记录。
3. 已达到目标就跳过。复选框和带 `aria-checked` 的开关用 `check` 或 `uncheck`，核对 `checked` 和 `changed`。普通切换按钮先检查选中状态，再点击一次，等待**同一条记录**变为目标状态。总数变化、节点消失和点击返回成功都不足以单独确认结果。
4. 先验证一条，再逐条处理。记录已确认、已跳过和待核实的 ID，按 ID 去重。状态回退、超时或标识不唯一时，暂停写入并只读核查。涉及持久化时还要确认保存结果。

例如取消记录 42 的选中状态。先核对实际页面的标识和属性，用旧状态限定点击目标，用新状态验证结果。

```bash
remora run --tab 123 - <<'JSON'
[
  {"op":"click","target":"css=[data-id='42'] button[aria-pressed='true']"},
  {"op":"wait","target":"css=[data-id='42'] button[aria-pressed='false']","state":"attached","timeout":5000}
]
JSON
```

列表懒加载时用 `remora scroll 500 --target 'css=.results' --tab 123` 滚动实际容器，等待新 ID 或明确的结束标记。限定翻页次数，连续无进展就停。检查加载状态、错误提示和空态。`readyState=complete`、当前渲染 0 条或滚动到底都可能只是暂时状态。无法确认覆盖范围时，报告已核实的部分。

## 选择执行方式

- 步骤已知、同一页内执行时用 `run`，最多 20 步，失败即停，已执行步骤不会回滚。`failedStep` 从 1 开始。`--results` 按顺序保留各步输出，默认只保留同类读取的最后一次结果。
- 每一步需要根据结果做决定时用单条命令，或保持 `remora session --tab 123 --auto-wait 2000` 运行。每行发送一个字符串数组，如 `["snapshot","--compact"]`，读到 JSON 结果再决定下一步。某行失败后会话仍会处理下一行。
- 等待元素用 `remora wait --target 'css=.loading' --state hidden --tab 123`，注意隐藏也包括不存在。等待复杂状态用 `remora wait --js 'window.app?.ready && !window.app.busy' --timeout 90000 --tab 123`。条件会反复求值，只传可信、无副作用的表达式。默认 10 秒，最长 120 秒，外层超时要更长。等待返回 `waitedMs`，需要读值时用 `eval` 查看 `value`。

## 表单、文件与页面切换

- `fill 'label=搜索' 自行车` 可按标签定位，日期时间用 HTML 格式。敏感输入避免写进命令行。`select 城市 杭州` 适用于原生下拉框，自定义菜单用 `hover` 或 `click` 展开再选择。`press Enter 搜索` 指向控件，`press Shift+Tab` 使用当前焦点。
- `remora frames --tab 123` 确认 `sameOrigin` 后，给相关命令加 `--frame ID`。需要核对结构时用 `html --target` 限定范围，避免返回整页表单数据。
- `upload 'css=#file' ./a.txt` 可能立即触发上传。`download /api/export ./report.csv` 发起同源 GET，保存到新文件。两者均需指定标签页，单独执行，不能放入 `run`。
- `open` 新建后台页。获准在原页导航时用 `goto URL`、`reload`、`back` 或 `forward`，先检查未保存内容和重复提交风险。`close` 要显式指定 `--tab`，仅关闭允许关闭的页面。

更多命令见 `remora help automation`。
