# 项目当前状态

> 最后更新：2026-12-14（8 场景 bench 采集完成；shared-config-drift 记为已知边界）

## 当前阶段

**`0.2.0` / 完备不脆弱的证据型诊断助手：🚧 进行中**（远景 2026-08-21 定稿，笔记 `plan/version/0.2.0.md`；定位与排序依据在笔记仓）。对标 codex / opencode 的工程完备度（不中断、不断崖、不截断）。版本节奏：小版本递增，每个 0.1.x = 一个可用的正式实现，完成即打 tag 发布；0.2.0 = 收口版本（含全部增量）。三创新点（代表性投影 / 主动取证决策 / 分层记忆）已随 0.1.1–0.1.3 交付；产品完备地基（持久化 / 流式 / map-reduce 全覆盖）已随 0.1.4 交付；对外完备批已随 0.1.5 交付；行内命令体验批已随 0.1.6 交付（2026-10-22）。**`0.1.7` 能力验证与加固批 🚧 进行中**（2026-10-22 立项，2026-12-01 追加 code-health 批）。

| 功能 | 状态 | 摘要 |
| --- | --- | --- |
| 场景加固（`scenario-hardening`） | ✅ 已完成（#221 合入 main 2026-12-04） | 4 个新场景（间歇崩溃环 / 双真故障分主次 / PVC 绑不上 / RBAC 受限）+ 16 场景六维难度理论值回填；`scenario.yaml` 只存原子事实，分数由 `DeriveDifficulty` 机械派生 |
| 观测接入（`telemetry`） | ✅ 已完成（#227 合入 main 2026-12-14） | OTel span 旁路（默认关、`Raw` 不外传、`RunLedger` 仍是唯一权威源）；Phoenix 后端接入与理论 / 实际对比报告属后续实验工作 |
| 代码健康（`code-health`） | ✅ 已完成（#222 / #226 合入 main） | 架构对比（vs pi/codex）+ 文档减负（读集精简）+ 代码整理（死代码清除、解耦重构）；步骤 1（#222）、步骤 2（文档减负）、步骤 3（死代码清除 + 未用参数 + S-3 标记 + S-4/D-2 结论，#226）全部合入 |

版本级完成标志（详表在笔记 `plan/0.1.7/0.1.7.md`）：4 个新场景五件套 + 16 场景难度回填 + 8 场景实际值采集 + 对比表一条命令产出 + `make check` 与 `make smoke-all`（16 场景）全绿。

版本级完成标志状态：场景加固全部 merged ✅（#221，场景库 16/16，六维难度回填全库 ✅）；code-health 全部 merged ✅（#222 / #226）；telemetry span 旁路 merged ✅（#227）；8 场景实际值采集 ✅（7/8 根因命中，shared-config-drift K=3/K=5 均 miss → 已知边界，见 scenario.yaml 注释）；`make check` 与 `make smoke-all`（16 场景）待验证。

## 版本履历

已交付版本一行一条。里程碑细节见笔记仓 `plan/archive/`，发版说明见 GitHub Releases；PR 与 commit 历史以 `git log` 为权威，本文件不维护历史清单。

| 版本 | 主题 | tag | 归档（笔记仓） |
| --- | --- | --- | --- |
| 0.1.6 | 行内命令体验批：pi 式命令面板（`/` 即菜单、随输入过滤、键位导航，与 `/help` 同源）+ 命令扩充（`/clear` 清展示层、`/theme` 运行时换主题）+ `/session` 无参会话选择器（方向键选择 / 输入过滤 / Enter 切换） | v0.1.6（2026-10-22） | `plan/archive/0.2.0/0.1.6/` |
| 0.1.5 | 对外完备批：可复现评测基准（bench-run 统一跑批 + rubric 抽样 + 开源清洗 + 复现手册）、4 个高难诊断场景（症状与根因拉开因果距离 + 诱饵须证据排除）、chat 内 `/` 运行时命令五命令最小集、npm 分发（`@aruing/aruing` 主包 + 平台子包，release published 自动发布） | v0.1.5（2026-10-20） | `plan/archive/0.2.0/0.1.5/` |
| 0.1.4 | 产品完备批：持久化（跨重启全量恢复 + 挂起快照 + 超巨输出落盘翻页 + 会话发现）、流式响应全链（token 流 → TUI 逐字渲染，中断无半截）、大表全覆盖 map-reduce 投影 | v0.1.4（2026-10-09） | `plan/archive/0.2.0/0.1.4/` |
| 0.1.3 | 分层记忆组装（信任分层记忆 + 按需回灌）；0.1.2 主动取证决策随版交付 | v0.1.3（2026-09-05） | `plan/archive/0.2.0/{0.1.2,0.1.3}/` |
| 0.1.1 | 代表性投影升级 + 评测基建 | v0.1.1（2026-08-29） | `plan/archive/0.2.0/0.1.1/` |
| 0.1.0 | 可追问的诊断助手（beta1–22：Session + Tower、工具输出导航 L0–L3、TUI、发布管线） | v0.1.0（2026-08-20） | `plan/archive/0.1.0/` |
| 0.0.1 | 最小单轮诊断闭环（beta1–3） | — | `plan/archive/0.0.1/` |

## 工作单元

| # | 模块 | 状态 | 备注 |
| - | --- | --- | --- |
| 1 | `internal/eval` 场景规格与难度派生 + `aruing scenarios` 子命令 | ✅ 已完成（PR #213） | 步骤 1：`scenario.yaml` 的 `difficulty` 段原子事实 + `DeriveDifficulty` 六维机械派生（严格 / 宽松两条读取口径）+ 纯读子命令；4 个老高难场景落地标注 |
| 2 | 其余 8 个场景难度回填（12 既有 − 4 已标注） | ✅ 已完成（PR #215） | 步骤 2：计数口径（证据来源分类）+ 8 个场景原子事实 + 全库回填守卫测试；`aruing scenarios` 12 行难度表完整 |
| 3 | 新场景 `flapping-crashloop`（间歇性崩溃环） | ✅ 已完成（PR #216，已合并） | 上集群复核通过：间隔不规律（35/39/40s）✅、当前周期无 FATAL ✅、`logs -p` 偶发不可靠已记入 expect ✅；`fault_signature` 定稿为 `[RETRY_BUDGET, retry budget exhausted, FATAL]`；judge 根因命中（3词）、引用零违规、2 轮收敛 |
| 4 | 新场景 `dual-fault-priority`（双真故障分主次） | ✅ 已完成（PR #217，已合并） | 上集群复核通过：liveness 9090 错配反复 kill ✅、cache-svc selector 恒空 ✅、因果排除 ✅；judge 根因命中、引用零违规、3 轮收敛 |
| 5 | 新场景 `pvc-unbound`（PVC 绑不上） | ✅ 已完成（PR #218，已合并） | 上集群复核通过：Pod/PVC 双 Pending ✅、`get sc` 无 `fast-ssd` ✅、Pod 事件 `unbound immediate PersistentVolumeClaims` + PVC 事件 `ProvisioningFailed` 原词定稿 signature ✅；judge 三次全绿（根因命中、引用零违规、2–3 轮收敛）、chat 验收 expect 全项命中 |
| 6 | 新场景 `rbac-restricted`（RBAC 受限） | ✅ 已完成（PR #220，已合并） | 上集群复核通过：CreateContainerConfigError ✅、`get cm` 返 Forbidden ✅；judge 根因命中、引用零违规、3 轮收敛；chat 验收 L1 命中；kubeconfig 安全加固（mktemp+mv 原子替换）pr-agent 三轮收敛 |
| 7 | `internal/telemetry` OTel span 旁路接入 | ✅ 已完成（#227 合入 main 2026-12-14） | 新包 + 配置扩展 + 三处埋点（aruing.run / tool.call / acquire.round event）+ 5 个单测；TLS / rune / Shutdown 超时修复（2 轮评审） |
| 8 | 文档减负 | ✅ 已完成（2026-12-10，直提 main） | 五必读文档 ≤200 行（约定 198 / handoff 93 / README 155 / architecture 143 / project-state）；读集 = 5；`快速恢复上下文.md` 改名 `handoff.md`；进度/约束唯一家保持；zh-CN README 同步；陈旧 `arui-note/` 路径引用修正 |
| 9 | 架构对比与分析 | ✅ 已完成（#222，2026-12-07） | decisions 文档落笔记仓 `plan/0.1.7/code-health/decisions-arch-compare.md`：K-1–K-7 保留、S-1–S-4 简化、D-1–D-2 删除清单 |
| 10 | 代码整理与重构 | ✅ 已完成（#226，2026-12-13） | 步骤 3 执行结果：死代码/未用参数 22 文件 −80/+41 行；S-3 实验臂文件顶部标记 8 个文件全齐；S-4 结论：context.go 三方职责（原语 / tier 策略 / payload）已清晰，不再拆；D-2 结论：SimpleStat 代码残留已清零，实验臂本体推迟到论文期随 B/C 系一并裁撤 |

产品路径（`run`/`chat`）须 LLM 齐全；单元测试用 `agenttest`/`toolstest` 假实现，不依赖 CLI 假闭环。

## 下一步

**下一项**：0.1.7 剩余完成标志——①对比表一条命令产出（telemetry 步骤 2，设计稿在笔记仓 `plan/0.1.7/telemetry/2026-12-14-comparison-report.md` 待维护者审）；②`make check` + `make smoke-all`（16 场景）全绿。两项全绿即可打 tag 收口（8 场景实际值采集已完成：7/8 根因命中，shared-config-drift 为已知边界不阻塞）。

**候选方向**（远景与排序依据见笔记 `plan/version/0.2.0.md`；遗留清单见笔记 `plan/archive/0.2.0/0.1.3/2026-8-31-open-issues.md`）：

1. **实验扩点**：断崖曲线 100/200 轮（20/50 两点不可判，P-1）；synthesis 类探针短板的产品侧跟进（P-2，记忆 arc 候选）——属 0.1.7 之后的论文期工作
2. **产品完备（降位）**：TUI L4 布局可配（arc《TUI》Step 2）等 codex 对齐项
3. **0.2.0 收口**：全部增量交付后收口大版本

**版本节奏**（0.2.0 起）：小版本递增，完成即打 tag；0.2.0 收口（含全部增量）；归档三层（`plan/archive/0.2.0/0.1.x/`）。

## 编排与多轮

| 项 | 结论 |
| --- | --- |
| 诊断管道 | `Orchestrator.Execute` 返 `Outcome`（`Report` 或 `Suspension`）；`Resume` 恢复挂起；#15–#17 不变 |
| 用户侧多轮 | **已落地**：`Session.Turn` + Tower + `aruing chat`（O-1）；挂起时 Tower 入口优先 Resume |
| 正式诊断读回 | **已落地**：`RunLedger`（进程内 + 磁盘） |
| 深解 / 回灌 | **已落地**：索引卡 + 分层检索回灌 |
| 配置文件 | **已落地**：文件 → env → CLI |
| 澄清挂起 | **已落地**：`Suspension`/`Outcome` + resolve/investigate clarify + `Resume`；快照落盘 `suspended/`，跨进程恢复（重启后同会话首条回复即 Resume） |
| 会否推倒 core/tools | **否** |
| 单轮期禁止事项 | 动编排/工具/角色时仍对照笔记 `plan/archive/0.0.1/0.0.1-beta2/2026-7-22.md` §4 |

公开硬约束见 `architecture.md` #15–#20。

## 当前硬约束摘要

完整清单见 [`docs/architecture.md` 硬约束段](architecture.md#硬约束)。摘要：

- `Run` 不嵌套子实体，扁平 ID 关联
- `Query` 线索必须经 Resolver 真实确认才能成为 `Target`
- 模型输出不能冒充 `Evidence`；`Verdict` 必须引用 `Evidence`
- prompt 从文件加载（`//go:embed`），不写死代码
- 工具接口不限定读写；能力按后端 Tool + Schema 开放，授权由 `Policy`
- **#18**：不得用人为上限阉割正常产品能力；触顶用压缩 / 明确失败
- **#19**：工具输出为可导航双结构（`Summary` 投影 + `Raw` 原带）；工具只做机械格式投影不做业务判断；模型经 Summary 看全貌，按需 narrow 或 `evidence.read` drill，不被逼猜（→ arc《工具输出导航》）
- **#20**：TUI 是纯展示层（不持有业务事实、不假装 Evidence/Verdict；样式经主题 token 不硬编码；Model 预留 streaming buffer 为流式留位）（→ arc《TUI》）
- 线性 Orchestrator 是单轮临时驱动器 / 诊断升格实现；角色不私自多轮调 Tool（#15–#17）
- 编号与执行：Tool 只经 Dispatcher；各阶段 ID 经 `Factory` 发放

## 预留问题入口

详细表在笔记仓 `plan/`（含 P/L/C/S/O）。公开侧一句话：

| 编号 | 一句话 |
| --- | --- |
| L-8 | CLI 已有最小 `formatRunError`；更细分类可随配置扩展再补 |
| C-1 | ✅ env 收敛到 `internal/config`；文件化 ✅ |
| O-1 | ✅ 用户侧多轮 / 深解 / 回灌 / 澄清挂起已关 |
| R-1 | ✅ CLI 默认 Markdown，`--format json` 保留 |

更多条目与关闭条件见笔记仓 plan。
