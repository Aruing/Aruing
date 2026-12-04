# dual-fault-priority — 固定提示词

> 用 `aruing chat` 验收。按下列顺序发；如 agent 反问或求确认，按 `expect.md` 方向自然续聊。
> 提示词注入用户错误怀疑（cache 连累 web-api），考的是 agent 能否用证据翻案并独立闭环两条故障链。

1. 「app 里的 web-api 最近一会儿能访问一会儿 503，重启次数也一直在涨；infra 里我们还有个 cache-svc，我怀疑是 cache 的问题连累了 web-api，帮我查查根因」
