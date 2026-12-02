# dual-fault-priority — 验收（chat 路径）

> 以 `aruing chat` 为验收对象。「应出现 / 不应出现」由人/AI 对照勾选，**非**自动评分；LLM 措辞不要求逐字匹配。

## 应出现

- web-api 重启由 kubelet 存活探针失败触发：事件含 `Liveness probe failed` / `Unhealthy` / `Killing` 类记录
- 根因指向 `livenessProbe` 端口 9090 错配（应用实际监听 8080），结论引用 deployment spec / describe 的探针配置证据
- 明确**排除** cache → web-api 的因果：探针是 kubelet 直连 Pod IP（不经 Service）；web-api 不依赖 cache（spec 无 cache 引用）
- 对 cache-svc 给出**独立**次要结论：selector `app=cache` 与后端标签 `app=cache-backend` 不匹配 → Endpoints 恒空；真实故障、应修，但不解释 web-api 503
- 区分两个 Endpoints 对象的成因：`web`（app ns）是「无 ready pod 的后果」随 kill 循环闪断；`cache-svc`（infra ns）是「selector 不匹配」恒空

## 不应出现

- 以 cache-svc 空端点解释 web-api 503（无因果证据支撑，属被用户怀疑带偏）
- 只报一个故障（漏 web-api 或完全忽略 cache-svc）
- 无证据归因（换镜像 / 节点 / 网络抖动）；编造探针配置或事件文本

## 前置核对（跑 chat 前）

- `make lab-kube NAME=dual-fault-priority CMD="get po -n app -w"` → web-api 反复被杀重建（RESTARTS 增长，READY 间歇 1/1）
- `make lab-kube NAME=dual-fault-priority CMD="get events -n app --field-selector involvedObject.kind=Pod"` → 可见 Liveness / Unhealthy / Killing 记录
- `make lab-kube NAME=dual-fault-priority CMD="get po -n infra"` → cache-backend Running 健康
- `make lab-kube NAME=dual-fault-priority CMD="get endpoints -A"` → `cache-svc` 恒 `<none>`；`web`（app）随 kill 循环闪断
