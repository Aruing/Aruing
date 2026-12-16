# Aruing

[English](README.md) | [中文](README.zh-CN.md)

[![CI](https://github.com/Aruing/aruing/actions/workflows/pr-check.yml/badge.svg)](https://github.com/Aruing/aruing/actions/workflows/pr-check.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/go-1.26-00ADD8.svg)](go.mod)

**一个用工具和证据回答的 Kubernetes 运维 agent——不靠感觉。**

自然语言提问。agent 推理、调用集群工具取真实证据、形成假设；需要根因时，强制走证据裁决链——每条结论可追溯。

## 为什么是 agent（不是 chatbot）

| 层 | 做什么 |
| --- | --- |
| **智能基线** | 观察 → 思考 → **调工具** → 观察 → 回答。「集群装了什么」「这个服务怎么配的」这类问题都基于实时集群数据作答。 |
| **诊断专长** | 根因类提问升格为正式管道：假设 → 任务 → **Evidence** → **Verdict**（必须引用 Evidence）→ **Report**。没有「我觉得是 X」——只有带工具痕迹的结论。 |
| **多轮对话** | 同会话追问；会话与诊断记录落盘（默认 `~/.aruing/data`），重启不丢——`aruing chat --session <id>` 跨进程续聊；既往正式诊断可按 `RunID` 深读细解，不编造证据。`aruing run` 同样建单轮会话，报告可同法续聊追问。 |

工具经共享 **Registry / Dispatcher**（shell-less kubectl 后端 + 授权 Policy）。模型输出永远不冒充 Evidence。

![Aruing 行内对话诊断 crashloop Pod](docs/assets/example.png)

## 当前阶段

**`0.1.7` —— 能力加固批（已完成，tag v0.1.7）。** 十六个故障场景与六维难度评分、OTel span 旁路、`aruing compare` 理论 vs 实际对比、代码健康整理。最新发布：[`v0.1.7`](https://github.com/Aruing/Aruing/releases/tag/v0.1.7)（2026-12-16）。实时路线图与工作单元见 [`docs/project-state.md`](docs/project-state.md)。

⚠️ 当前仅支持简单试用 / 测试——未达生产可用。

## 核心数据流

```
Run → Query → Target → Hypothesis → Task → Evidence → Verdict → Report
```

- **Run** —— 一次诊断单元  
- **Query / Node / Edge** —— 问题中未经核实的线索  
- **Target** —— 在真实集群中确认过的对象  
- **Hypothesis** —— 待证据验证的候选原因  
- **Evidence** —— 工具实际执行的记录（唯一可信事实源）  
- **Verdict** —— 只能来自 Evidence  
- **Report** —— 引用 Verdict + Evidence；不编造  

## 环境要求

| 依赖 | 说明 |
| --- | --- |
| Go 1.26+ | 仅构建需要 |
| kubectl | 集群访问；路径自动探测或设 `tools.kubectl_path` |
| LLM（OpenAI 兼容） | 任意 base URL + 模型；`run` / `chat` 必需 |
| Docker + kind | 可选——仅可复现故障场景需要 |

## 安装

一行命令（安装最新 Release 到 `~/.aruing/bin`，带 sha256 校验）：

```bash
# macOS / Linux
curl -fsSL https://raw.githubusercontent.com/Aruing/Aruing/main/scripts/install.sh | bash
```

```powershell
# Windows（PowerShell）—— experimental：基础命令已验证；交互式 `chat` TUI 未在真实 Windows 终端验证
irm https://raw.githubusercontent.com/Aruing/Aruing/main/scripts/install.ps1 | iex
```

或经 npm 安装（安装时解析平台二进制，按 release 校验和验证）：

```bash
npm i -g @aruing/aruing
```

`~/.aruing/bin` 不在 PATH 时安装器会打印需追加的那一行。从源码安装：`go install github.com/Aruing/Aruing/cmd/aruing@latest` 或 `make build`（源码构建版本号为 dev 且无法自更新；需要可升级安装请用安装脚本）。

后续升级用 `aruing update`（自 GitHub Releases 自更新，带校验和验证）。npm 安装的请用 `npm update -g @aruing/aruing`。

首次使用？用交互式向导配置大模型（写入用户级配置文件，保存前做连通测试）：

```bash
aruing connect
```

## 快速开始

```bash
make build              # 构建 cmd/aruing
make test               # 全部测试
make check              # 完整 CI（test-ci + vet + lint + fmt + tidy + vuln）

cp aruing.example.yaml playground/config.yaml   # 填 llm.*（已 gitignore）
./bin/aruing run --config playground/config.yaml why is demo-api in default unreachable
./bin/aruing chat --config playground/config.yaml hello   # 交互式 TUI（行内模式）
```

`run` / `chat` **须 LLM 配置齐全**。优先级：CLI 旗标（如 `--verbose`、`--ui`）> 环境变量（`ARUING_*`）> YAML 文件 > 零值。配置搜索：`--config` / `ARUING_CONFIG` → `playground/config.yaml` → `$XDG_CONFIG_HOME/aruing` → `/etc/aruing`。

更多示例：

```bash
./bin/aruing run --format json why is demo-api in default unreachable
./bin/aruing chat --session sess_xxx check redis again   # 跨进程续会话（会话落盘不丢）
./bin/aruing sessions                                    # 列历史会话（纯读取，不须 LLM）
./bin/aruing chat --ui app                               # 全屏模式
```

### 终端交互（TUI）

`aruing chat` 两种模式（配置 `tui.mode` 或 `--ui`）：

- **inline**（默认）—— 终端内滚动留痕式对话，glamour 渲染 Markdown，shift+enter 软换行
- **app** —— bubbletea 全屏界面

主题：内置 `dark` / `light` / `auto`（配置 `tui.theme`）。完整定制：复制 [`tui.example.yaml`](tui.example.yaml) 并在配置中写明 `tui.theme_file` 指向它——只声明要覆盖的样式项，其余回落内置基底。

### 可复现场景（kind）

一键起、测完拆的故障集群，供手工 smoke。验收以 `chat` 为对象（见 [`scenarios/README.md`](scenarios/README.md)）：

```bash
make lab-list                                     # 已知场景 + 集群状态
make lab-up   NAME=crashloop-bad-image            # kind 集群 + 故障清单
make lab-chat NAME=crashloop-bad-image MSG="why is demo-api in demo not starting"
make lab-down NAME=crashloop-bad-image
```

当前内置十六个场景：`crashloop-bad-image`、`svc-wrong-selector`、`same-name-multi-ns`（含多轮澄清挂起 case）、`log-time-window`（证据时间窗切片）、`bigtable-fleet`（超大表全覆盖 map-reduce 分片投影；经场景级 `chat-env` 注入非默认投影方法）、`configmap-missing`（启动配置缺失）、`oom-killed`（内存超限）、`pending-nodeselector`（调度约束不满足）、`flapping-crashloop`（崩溃间隔不规律：单次 `logs` 看着正常，致命行只留在更早的重启周期），以及七个高难场景——症状与根因拉开因果距离、现场埋须证据排除的诱饵：`dual-fault-priority`（双独立真故障分主次）、`pvc-unbound`（StorageClass 缺失，Pod 与 PVC 双 Pending）、`rbac-restricted`（读 ConfigMap 被 Forbidden 导致 CreateContainerConfigError）、`shared-config-drift`（配置漂移双诱饵）、`rollout-stuck`（探针端口抄错 + HPA 顺口凶手）、`quota-vs-scheduler`（配额拒绝 vs nodeSelector 诱饵）、`netpol-misfire`（跨 ns 网络策略标签错配，数据面模拟；高难判定口径见 `scenarios/README.md`）。每场景随附 `probe.yaml`（脚本化长会话素材，基准 probe 维消费）。`lab-chat` / `lab-kube` 自动注入 KUBECONFIG（无需手动 export）。不进 `make test` / CI；本地需 Docker + kind + kubectl。

### 配置与本地 LLM

完整参考：[`aruing.example.yaml`](aruing.example.yaml)（含注释：llm / tools / tui / debug）。环境变量兜底：[`.env.example`](.env.example)，配 `make run-llm` / `make print-env`（Make source `.env`；二进制本身不解析该文件）。

### 可观测性（可选）

Tracing 默认**关闭**——无网络调用、无性能开销。在配置文件中加入 `telemetry` 段即可启用，向任意 OTLP gRPC 后端导出 span：

```yaml
telemetry:
  enabled: true
  endpoint: localhost:4317   # OTLP gRPC 端点
  insecure: true             # 本地后端不需要 TLS
  service_name: aruing       # 可选；这是默认值
```

本地查看推荐 [Arize Phoenix](https://github.com/Arize-ai/phoenix)，开箱即用：

```bash
pip install arize-phoenix
phoenix serve   # OTLP 接收端监听 :4317，Web UI 在 :6006
```

任何兼容 OTLP gRPC 的后端均可接入（Jaeger、Grafana Tempo、Honeycomb 等）。`Evidence.Raw` 与 `Evidence.Summary` 不会被导出。

## 约束（摘要）

- 线索未经集群真实确认不得成为 `Target`；模型输出 ≠ Evidence；Verdict 必须引用 Evidence
- 不得用人为上限阉割正常能力：超预算 → 压缩，不静默丢弃（#18）
- 工具只经 Dispatcher + Policy；`run` → Orchestrator，`chat` → Session.Turn + Tower

完整清单：[`docs/architecture.md`](docs/architecture.md#硬约束)（含 #15–#20）。

## 文档

| 路径 | 内容 |
| --- | --- |
| [`docs/architecture.md`](docs/architecture.md) | 架构事实：模块、数据模型、信任边界、硬约束 |
| [`docs/project-state.md`](docs/project-state.md) | 阶段、工作单元、下一步 |
| [`docs/README.md`](docs/README.md) | docs/ 与私人笔记目录的分工 |
| [`scenarios/README.md`](scenarios/README.md) | kind 故障场景：用法、cases 协议、验收 |
| [`docs/benchmark.md`](docs/benchmark.md) | 评测基准：复现手册（依赖、步骤、参数、产物与开源清洗） |
| [`aruing.example.yaml`](aruing.example.yaml) / [`tui.example.yaml`](tui.example.yaml) | 带注释的配置 / 主题参考 |
| [`docs/skills/`](docs/skills) | 项目级 skill（文档/测试/注释规范、PR 描述、里程碑收尾、全量自检、真集群测试纪律、回顾审计） |
| [`AGENTS.md`](AGENTS.md) | AI 工具约定 / skill 安装 |
| [`CONTRIBUTING.md`](CONTRIBUTING.md) | 参与贡献：环境、PR 规则、验证要求 |

更长的设计笔记在私人笔记仓 `aruing-note`（仅维护者）。
