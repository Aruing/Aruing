// 编排器跨轮状态载体：挂起快照、侦察产物、调查阶段累积状态与取证决策循环状态
// 仅数据形态定义；存取与深拷贝操作在 orchestrator_suspend.go；流程使用在 orchestrator.go

package agent

import (
	"github.com/Aruing/Aruing/internal/agent/acquire"
	"github.com/Aruing/Aruing/internal/core"
)

// 挂起运行快照：澄清后 Resume 按阶段派发重跑/续跑；进程内索引 + 跨进程序列化同一形态
// （ExportSuspended/ImportSuspended 以 JSON 载荷进出，格式版本见 V）
type SuspensionSnapshot struct {
	// 载荷格式版本；未知版本导入明确报错（升级时走迁移）
	V int `json:"v"`
	// 运行快照（含问题与会话编号）
	Run core.Run `json:"run"`
	// 解析后的问题结构，Resume 时复用避免重复解析
	Query core.Query `json:"query"`
	// 挂起阶段（resolve / investigate）；Resume 据此派发
	Stage string `json:"stage"`
	// 定位状态（任务、证据、澄清累积）；stage=resolve 时有效
	Resolve ResolveState `json:"resolve"`
	// 调查状态（猜想、任务、证据、判决、澄清累积）；stage=investigate 时有效
	Investigate InvestigateState `json:"investigate"`
	// 调查挂起前已完成的侦察产物；Resume 续跑复用（不重复侦察、不丢证据与规划上下文）
	Recon *ReconResult `json:"recon,omitempty"`
	// 最近一次澄清请求（面向用户）
	Clarify ClarifyRequest `json:"clarify"`
}

// 当前快照载荷格式版本
const suspensionSnapshotVersion = 1

// 一次集群侦察的产物：进报告链的证据（不进验证器输入）与喂规划器的资源清单
// resolveCount 为定位证据在种子中的前缀长度，完成链按此插位侦察证据
type ReconResult struct {
	// 侦察证据；可能为失败证据或 nil（未启用/未尝试）
	Evidence *core.Evidence `json:"evidence,omitempty"`
	// 解析出的资源类型清单；失败或无输出时为空
	Resources []ClusterResource `json:"resources,omitempty"`
	// 侦察证据在最终证据链中的插位（定位块之后）；resume 路径据此还原链序
	ResolveCount int `json:"resolveCount"`
}

// 调查阶段累积状态：investigateLoop 的种子与挂起快照载体，镜像 ResolveState 角色
// Resume 续跑时全量携带（保留调查进度），Round 重置（预算只计本段工具调用）
type InvestigateState struct {
	// 定位阶段已确认的目标（调查输入；Resume 续跑保留）
	Targets []core.Target `json:"targets,omitempty"`
	// 跨轮累积的候选猜想；验证器每轮拿全量重判
	Hypotheses []core.Hypothesis `json:"hypotheses,omitempty"`
	// 已登记录的取证任务
	Tasks []core.Task `json:"tasks,omitempty"`
	// 累积证据（定位种子 + 调查取证）
	Evidence []core.Evidence `json:"evidence,omitempty"`
	// 最近一轮判决；首轮为空
	Verdicts []core.Verdict `json:"verdicts,omitempty"`
	// 本段调查循环的工具调用轮计数（预算计数，挂起恢复时重置）
	Round int `json:"round"`
	// 本段调查轮数预算上限；零值由循环用默认
	MaxRounds int `json:"maxRounds"`
	// 用户澄清的累积答复（Resume 注入）
	Clarifications []string `json:"clarifications,omitempty"`
	// 取证决策循环状态（ours 路径专用；B1 路径为 nil 不参与）
	// 挂起快照整体携带，Resume 后信念与动作池连续
	Acquire *AcquireState `json:"acquire,omitempty"`
	// 已收集的决策轨迹（观测非进度，但随快照携带）：ask 挂起时存入，Resume
	// 段继续累积——否则恢复段的 defer 会用局部轨迹覆盖，挂起前历史丢失
	// （pr-agent #134 R2）；挂起轮在恢复段重跑，轮号可重复，按发生序保留
	Trace []DecisionTraceEntry `json:"trace,omitempty"`
}

// 取证决策循环的跨轮状态（ours 路径）
//
// 信念与假设列表索引对齐（Hypotheses 由循环外层持有，本结构只存信念与动作）；
// 挂起时整体进快照，Resume 续跑不重规划不丢进度
type AcquireState struct {
	// 当前信念（与循环内 hypotheses 索引对齐）
	Belief acquire.Belief `json:"belief"`
	// 未执行的候选动作池（已执行/已挂起的按名移出）
	Actions []ActionProposal `json:"actions,omitempty"`
	// 已执行过的动作名（重规划后去重，不重复执行同名动作）
	Executed []string `json:"executed,omitempty"`
	// 待答复的问用户动作（挂起时非 nil；Resume 后按答复归类更新并清空）
	Asked *ActionProposal `json:"asked,omitempty"`
}
