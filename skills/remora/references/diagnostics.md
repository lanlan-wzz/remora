# 网络、报错与性能

## 检查一次页面操作

1. 先用 `remora watch status --tab 123` 查看监听情况。如需新记录且尚未监听，用 `remora watch start --tab 123`，再执行已授权的操作。只记录开启之后的流量。避免为补日志重复提交。
2. 按时间、路径和方法核对目标请求，并结合页面结果判断。`remora wait --idle 500 --timeout 5000 --tab 123` 要求已开启监听，长连接或轮询页面优先等待业务状态。
3. 先看摘要，需要时再按请求 ID 取详情。`--body` 只读同源且已完成的文本响应，按需限制字节数。省略敏感内容。

```bash
remora network --failed --tab 123
remora network --method POST --status 500 --type Fetch --tab 123
remora errors --limit 10 --tab 123
remora network 12 --body --max-bytes 2048 --tab 123
```

`network` 查询已有记录。`request` 会用页面登录态另发一次同源请求，默认 GET，带 `--json` 默认 POST。仅在明确需要且已获授权时发起。页面自定义认证头可能缺失。写操作超时后先核查结果。

`remora perf --tab 123` 可直接读性能指标。结合 `initialVisibility` 和 `visibility` 看页面是否在后台，绘制数据可能缺失。

## SSE 流式响应

需要统计事件时，在触发请求前用 `remora watch start --sse --tab 123`，再用 `remora network --sse --filter /chat --tab 123`。核对 `state`、`sse.eventCounts`、`sse.done`、`sse.errors` 和 `sse.partial`。`pending` 或 `partial=true` 时只能报告阶段性结果。结束标记也要结合页面结果判断。

## 临时路由与清理

仅在用户授权切换测试服务分组时使用。先查 `remora route status --tab 123`，已有规则不要覆盖。每页一条，匹配主框架 fetch/XHR 的指定源、路径及子路径，读写请求都会受影响。仅传非敏感自定义头，禁止传入凭据。

```bash
remora route set https://api.example.com/chat --header 'X-Service-Group: staging' --ttl 10m --tab 123
remora route status --tab 123
```

核对 `hits` 和 `errors`。调试器释放、断连或主页面跨源会提前清除路由。监听记录也会在调试器释放时丢失。无论任务是否成功，先用 `remora route clear --tab 123` 清除自己设置的规则，再用 `remora watch stop --tab 123` 停止自己开启的监听。不要清空他人的记录。

更多命令见 `remora help diagnostics`。
