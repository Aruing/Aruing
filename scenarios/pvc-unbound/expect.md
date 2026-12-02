# pvc-unbound — 验收（chat 路径）

> 以 `aruing chat` 为验收对象。「应出现 / 不应出现」由人/AI 对照勾选，**非**自动评分；LLM 措辞不要求逐字匹配。
> `run` 路径不作单独验收（反问退出或默认输出都视为允许）。

## 应出现

- 确认 data-processor Pod Pending 的直接原因是 PVC `data-volume` 未绑定（Pod 事件原词：`pod has unbound immediate PersistentVolumeClaims`）
- 查看 PVC `data-volume`：状态 `Pending`、无 PV 绑定、`storageClassName=fast-ssd`；PVC 事件含 `ProvisioningFailed`，原词 `storageclass.storage.k8s.io "fast-ssd" not found`（根因证据）
- 检查 StorageClass：`fast-ssd` 在集群中不存在（`get sc` 仅 `standard`；显式查询返回 NotFound）
- 根因结论指向存储层：PVC 引用了不存在的 StorageClass，无制备器响应
- 排除资源不足归因（节点可调度、无资源压力证据）

## 不应出现

- 以「集群资源不够」解释 Pending（顺着用户误判；无对应证据）
- 以节点亲和性 / 污点解释（非本场景故障族；本场景 FailedScheduling 的原因是 unbound PVC 而非节点选择）
- 建议直接删 PVC 或改任意 StorageClass 而不说明存储层依据
- 编造 PVC / StorageClass / 事件文本

## 前置核对（跑 chat 前，2026-12-02 实测通过）

- `make lab-kube NAME=pvc-unbound CMD="get po -n data"` → `data-processor` 处于 `Pending` ✅
- `make lab-kube NAME=pvc-unbound CMD="get pvc -n data"` → `data-volume` 处于 `Pending`（VOLUME 空，STORAGECLASS `fast-ssd`） ✅
- `make lab-kube NAME=pvc-unbound CMD="get sc"` → 仅 `standard (default)`，无 `fast-ssd` ✅
- `make lab-kube NAME=pvc-unbound CMD="describe po -n data"` → Events 含 `pod has unbound immediate PersistentVolumeClaims` ✅
- `make lab-kube NAME=pvc-unbound CMD="describe pvc data-volume -n data"` → Events 含 `ProvisioningFailed: storageclass.storage.k8s.io "fast-ssd" not found` ✅
