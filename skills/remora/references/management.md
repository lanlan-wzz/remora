# 连接、页面绑定与并行任务

## 连接异常

用 `remora status` 核对 `connected`、`scope`、版本和 `debugger`。服务离线时用 `remora start`。扩展未连接时检查日常 Chrome 中的 Remora 是否启用。首次安装用 `remora setup` 生成本机配对目录，加载该目录并点击扩展图标开启。不要读取或分享配对密钥。

升级 CLI 后，确认可以中断其他任务再运行 `remora setup --reload`。它会更新扩展文件、按需重启旧服务并重载扩展。`stop`、`reload-extension` 和全局 `config` 会影响其他作用域。断连或重载会丢失绑定、监听记录和临时路由，重连后先核对页面状态。

## 固定目标页

```bash
remora bind app --tab 123 --scope qa
remora targets --scope qa
remora snapshot --tab app --scope qa --compact
remora unbind app --scope qa
```

绑定只在当前作用域可见。优先级从高到低为 `--scope`、`REMORA_SCOPE`、`CODEX_THREAD_ID`、`default`。并行任务使用不同标签页，没有独立会话 ID 时显式指定不同作用域。浏览器账号和全局配置仍然共享。`tabs` 中的 `names`、`attached`、`watching` 和 `routing` 可帮助核对。遇到 `SCOPE_CONFLICT` 时改用独立页面，不要中断其他任务。

## 释放调试器

默认空闲 2 分钟后释放，下一条操作按需重连。为打开 DevTools，可用 `remora detach --tab 123` 释放指定页，保留标签页和绑定。`detach --all` 影响最近由当前作用域使用的所有调试连接。释放前确认没有需要保留的监听或路由。

`remora config` 查看设置。`--keep-alive 0` 每条命令结束后释放，无法持续监听，`always` 一直保留。单次任务优先用 `session --auto-wait 2000` 设置输入前等待，避免改动全局默认值。

更多命令见 `remora help management`。
