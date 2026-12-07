// 编排器挂起快照的存取与深拷贝：进程内索引、跨进程导入导出、各阶段挂起入口与状态克隆
// 接口与行为零改动，纯同包文件拆分（code-health S-1）

package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Aruing/Aruing/internal/core"
)

// 把快照存入挂起索引并标记运行状态为等待用户（各阶段挂起的共用入口）
func (o *Orchestrator) putSuspendedRun(snap *SuspensionSnapshot) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.suspended == nil {
		o.suspended = make(map[string]*SuspensionSnapshot)
	}
	snap.Run.Status = core.RunStatusWaitingUser
	o.suspended[snap.Run.ID] = snap
}

// 查找会话内挂起运行编号；无则空串
// 约定单会话至多一条挂起；多条时取 map 遍历首个（进程内极少并发挂起）
func (o *Orchestrator) FindSuspended(sessionID string) string {
	if o == nil || strings.TrimSpace(sessionID) == "" {
		return ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for id, snap := range o.suspended {
		if snap != nil && snap.Run.SessionID == sessionID {
			return id
		}
	}
	return ""
}

// 导出挂起快照的序列化载荷：跨进程持久化用（挂起不因重启丢失）
// 深拷贝后序列化，载荷与进程内状态不共享底层数组；runID 不存在时明确报错
func (o *Orchestrator) ExportSuspended(runID string) ([]byte, error) {
	if o == nil {
		return nil, errors.New("export suspended: orchestrator is nil")
	}
	if strings.TrimSpace(runID) == "" {
		return nil, errors.New("export suspended: run id is required")
	}
	o.mu.Lock()
	snap, ok := o.suspended[runID]
	o.mu.Unlock()
	if !ok || snap == nil {
		return nil, fmt.Errorf("export suspended: no suspended run %q", runID)
	}
	b, err := json.Marshal(cloneSuspensionSnapshot(snap))
	if err != nil {
		return nil, fmt.Errorf("export suspended %s: %w", runID, err)
	}
	return b, nil
}

// 导入快照载荷回进程内挂起索引：跨进程恢复（Tower 轮首自盘恢复路径）
// 校验版本、编号与阶段后归位（幂等覆盖）；坏载荷明确报错，降级策略归调用方
func (o *Orchestrator) ImportSuspended(payload []byte) error {
	if o == nil {
		return errors.New("import suspended: orchestrator is nil")
	}
	var snap SuspensionSnapshot
	if err := json.Unmarshal(payload, &snap); err != nil {
		return fmt.Errorf("import suspended: %w", err)
	}
	if snap.V != suspensionSnapshotVersion {
		return fmt.Errorf("import suspended: unsupported snapshot version %d (want %d)", snap.V, suspensionSnapshotVersion)
	}
	if strings.TrimSpace(snap.Run.ID) == "" {
		return errors.New("import suspended: run id is required")
	}
	switch snap.Stage {
	case core.StageResolve, core.StageInvestigate:
	default:
		return fmt.Errorf("import suspended: unknown suspension stage %q", snap.Stage)
	}
	o.putSuspendedRun(&snap)
	return nil
}

// 存入定位阶段挂起快照并标记运行状态为等待用户；深拷贝定位状态避免污染
func (o *Orchestrator) putResolveSuspended(run core.Run, query core.Query, clarify ClarifyRequest, state ResolveState) {
	snap := &SuspensionSnapshot{
		V:       suspensionSnapshotVersion,
		Run:     run,
		Query:   query,
		Stage:   core.StageResolve,
		Resolve: cloneResolveState(state),
		Clarify: ClarifyRequest{
			Question: clarify.Question,
			Options:  slices.Clone(clarify.Options),
		},
	}
	o.putSuspendedRun(snap)
}

// 存入调查阶段挂起快照；深拷贝调查状态并携带侦察产物（保留进度续跑，Resume 派发见 StageInvestigate case）
func (o *Orchestrator) putInvestigateSuspended(run core.Run, query core.Query, clarify ClarifyRequest, state InvestigateState, recon *ReconResult) {
	snap := &SuspensionSnapshot{
		V:           suspensionSnapshotVersion,
		Run:         run,
		Query:       query,
		Stage:       core.StageInvestigate,
		Investigate: cloneInvestigateState(state),
		Recon:       recon,
		Clarify: ClarifyRequest{
			Question: clarify.Question,
			Options:  slices.Clone(clarify.Options),
		},
	}
	o.putSuspendedRun(snap)
}

// 取出并删除挂起快照；不存在时返回 false，调用方据此报错或降级
func (o *Orchestrator) takeSuspended(runID string) (*SuspensionSnapshot, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.suspended == nil {
		return nil, false
	}
	snap, ok := o.suspended[runID]
	if !ok {
		return nil, false
	}
	delete(o.suspended, runID)
	return snap, true
}

// 复制定位状态中的切片字段，避免挂起快照与进行中状态共享底层数组
func cloneResolveState(state ResolveState) ResolveState {
	return ResolveState{
		Query:          state.Query,
		Tasks:          slices.Clone(state.Tasks),
		Evidence:       slices.Clone(state.Evidence),
		Round:          state.Round,
		MaxRounds:      state.MaxRounds,
		Clarifications: slices.Clone(state.Clarifications),
	}
}

// 复制调查状态中的切片字段，避免挂起快照与进行中状态共享底层数组
func cloneInvestigateState(state InvestigateState) InvestigateState {
	cloned := InvestigateState{
		Targets:        slices.Clone(state.Targets),
		Hypotheses:     slices.Clone(state.Hypotheses),
		Tasks:          slices.Clone(state.Tasks),
		Evidence:       slices.Clone(state.Evidence),
		Verdicts:       slices.Clone(state.Verdicts),
		Round:          state.Round,
		MaxRounds:      state.MaxRounds,
		Clarifications: slices.Clone(state.Clarifications),
	}
	if len(state.Trace) > 0 {
		cloned.Trace = make([]DecisionTraceEntry, len(state.Trace))
		copy(cloned.Trace, state.Trace)
		for i := range cloned.Trace {
			cloned.Trace[i].Scores = slices.Clone(cloned.Trace[i].Scores)
			cloned.Trace[i].BeliefBefore = slices.Clone(cloned.Trace[i].BeliefBefore)
			cloned.Trace[i].BeliefAfter = slices.Clone(cloned.Trace[i].BeliefAfter)
		}
	}
	if state.Acquire != nil {
		acq := cloneAcquireState(*state.Acquire)
		cloned.Acquire = &acq
	}
	return cloned
}

// 深拷贝整张挂起快照：导出载荷与进程内状态不共享底层数组
// （V 归一为当前版本；侦察产物与澄清请求一并拷贝）
func cloneSuspensionSnapshot(snap *SuspensionSnapshot) SuspensionSnapshot {
	return SuspensionSnapshot{
		V:           suspensionSnapshotVersion,
		Run:         snap.Run,
		Query:       snap.Query,
		Stage:       snap.Stage,
		Resolve:     cloneResolveState(snap.Resolve),
		Investigate: cloneInvestigateState(snap.Investigate),
		Recon:       cloneReconResult(snap.Recon),
		Clarify: ClarifyRequest{
			Question: snap.Clarify.Question,
			Options:  slices.Clone(snap.Clarify.Options),
		},
	}
}

// 深拷贝侦察产物：证据值拷贝 + 资源清单切片拷贝
func cloneReconResult(r *ReconResult) *ReconResult {
	if r == nil {
		return nil
	}
	cloned := *r
	if r.Evidence != nil {
		ev := *r.Evidence
		cloned.Evidence = &ev
	}
	cloned.Resources = slices.Clone(r.Resources)
	return &cloned
}

// 把侦察证据插入到证据链的定位块之后、调查块之前（按发生时间顺序）
// 定位计数为定位阶段证据数量（即证据切片的前缀长度）；侦察为空时原样返回
func appendEvidence(evidence []core.Evidence, recon *core.Evidence, resolveCount int) []core.Evidence {
	if recon == nil {
		return evidence
	}
	if resolveCount > len(evidence) {
		resolveCount = len(evidence)
	}
	chain := make([]core.Evidence, 0, len(evidence)+1)
	chain = append(chain, evidence[:resolveCount]...) // 定位
	chain = append(chain, *recon)                     // 侦察
	chain = append(chain, evidence[resolveCount:]...) // 调查
	return chain
}

// 调查阶段默认规划轮数：一轮，与早期单轮行为等价
// 调高装配默认值并改多轮提示词后才真正迭代取证
