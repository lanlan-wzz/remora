<img src="skills/remora/assets/remora.svg" width="88" height="88" alt="Remora">

# Remora · 䲟鱼

**Let AI drive the Chrome you already use.**

让 AI 从终端操作你日常使用的 Chrome，沿用已有登录态，按需挂接，随时脱离。Remora 可以直接使用已打开的标签页和未提交的表单，无需复制用户配置、导出 Cookie 或开启远程调试端口。

CLI 和常驻服务由同一个 Go 可执行文件提供。Chrome 扩展与服务保持 WebSocket 连接，按需挂接目标标签页的调试器。不同命令可以复用同一页的调试连接。运行时无需 Node.js、MCP 或其他桥接服务。

## 首次使用

### 安装

**方式一：一键安装或从 Release 下载（推荐）**

Linux / macOS / WSL：

```bash
curl -fsSL https://raw.githubusercontent.com/lanlan-wzz/remora/main/install.sh | sh
```

Windows PowerShell：

```powershell
irm https://raw.githubusercontent.com/lanlan-wzz/remora/main/install.ps1 | iex
```

也可直接从 [GitHub Releases](https://github.com/lanlan-wzz/remora/releases) 下载对应平台的压缩包（含 `checksums.txt` 校验文件）。预编译二进制暂未签名，macOS Gatekeeper 或 Windows SmartScreen 首次拦截时，按系统提示放行即可。

**方式二：通过 `go install` 安装**（需 Go 1.23 或更新版本）

```bash
go install github.com/lanlan-wzz/remora@latest
```

**方式三：从源码构建**

```bash
go build -o bin/remora .
install -m 755 bin/remora ~/.local/bin/remora
```

### 初始化与连接 Chrome

安装可执行文件后运行：

```bash
remora setup
```

1. 在日常使用的 Chrome 配置中打开 `chrome://extensions`，启用开发者模式。
2. 点击「加载已解压的扩展程序」，选择 `setup` 输出的 `extension` 目录。Windows Chrome 配合 WSL 时可将输出中的 `windowsPath` 粘贴进文件夹选择框。执行 `remora setup | jq -r .windowsPath` 可直接获得未转义的路径。
3. 在扩展菜单里点击一次 Remora，图标出现 `ON` 后运行 `remora status`。`connected: true` 表示连接已建立。再次点击图标可暂停访问。

请加载生成的目录，默认位于 `~/.remora/extension`。仓库中的 `extension/` 为源文件，缺少本机配对配置。服务重启可运行 `remora start`。运行 `remora stop` 可关闭本机服务。

更新 CLI 二进制后（例如重新执行一键安装或 `go install`），运行一次 `remora setup --reload`。Windows 原生侧升级前如后台服务正在运行，请先执行 `remora stop`。它会更新扩展文件，按需重启版本不同的本机服务，等待扩展连接并重载。重载会清空名称绑定、调试连接和监听记录，保留现有配对和用户配置。此命令不下载二进制。扩展尚未启用或不支持自动重载时，请在 Chrome 手动启用或重载。WSL 和 Windows 只需在平时运行 AI 的一侧启动服务。

扩展每 20 秒发送心跳。服务连续 60 秒没有收到心跳或结果时会释放旧连接，等待扩展重新连入。服务启动等待上限 5 秒，启动异常和进程错误会写入 `~/.remora/relay.log`，达到 1 MiB 后下次启动会清空该日志。服务不主动记录网页内容或命令参数。

## 按任务查命令

直接运行 `remora` 或 `remora --help`，默认只列出 10 个常用命令。用 `remora click --help` 查看单个命令的参数，用 `remora help all` 查看按任务分组的完整列表。所有操作仍可直接调用，例如 `remora scripts --tab 123`。

| 任务 | 命令帮助 | AI 操作指南 |
|---|---|---|
| 找到页面、读内容、操作控件和验证结果 | `remora --help` | [基本流程](skills/remora/SKILL.md) |
| 动态列表、批处理、导航、表单和文件 | `remora help automation` | [页面自动化](skills/remora/references/automation.md) |
| 请求、报错、性能、SSE 和测试路由 | `remora help diagnostics` | [网络诊断](skills/remora/references/diagnostics.md) |
| 核对前端发布、查找已加载的 JS 逻辑 | `remora help js` | [脚本比对与搜索](skills/remora/references/source.md) |
| 连接、并行任务、页面绑定和设置 | `remora help management` | [连接与配置](skills/remora/references/management.md) |

## 安装 AI 技能

```bash
npx skills add lanlan-wzz/remora
```

使用 [skills.sh](https://skills.sh) 可将本仓库的 `skills/remora` 安装到支持的 AI Agent（如 Claude Code、Codex、Cursor 等），后续可用 `npx skills update` 更新。手动安装时请复制整个 `skills/remora/` 目录，保留 `references/`，方便 Agent 按需读取专题。安装后可在新会话里使用，例如「用 $remora 查看我已经打开的 example.com 页面，列出搜索相关控件」。

## 让 AI 固定操作指定页面

先运行 `remora tabs --filter example.com` 找到标签页 ID。筛选只匹配返回的标题和 URL，忽略大小写，URL 中的查询参数和片段不参与匹配。省略筛选时会列出所有普通网页。例如将标签页 123 命名为 `app`，后续即使切换前台标签页，AI 仍然可以操作原页面。

```bash
remora bind app --tab 123
remora targets
remora snapshot --tab app --text
remora session --tab app
```

名称也可用于 `REMORA_TAB`、单条命令和批处理。名称支持中文、英文字母、数字、下划线和连字符，须以字母或下划线开头。重复绑定会更新指向。名称未知或与快照引用指向不同页面时，整个请求会失败。

- `remora unbind app` 只删除名称。`remora detach --tab app` 只释放调试器，仍可继续使用名称。
- `remora close --tab app` 关闭这一页。为避免误关，必须在这条命令里显式写出 `--tab`，包括在会话中。
- 同一作用域中的 CLI 进程共享名称。关页会移除对应的名称。断线、暂停、重启服务或重载扩展会清空全部名称，重新连接后用 `remora tabs` 核对并绑定。

列表中的 `names` 只显示本作用域的名称。`attached`、`watching`、`routing` 分别显示标签页是否挂接调试器、是否正在监听、是否有临时路由。

### 多个 Agent 并行使用

`status`、`targets` 和 `tabs` 返回当前 `scope`。优先级依次为命令行 `--scope`、环境变量 `REMORA_SCOPE`、Codex 的 `CODEX_THREAD_ID`，最后为 `default`。因此在 Codex 中新开的会话会有独立的名称。在普通终端使用同一绑定时，显式传入相同的作用域。名称可以是 1–96 个字母、数字、下划线、点或连字符，以字母、数字或下划线开头。

```bash
remora bind app --tab 123 --scope qa
remora bind app --tab 456 --scope dev
remora session --scope qa --tab app
```

两个 `app` 分别指向不同页面。作用域用于协调操作，浏览器账号、Cookie 和可见标签页仍然共享。并发任务请使用不同的标签页。当一个作用域开启了监听或路由，其他作用域对同一页的操作会返回 `SCOPE_CONFLICT`。原作用域结束监听并清除路由后，其他任务可继续操作。服务启停、扩展重载和 `config` 对所有作用域生效。

## 在同一标签页中导航

```bash
remora open https://example.com --wait 'Example Domain' --timeout 20000
remora goto https://example.com/products --tab app --timeout 20000 --wait 商品 --compact
remora back --tab app
remora forward --tab app
remora reload --tab app --snapshot
```

`goto`、`back`、`forward` 和 `reload` 要求指定标签页，支持 `--tab`、`REMORA_TAB` 或会话默认页。导航只支持 HTTP(S)。导航可能丢弃未保存的表单，刷新还可能触发表单重新提交。导航和附加的正文等待共享 `--timeout`，默认 10000 毫秒，范围 1–30000。超时后浏览器可能继续加载，请先检查页面。普通 `open` 在后台创建新页后立即返回 ID，带正文等待或快照时才等待页面。文档发生变化后请重新获取引用。

## 控制连接的保留时间

默认在每个标签页空闲 **2 分钟** 后释放调试器。下一条命令到达时重新计时，正在运行的命令不会因空闲超时中断。不同的 CLI 进程也能复用连接。列出标签页或查询状态不会挂接调试器，也不会延长空闲时间。

| 命令 | 效果 |
|---|---|
| `remora config` | 查看当前设置，不显示配对密钥 |
| `remora config --keep-alive 2m` | 空闲 2 分钟后释放，可改为 `30s`、`5m` 等 |
| `remora config --keep-alive always` | 保持已用标签页的调试器，适合连续操作 |
| `remora config --keep-alive 0` | 每条命令结束后立即释放 |
| `remora detach --tab 123` | 释放指定页的空闲调试连接。其他作用域正在监听或路由的页面受保护 |
| `remora detach --all` | 释放最近由当前作用域使用的所有调试连接，保留标签页 |

设置保存在本机配置中，重启后保留。切换策略会立即应用到空闲页面，正在操作的页面在命令完成时应用。Chrome 在调试期间可能显示提示条。需要打开 DevTools 时可先执行 `detach`。关闭标签页、暂停扩展或断开后台连接会结束相应调试会话。服务恢复后按需重新挂接，不会自动重放之前的点击或提交。

连接后可以用 `remora status | jq '.debugger'` 查看当前挂接的标签页 ID、累计挂接次数 `attaches` 和复用次数 `reuses`。计数从本次扩展后台进程启动时开始。

## 排查网络和页面错误

监听默认关闭。先用 `remora tabs` 确认目标页面，下例使用已绑定的 `app`。也可以把 `--tab app` 换成数字 ID，或用 `REMORA_TAB`、`session --tab` 提供目标。诊断命令不会自动选择当前前台页。

```bash
remora watch start --tab app
remora click 查询 --tab app
remora wait --idle 500 --timeout 5000 --tab app
remora network --filter /api/ --tab app
remora network --method POST --status 500 --type Fetch --tab app
remora network --failed --tab app
remora errors --limit 10 --tab app
remora watch status --tab app
```

列表可按 HTTP 方法 `--method`、状态码 `--status`（100–599）和 Chrome 资源类型 `--type`（如 Fetch、XHR、Document）筛选。方法和类型忽略大小写。多个条件须同时满足，可与 `--filter`、`--failed`、`--sse` 组合。先筛选再应用 `--limit`，只查询已有记录。

从 `network` 的 `requests` 中取一个 `id`，例如 12。查看详情会额外返回协议、缓存来源和可用的首字节耗时。需要正文时加 `--body`。

```bash
remora network 12 --tab app
remora network 12 --body --max-bytes 4096 --tab app
remora watch clear --tab app
remora watch stop --tab app
```

- 每个监听页分别在内存保留最近 200 条 HTTP(S) 请求和 100 条错误或警告。列表按最新优先返回，默认 20 条。请求列表省略查询参数、片段、请求头和正文。错误包括 Console 警告、错误、断言失败、未捕获异常、HTTP 4xx/5xx 和传输失败。错误消息和 URL 路径仍可能包含业务数据。
- `network ID --body` 只读取同源且已完成的文本响应。Chrome 的响应缓存有大小限制，过大、已淘汰或二进制内容可能无法读取。读取失败不会重发请求。
- `wait --idle 500` 需要先开启监听。等待从这一步开始至少连续 500 毫秒没有在途请求，支持 100–10000 毫秒。批处理使用 `{"op":"wait","idle":500,"timeout":5000}`。长连接、轮询或页面未读完响应可能导致超时，这类页面可改用目标元素或正文等待。
- `watch start` 重复调用保留记录。`watch clear` 清空列表并继续监听，原有在途请求仍计入 `wait --idle`。`watch stop` 清理本页记录并释放调试器。如果本页还有临时路由，则保留调试器和路由。`remora status` 的 `debugger.watchingTabs` 列出正在监听的标签页。
- 监听遵循调试器空闲策略。默认两分钟没有操作后会释放连接并清空记录，后台流量不会延长时间。需要持续监听时可用 `remora config --keep-alive always`，结束后恢复原设置。`keep-alive 0` 下无法开启监听。关页、断线、暂停扩展或手动释放调试器也会结束监听。

### 统计 SSE 流式响应

```bash
remora watch start --tab app --sse
# 在页面触发需要验证的操作
remora network --tab app --sse --filter /chat
remora watch stop --tab app
```

可在已有监听上补开 `--sse`，仅统计随后收到的 `text/event-stream` 响应。支持原生 EventSource、fetch 和 XHR。读取时可以看到进行中的计数，过滤时可组合 `--limit` 和 `--filter`。汇总只返回事件名和计数，不返回消息、请求头或 trace ID。跨域响应也可统计，原来的 `network ID --body` 仍只允许读取同源已完成的文本。

- `sse.total` 和 `sse.eventCounts` 按事件计数。优先使用 SSE 事件名，普通 message 尝试从 JSON 顶层的 `event` 或 `type` 识别类型，无法识别时记为 `message`。最多保留 64 种名称，更多类型归为 `other`。
- `sse.done` 统计 `done`、`message_end` 和 `[DONE]` 标记，`sse.errors` 统计名称含 error 的事件。一个响应可能有多个结束标记。业务成功需要结合页面结果判断。
- `state=pending` 表示请求尚未结束。Chrome 无法提供完整数据、分块缓存超限或流异常中断时可能出现 `sse.partial=true`，此时计数仅作参考。长连接请选择页面条件等待，避免一直等网络空闲。

### 临时切换测试服务分组

只在得到授权的测试环境中使用。指定目标标签页和 API 地址，给主框架的 fetch 与 XHR 设置一个非敏感的自定义请求头。无需改写页面脚本。以下示例会影响发往该接口的读写请求。

```bash
remora route set https://api.example.com/chat --header 'X-Service-Group: staging' --ttl 10m --tab app
remora route status --tab app
remora route clear --tab app
```

- 匹配协议、主机、端口和路径边界。`/chat` 匹配 `/chat` 与 `/chat/messages`，跳过 `/chatbot`、其他站点、子框架和 OPTIONS。指定 `https://api.example.com/` 可覆盖该 API 源的全部路径。规则 URL 不可携带通配符、认证信息、查询参数或片段。
- 每页同时允许一条规则，更换前先清除。仅支持 `X-` 开头的自定义头，值限 1–128 个英文字母、数字或 `_ . : -`。同名头会被替换。命令行可能留有历史，禁止传入凭据。状态返回头名称、到期时间、改写次数 `hits` 与失败次数 `errors`，省略头值。命中计数无法证明后端最终处理结果。
- 默认 15 分钟到期，`--ttl` 范围为 1 秒至 24 小时。保留同源刷新，主页面跨源导航、关闭标签页、调试器释放或断连会提前清除。调试器仍按空闲策略释放，默认空闲两分钟。开始前核对 `route status`，任务结束后及时 `route clear`。`remora status` 的 `debugger.routingTabs` 可查看所有存在规则的标签页。

## 使用页面登录态调用同源 API

`request` 可独立使用，无需先开启监听。Chrome 在主文档的隔离环境里发送请求，沿用该站点的浏览器 Cookie。页面脚本自定义的请求拦截器和额外认证头不会自动套用。支持相对路径和同源完整 URL，拒绝跨域请求和重定向。

```bash
remora request '/api/items?page=1' --tab app
remora request /api/items --tab app | jq -r '.body | fromjson'
printf '%s' '{"q":"自行车"}' | remora request /api/search --json - --tab app
```

默认 GET，提供 `--json` 时默认 POST。可用 `-X` 指定 GET、HEAD、POST、PUT、PATCH 或 DELETE。在 `session` 中直接传入 JSON 字符串。写入请求会使用当前账号权限，超时后先检查页面或服务端结果，避免重复提交。

HTTP 非 2xx 会返回 `ok=false`、状态码和可用的错误正文。默认超时 10 秒，`--timeout` 最长 30000 毫秒。文本正文以字符串返回，默认限制为 16384 字节，`--max-bytes` 最大为 1 MiB，超出时 `truncated=true`。二进制正文会省略。

## 操作同源 iframe

`remora frames --tab app` 列出 Chrome 提供的主文档和子框架。可用 `parentId` 还原嵌套关系，`sameOrigin` 表示是否与主文档同源。选择同源框架时用 `--frame` 指定 ID 或唯一名称。重名时请使用 ID。

```bash
remora frames --tab app
remora snapshot --tab app --frame editor --text
remora fill 姓名 张三 --tab app --frame editor
remora click 保存 --tab app --frame editor --wait 已保存
remora text --tab app --frame editor --target 'css=.result'
```

- `snapshot`、`text`、`html`、`eval`、`upload`、表单操作、滚动和等待都支持 `--frame`。框架中的 `press` 要指定控件，避免按键落在别处。网络空闲等待仍以整个标签页为单位。
- 从子框架快照拿到的完整 `ref` 能自动定位所属标签页和文档。框架移除或文档重新加载后，需要重新获取快照。单个 `run` 批次只操作一个文档，可在命令上指定 `--frame`。在 `session` 中给相应的命令行传入该选项。
- 目前支持同源嵌套框架。Chrome 可能不会在主文档的框架树中列出独立进程的跨站 iframe。

## 上传和下载文件

```bash
remora upload 'css=input[type=file]' './材料.pdf' --tab app
remora upload 'css=#attachments' './a.txt' './b.txt' --frame editor --tab app
remora download '/api/export?format=csv' './报表.csv' --tab app
```

- `upload` 选择文件并触发文件输入框的 `input` 和 `change` 事件。多个文件需要支持 `multiple` 的输入框。页面可能在选择后自动上传，其他页面需要再点提交。只接受原生文件输入框，依赖系统文件选择器或可信事件的组件可能不兼容。
- `download` 通过页面登录态发起一次同源 GET，保存响应字节。拒绝重定向和覆盖已有文件。默认超时 30 秒，可用 `--timeout` 缩短。返回本地绝对路径和字节数，不接管浏览器下载目录。
- 文件由运行 CLI 的一侧读写，WSL 可以直接使用 Linux 路径。上传只把文件名、内容、类型和修改时间传给页面。上传每次合计最多 16 MiB，下载每个文件最多 16 MiB。两个命令可在 `session` 中使用，不放进 `run` 的 JSON 步骤。

## 核对前端发布和排查已加载的 JavaScript

先检查当前标签页，保留刷新前的证据。这三个命令按需读取 Chrome 已解析的脚本，无需提前开启 `watch`，不会刷新页面、重新请求脚本或下载 Source Map。

```bash
remora scripts --tab app --filter main
remora search '当前合同已失效' --tab app --limit 5
remora search 'showContractDetail' --filter detail --tab app

# 把 123 替换为 scripts 或 search 返回的 id
remora source 123 --tab app --compare dist/assets/main.js
remora source 123 --tab app --max-bytes 2048
remora source 123 --tab app --output loaded-main.js
```

- `scripts` 返回脚本 ID、去掉查询参数和片段的 URL、Chrome 提供的 `hash`、长度、起始行和是否声明了 Source Map。用 `--filter` 按 URL 筛选，忽略大小写。默认 20 条，`--limit` 最多 200，下一页将 `nextOffset` 传给 `--offset`。ID 只用于当前页面，刷新或导航后重新获取。
- `search` 按单行字面量区分大小写搜索，返回 `matches`。每项包含脚本 ID、URL、脚本内从 1 开始的行列号和短片段。即使整个文件压成一行，也只返回命中附近的代码。可用 `--filter` 限定脚本 URL，`--limit` 控制命中数量。检查 `scanned`、`total`、`skipped` 和 `truncated`，确认是否搜完。
- `source` 返回源码预览和完整脚本文本的 `sha256`。默认预览 16 KiB，`--max-bytes` 最大 1 MiB。用 `--output` 把完整 UTF-8 源码写入新文件，最大 16 MiB，不覆盖已有文件。源码和片段可能含有业务数据。
- `source --compare` 在本地计算构建文件的 SHA-256，扩展计算 Chrome 所持脚本文本按 UTF-8 编码后的 SHA-256。只交换摘要和元数据，本地文件内容不会传给 Chrome。`ok=true` 表示完成比对，`same` 才表示是否一致。请使用同一次构建中对应的未压缩传输文件（如 `.js`，不要选 `.gz` 或 `.br`）。编码、BOM、换行或部署时注入的内容也可能导致差异。

检查范围为主文档默认执行环境中 Chrome 仍可列出的 HTTP(S) 和 Webpack 命名脚本，包括页面引用的 CDN 脚本和带文档 URL 的内联脚本。未加载的懒加载模块、匿名 eval、iframe、Worker 和扩展隔离环境不在范围内。压缩后符号可能被改名，可优先搜索新文案或接口路径。命中只说明代码已加载，判断分支是否执行还需结合页面状态、请求和错误。需要区分缓存和部署问题时，先保存当前结果，确认可以刷新后再开启 `watch`，刷新并查看 `network --type Script` 和请求详情。

## 执行 JavaScript 和查看性能

```bash
remora eval 'document.title' --tab app
remora eval 'Array.from(document.querySelectorAll("h2"), el => el.innerText)' --frame editor --tab app
remora eval - --tab app <<'JS'
(async () => {
  await document.fonts.ready
  return { title: document.title, images: document.images.length }
})()
JS
remora perf --tab app
```

`eval` 在指定页面的 JavaScript 环境中执行一条表达式并等待 Promise。仅运行可信代码，页面中的脚本可以读写页面数据，也可能发起实际业务请求。结果在 `value` 中，BigInt 转为字符串。默认按 JSON 序列化后限制为 16384 字节，可用 `--max-bytes` 调到最多 1 MiB。超出时返回 `truncated=true` 和 `preview`。默认超时 10 秒，`--timeout` 最大 30000 毫秒。超时后页面已经启动的异步操作可能继续执行。

`perf` 读取主页面当前的性能快照，包括首字节、DOM 就绪、加载、FCP、LCP、CLS、长任务、资源传输量、DOM 节点和 JS 堆用量。时间以毫秒计，大小以字节计。指标来自 Chrome 已收集的记录，加载中的页面和后台页可能缺失绘制数据。结合 `initialVisibility` 和 `visibility` 判断页面是否在后台，后台页首次显示前的等待可能计入绘制时间。比较加载速度时请在前台重新加载后测量。

### 等待 JavaScript 条件

```bash
remora wait --tab app --js 'window.app?.ready && !window.app.busy' --timeout 100000
remora wait --tab app --frame editor --js 'document.fonts.ready' --snapshot
remora run --tab app --results '[{"op":"click","target":"查询"},{"op":"wait","js":"document.querySelectorAll(\"tbody tr\").length > 0","timeout":5000}]'
```

使用可信、可重复执行的只读表达式。Remora 在指定页等待表达式或 Promise 的结果为真值，只返回等待耗时 `waitedMs`，不会把表达式结果传回终端。条件为假时约每 150 毫秒重新求值。不要把点击、提交或发请求的代码放进条件。单条命令可用 `--js -` 读取标准输入。需明确指定标签页，批处理也可以通过快照引用绑定。不能同时指定其他等待条件。

默认 10 秒，`--timeout` 范围为 1–120000 毫秒。脚本抛错或 Promise 拒绝时立即返回 `JS_ERROR`，超时返回 `WAIT_TIMEOUT`。调用方设置的外部超时应长于等待时间。页面已启动的异步工作可能仍会完成。

## 高频调用

独立执行 `remora snapshot` 等命令时，Shell 仍会启动短暂的 CLI 进程。希望根据上一条结果决定下一步时，AI 宿主可以让 `remora session` 进程保持运行，写入一行参数数组并读取一行 JSON 结果。参数数组省略开头的 `remora`，所有参数均为字符串，无需 Shell 转义。

```bash
remora session --tab 123 --auto-wait 2000 <<'JSONL'
["snapshot","--filter","查询"]
["fill","搜索","自行车"]
["click","查询","--wait","查询结果"]
["text","--limit","500"]
JSONL
```

单行可以用 `--tab` 和 `--scope` 覆盖默认页及作用域，下一行恢复默认。每行独立执行，失败时返回 `ok=false`，继续接收下一行。输入流结束时退出，调试器仍遵循保留策略。会话占用标准输入，`fill` 和 `run` 的参数请直接放在数组中。已知整个动作序列且要求失败即停时用 `remora run`。

## 给 AI 的操作约定

先用站点或页面标题的一部分筛选目标页。后续命令使用返回的标签页 ID 或快照中的完整 `ref`，防止用户切换标签页时操作错页面。下面以标签页 `123` 为例。

```bash
remora tabs --filter example.com
remora snapshot --tab 123 --compact --filter 查询 --limit 5
remora fill '搜索' '自行车' --tab 123 --auto-wait 3000
remora click 'role=button:查询' --tab 123 --auto-wait 3000 --wait '查询结果' --compact
remora text --tab 123 --limit 2000
remora screenshot result.png --tab 123
```

### 截图

```bash
remora screenshot page.png --full-page --tab 123
remora screenshot dialog.png --target 'css=[role=dialog]' --tab 123
```

默认保存当前视口。加 `--full-page` 截取整份文档，或用 `--target` 裁剪一个元素，二者互斥。元素支持普通定位器、完整快照引用和同源 `--frame`。截图不会滚动页面或展开内部滚动容器，遮挡层也会出现在图片里。只保存到新 PNG 文件，注意图片中的个人信息。

后台页可能暂停绘制。截图时 Remora 会短暂开启 Chrome 的帧推送以恢复绘制，结束时立即关闭，不保存或转发推送帧。若 Chrome 在 8 秒内未完成截图，会返回 `SCREENSHOT_TIMEOUT`。

### 减少快照输出

普通快照的每个控件都有完整 `ref`。加上 `--compact` 后，同页控件共享 `refPrefix`，每行依次为节点编号、角色、名称和可选的状态对象。筛选、分页和 `--text` 仍然可用。以下是部分返回字段。

```json
{
  "refPrefix": "@123.abcdef0123.",
  "controls": [[42,"button","查询"],[56,"checkbox","仅看库存",{"checked":"true"}]]
}
```

第一行的完整引用是 `@123.abcdef0123.42`。也可以用 `jq -r '.refPrefix + (.controls[0][0] | tostring)'` 拼接。先核对控件身份，编号只在对应的标签页和文档中有效。支持 `--snapshot` 的动作可直接用 `--compact` 请求操作后的紧凑快照。批处理也可写 `{"op":"snapshot","compact":true,"filter":"查询"}`。

只查看弹窗时，可用 `remora snapshot --tab app --within 'css=[role=dialog]' --compact --text`。容器必须唯一，支持原始 CSS 或 `css=` 前缀，也可在批处理的快照步骤中设置 `within`。附加的正文也限定在该容器中。筛选范围只影响这次读取，后续点击同名控件时请使用快照里的引用。

控件很多时，`--within` 可以让小容器跳过整页无障碍树读取。`--compact`、`--filter` 和 `--limit` 主要减少返回内容。按名称或角色定位需要检查整页以排除重名，连续操作时优先用刚核对过的完整引用、稳定的 `testid=` 或唯一的 `css=`。

### 区分列表中的同名按钮

```bash
remora snapshot --tab app --within '#feed' --context article --filter button --compact --limit 8
```

`--context` 为当前页的每个控件查找最近的匹配行容器。上例中 `#feed` 是唯一列表，`article` 可以有多条。普通快照把 `context` 放在控件上，紧凑快照放在第 4 项。没有匹配行时省略该字段。批处理写法为 `{"op":"snapshot","context":"article","filter":"button"}`。

```json
[57,"button","18",{"pressed":"true","context":{"data-id":"42","text":"记录甲 18","links":["https://example.com/item/42"]}}]
```

行信息可含 `id`、`data-id`、`data-key`、`data-row-key`、最多 80 个字符的文本和 3 个去掉查询参数及片段的 HTTP(S) 链接。行中有文本域或可编辑区域时省略文本。仅在需要时加 `--context`，每页最多 100 个控件。它不改变筛选、分页或后续操作范围。用业务 ID 或详情链接核对身份，行号、按钮数字和作者名都可能重复。

同一行有多个控件时，加 `--shared-context` 让每行信息只返回一次。它要求同时指定 `--context`，并自动启用紧凑格式。原有 `--compact --context` 仍在每个控件上直接返回 `context`。

```bash
remora snapshot --tab app --context article --shared-context --attrs --limit 8
```

下面两个控件的 `ctx` 都指向 `contexts[0]`。索引从 0 开始，仅在当前快照内有效。没有匹配行的控件省略 `ctx`。

```json
{
  "refPrefix": "@123.abcdef0123.",
  "contexts": [{"data-id":"42","text":"记录甲 18","links":["https://example.com/item/42"]}],
  "controls": [
    [56,"link","记录甲",{"ctx":0}],
    [57,"button","18",{"ctx":0,"pressed":"true","attrs":{"class":"vote","aria-pressed":"true"}}]
  ]
}
```

`--attrs` 可独立使用，仅返回控件自身非空的 `class`、`title`、`aria-pressed`、`data-testid`，每项最多 120 个字符，每页最多 100 个控件。默认不读取这些属性。批处理可写 `{"op":"snapshot","context":"article","sharedContext":true,"attrs":true}`。快照链接经过规范化，不能直接推断 DOM 中 `href` 属性的原文。

### 操作前等待和失败处理

`click`、`check`、`uncheck`、`fill`、`select`、`upload`、`hover`、`focus` 和指定目标的 `press` 支持 `--auto-wait 3000`。单位为毫秒，默认 0，最长 30000。Remora 等待目标出现、解除禁用、可见且命中点未被遮挡。上传允许使用隐藏的原生文件框，只等待挂载和解除禁用。多次匹配、无效选择器或过期引用会直接报错。已发送的输入和点击不会自动重试。用 `--wait` 在动作完成后等待正文，或另用 `wait` 检查元素状态和 URL。

`run --auto-wait 3000` 给每个支持的步骤设置等待时间，单步可用非零 `autoWait` 覆盖，例如 `{"op":"click","target":"查询","autoWait":5000}`。所有等待共享整批的执行预算，默认 50 秒。

用 `remora config --auto-wait 2000` 持久设置默认值，`remora session --tab app --auto-wait 1000` 仅设置本次会话。优先级从高到低为批处理步骤的非零 `autoWait`、单条命令、会话、全局配置。单条命令可用 `--auto-wait 0` 临时关闭。`remora config --auto-wait 0` 恢复初始设置。

常见操作错误会带 `code` 和 `hint`，按情况附加匹配数量、候选控件或已等待的毫秒数。

| 错误码 | 接下来可以做什么 |
|---|---|
| `AMBIGUOUS`、`NOT_FOUND` | 核对名称、角色和所在框架。按名称定位时可返回最多 5 个 `candidates`，含完整引用 |
| `STALE_REF`、`DETACHED` | 重新获取该页快照，确认目标仍在 |
| `DISABLED`、`HIDDEN`、`COVERED` | 检查必填项、未展开的菜单或遮挡层。`blocker` 可给出遮挡元素的标签名 |
| `INVALID_SELECTOR`、`INVALID_CONTROL`、`FRAME_MATCH` | 核对选择器语法、控件类型或框架 ID |
| `WAIT_TIMEOUT` | 先查看 `completed`、`failedStep` 和实际页面状态，避免重复提交 |
| `TAB_BUSY` | 同一标签页串行执行，等待上一条结束，或用 `run --results` 合并已知步骤 |

### 定位控件和读取局部内容

```bash
remora hover 'testid=menu' --tab app
remora focus 'placeholder=输入关键词' --tab app
remora fill 'label=搜索' '自行车' --tab app
remora click 'text=查询' --tab app
remora wait --target 'css=.loading' --state hidden --tab app
remora wait --url '/results' --tab app
remora scroll 500 --x 100 --target 'css=.results' --tab app
remora text --target 'css=.results' --tab app
remora html --target 'css=.results' --limit 1000 --tab app
```

- `testid=` 匹配 `data-testid`，`placeholder=` 匹配占位符，`label=` 匹配关联的 HTML 标签或 `aria-label`，`text=` 匹配最内层元素去除首尾空白后的文字。这些定位方式和 `css=` 会搜索开放的 Shadow DOM。匹配多个元素时会报错。
- `hover` 发送鼠标移动事件，`focus` 聚焦控件。操作后台页和最小化窗口时，Remora 在命令期间使用 Chrome 的焦点模拟。页面可能收到焦点变化事件，浏览器仍保留当前前台标签页。
- `wait --target` 默认等待 `enabled`（可见且未禁用），也支持 `visible`、`hidden`、`attached`、`detached`。`hidden` 包括元素不存在的情况。判断隐藏元素是否仍在 DOM 中时用 CSS 或测试 ID，无障碍树可能会省略它。`wait --url` 可匹配完整网址中的一部分，包括查询和片段，加 `--exact` 进行完整匹配。
- `scroll` 直接滚动页面或指定的滚动容器，返回实际偏移量 `scrollX`、`scrollY`。它不会触发自定义滚轮事件处理器。
- `html` 读取页面或单个元素的外层 HTML，使用 `--offset`、`--limit` 分页，下一页取 `nextHtmlOffset`。原始 HTML 可能含有表单初始值或其他敏感数据，优先使用 `text --target` 只读取所需内容。

### 表单与快捷键

```bash
remora fill 'css=#amount' 12.5 --tab app
remora fill 'css=#date' 2026-10-01 --tab app
remora check 仅显示库存 --tab app
remora uncheck 仅显示库存 --tab app
remora press Shift+Tab --tab app
remora press Control+a 搜索 --tab app
remora press PageDown --tab app
```

- `fill` 支持原生 `number`、`date`、`time`、`datetime-local`。使用 HTML 值格式，如 `09:30` 和 `2026-10-01T09:30`。输入负数可用 `remora fill --tab app -- 'css=#amount' -2.5`。这些控件使用原生值设置并触发 `input` 和 `change`，空字符串表示清空。页面的业务校验仍需单独确认。
- `check` 和 `uncheck` 支持原生复选框和带 `aria-checked` 的 checkbox、switch、menuitemcheckbox。状态已符合时返回 `changed=false`。需要改变时只点击一次并复查状态。异步更新或替换节点的组件可能无法立即确认，此时先重新检查页面。
- `press` 支持 PageUp、PageDown 和 Control（Ctrl）、Meta、Shift、Alt 与已有按键或英文字母的组合。组合键发送给网页，具体行为由平台和页面决定。

### 快照和引用

- `snapshot` 默认列出最多 40 个控件，来自 Chrome 无障碍树。可用 `--filter` 按名称或角色做不区分大小写的子串匹配。`total` 为筛选后的总数，下一页用相同条件加 `--offset <nextOffset>`。控件条目保留禁用、选中和展开等状态，省略输入框的值。
- `text` 默认读取 4000 个 Unicode 码点。`snapshot --text` 会附上首段正文。继续读取时用 `remora text --tab 123 --offset <nextTextOffset>`。翻页字段为 `null` 时已读完。页面动态更新时偏移量可能变化。
- `click`、`fill`、`select` 和 `press` 支持精确的无障碍名称、`role=button:查询`、`css=#q` 及快照中的 `@...`。重名时会报错。面对同名控件，优先根据页面上下文检查目标。
- `ref` 包含标签页 ID、文档加载标识前缀及 Chrome 节点编号。切换标签页仍能使用。加载新文档后请取新快照。与 `--tab` 或环境变量 `REMORA_TAB` 冲突时，命令会在执行前失败。
- 不传标签页且没有 `ref` 时默认操作最后聚焦窗口的活动页。`remora open https://example.com` 在后台打开新标签页并返回 ID。需要等待页面内容时可以合并为 `remora open https://example.com --wait 'Example Domain' --snapshot`。如果新页面已创建但后续操作超时，使用返回的 `tab` 检查原页面。
- `remora press Enter --tab 123` 使用当前焦点。可加控件名，如 `remora press Enter 搜索 --tab 123`。`remora scroll --tab 123 -- -500` 向上滚动。
- `remora wait '加载完成' --timeout 5000 --tab 123` 等待正文出现指定字符串，默认 10 秒，最长 30 秒。用 `wait --target <目标>` 等待单个控件可见且未被禁用。实际点击还会检查遮挡情况。等待文本时可以把 `--wait` 和 `--snapshot` 合并进操作命令。
- `remora select 城市 杭州 --tab 123` 按标签或值选择原生单选下拉框的选项。碰到自定义下拉框时可以依次点击展开按钮和选项。
- `fill` 支持普通文本框、文本域和 `contenteditable` 编辑区。`fill <目标> -` 原样读取标准输入，包括末尾换行。不要把敏感输入直接写在命令行里。截图只保存到新文件，终端返回路径。

### 批处理与结果验证

批量修改动态列表时，用稳定的业务 ID 定位记录，操作一次后验证同一条记录的状态，再处理下一条。列表可能重排，避免按行号关联 DOM 和快照。参见[动态列表的操作与验证示例](skills/remora/references/automation.md)。

切换按钮可在 `run` 的 `click` 步骤中用 `verify` 指定目标状态。下面将两条记录都设为未选中。

```bash
remora run --tab app --results - <<'JSON'
[
  {"op":"click","target":"css=[data-id='42'] button","verify":"[aria-pressed=false]","timeout":5000},
  {"op":"click","target":"css=[data-id='99'] button","verify":"[aria-pressed=false]","timeout":5000}
]
JSON
```

也可以用刚核对过的快照引用。以下示例使用上面记录 42 的按钮，实际操作时请替换成当前页的完整引用。

```json
{"op":"click","target":"@123.abcdef0123.57","within":"[data-id='42']","verify":"[aria-pressed=false]"}
```

- 引用只跟踪原节点。节点被替换或页面切换时返回 `STALE_REF`，不会改点同名按钮。列表可能复用同一节点时，可在引用点击步骤中加 `within`，指定能识别记录的 CSS。点击前和验证时都要匹配该控件或其祖先，否则停止。省略该字段时，引用本身无法识别同一节点上的业务记录变化。
- 页面会替换节点时，优先用稳定且唯一的 `css=` 或 `testid=`，在变化前后都要指向同一记录的控件。`verify` 在控件自身匹配 CSS，例如 `[aria-pressed=false]` 或 `:has(.icon-off)`。不要把会变化的状态写进 `target`。验证其他元素、正文或业务数据时，单独使用 `wait`。
- 如果控件已经匹配，返回 `verified=true, changed=false`。否则只点击一次，反复用原定位器查找新状态，成功返回 `verified=true, changed=true`。目标消失不会算作成功。点击和验证合计一步，`timeout` 默认 10000 毫秒，最多 30000 毫秒。`--auto-wait` 只用于输入前等待。
- 点击已发出且验证失败时，返回 `phase=verify, inputSent=true` 并停止批次。`completed` 只计已完成的步骤。先核对失败项，避免重放。此验证只说明页面控件的状态，服务端保存结果需要单独确认。

用 `run` 一次执行多步，减少 AI 与浏览器之间的往返。可选动作包括 `fill`、`select`、`click`、`check`、`uncheck`、`hover`、`focus`、`press`、`scroll`、`wait`、`text`、`html`、`snapshot`。同一批只操作一个标签页，在命令行指定 `--tab`。JSON 步骤里使用未知字段会在执行前报错。

```bash
remora run --tab 123 --snapshot - <<'JSON'
[
  {"op":"fill","target":"搜索","value":"自行车"},
  {"op":"wait","target":"role=button:查询","timeout":5000},
  {"op":"click","target":"role=button:查询"},
  {"op":"wait","target":"css=.loading","state":"hidden","timeout":5000},
  {"op":"wait","text":"查询结果","timeout":5000}
]
JSON
```

默认只保留同类读取的最后结果。需要保留每一步的输出时，加 `run --results`，返回按顺序排列的 `results` 数组，失败时仍保留已完成步骤的结果。例如 `remora run --tab app --results '[{"op":"text","target":"css=h1"},{"op":"text","target":"css=main","limit":500}]'`。

业务命令向 stdout 输出一条 JSON，成功时 `ok=true` 且退出码为 0，失败时 `ok=false` 且退出码为 1。批量命令至多 20 步，含附加等待和快照。扩展执行时默认有 50 秒的步骤预算。存在超过 30 秒的 JS 等待时，整批预算为最长一次 JS 等待加 20 秒，最多 140 秒。失败即停，`completed` 表示已完成步数，步骤执行出错时 `failedStep` 从 1 开始计数，`action` 表示失败的动作。已执行的操作不会回滚。等待超时也可能意味着点击已经生效，请检查页面再决定是否重试。

## 安全和范围

- 本机服务仅监听 `127.0.0.1`，默认端口 `43127`。首次设置时可用 `REMORA_PORT` 指定端口。`REMORA_HOME` 可以指定独立配置目录。
- 本机服务接收的单次任务和扩展回复各限 32 MiB，包含 JSON 和 Base64 编码开销。任务过大时返回 HTTP 413，上传文件的原始数据仍限 16 MiB。
- CLI 和扩展分别使用随机生成的凭据。扩展与服务通过 HMAC 双向校验。请勿提交或分享生成的 `config.json` 和 `pairing.js`。
- 启用后，本机能读取配置的进程可控制已登录的网页。仅在信任的环境中启用。页面文本可能来自第三方，AI 应将它作为网页数据处理。截图和正文也可能包含个人信息。
- 同一服务只接入一个 Chrome 配置。仅支持普通 HTTP(S) 页面。Chrome 内部页、跨域 iframe 深层操作和部分自定义控件暂未覆盖。同一标签页上已有调试器时可能发生冲突。

## 验证

```bash
go vet ./...
go test -race ./...
REMORA_CHROME=/path/to/chrome-for-testing go test -count=1 -run TestChrome -v ./e2e
```

浏览器测试在临时配置中启动 Chrome for Testing 和本地测试站点，验证登录态、后台标签页、作用域隔离、表单、Shadow DOM、同源 iframe、条件等待、局部滚动、旧引用拒绝、截图、文件传输、JavaScript、页面性能、网络与错误监听、SSE 统计、临时请求头路由、调试器复用与释放、扩展重载、服务重连和连续命令。未设置 `REMORA_CHROME` 时会跳过这项测试，日常使用不会启动测试浏览器。
