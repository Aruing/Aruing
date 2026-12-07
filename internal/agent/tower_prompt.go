// 基线塔 prompt 组装：系统 prompt 构造（工具规格注入）与用户 payload 构造（历史、观察、集群资源）
// 以及工具名白名单校验和参数格式校验；均为纯组装逻辑，无 IO、无状态

package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Aruing/Aruing/internal/session"
	"github.com/Aruing/Aruing/internal/tools"
)

func buildTowerSystemPrompt(template string, specs []tools.ToolSpec) (string, error) {
	if !strings.Contains(template, "{{TOOL_SPECS}}") {
		return "", errors.New("tower prompt missing {{TOOL_SPECS}} placeholder")
	}
	type toolView struct {
		// 工具名
		Name string `json:"name"`
		// 能力描述
		Description string `json:"description"`
	}
	views := make([]toolView, 0, len(specs))
	for _, s := range specs {
		views = append(views, toolView{Name: s.Name, Description: s.Description})
	}
	raw, err := json.MarshalIndent(views, "", "  ")
	if err != nil {
		return "", fmt.Errorf("tower: marshal tool specs: %w", err)
	}
	return strings.Replace(template, "{{TOOL_SPECS}}", string(raw), 1), nil
}

// 组装用户载荷：当前句、历史视图、先前诊断摘要与索引卡、本轮观察、工具列表、可选集群资源、可选回灌窗
// 禁止按固定条数静默截断；历史超预算见记忆组装器；
// 观察原始输出见预算治理；索引卡不带 raw（深细节归回灌与 evidence.read）；
// 回灌窗仅 ours 注入（消息原文 + 证据预览条目；D1/D2 实验臂不注入）
func buildTowerUserPayload(
	in session.RespondInput,
	view towerContextView,
	priorRuns []towerPriorRunDetail,
	observations []towerObservation,
	specs []tools.ToolSpec,
	clusterResources []ClusterResource,
	rehydrated []rehydratedMsg,
) (string, error) {
	type toolItem struct {
		// 工具名
		Name string `json:"name"`
		// 描述
		Description string `json:"description"`
	}
	type payload struct {
		// 本轮用户原文
		UserText string `json:"user_text"`
		// 会话历史视图（预算内全文；超预算分层压缩）
		History []towerHistMsg `json:"history"`
		// 本会话既有诊断摘要（消息侧；无条数上限，由预算统一治理）
		PriorDiagnostics []towerPriorDiagnostic `json:"prior_diagnostics"`
		// 本会话正式诊断索引卡（诊断账本：结论加证据卡面；不带 raw）
		PriorRunDetails []towerPriorRunDetail `json:"prior_run_details"`
		// 本轮工具观察（原始输出经预算治理后的注入副本）
		Observations []towerObservation `json:"observations"`
		// 可用工具名与描述
		Tools []toolItem `json:"tools"`
		// 本集群实际可用资源类型（含自定义资源）；基线上下文，非正式证据
		ClusterResources []ClusterResource `json:"cluster_resources,omitempty"`
		// 压缩后分层检索回灌的原文窗（λ₁ 锚定或 λ₂ 兜底命中时存在；含证据原文预览条目）
		// 步骤级细节优先依据本字段，不得编造未出现的步骤
		RehydratedMessages []rehydratedMsg `json:"rehydrated_messages,omitempty"`
	}

	hist := view.Hist
	priors := view.Priors
	toolItems := make([]toolItem, 0, len(specs))
	for _, s := range specs {
		toolItems = append(toolItems, toolItem{Name: s.Name, Description: s.Description})
	}
	if observations == nil {
		observations = []towerObservation{}
	}
	// 注入副本：多观察共享预算、优先保新；超预算带截断标记（权威切片不变）
	observations = prepareTowerObservationsForPrompt(
		observations, defaultTowerObservationsBudgetTokens)
	if priors == nil {
		priors = []towerPriorDiagnostic{}
	}
	if priorRuns == nil {
		priorRuns = []towerPriorRunDetail{}
	}
	if hist == nil {
		hist = []towerHistMsg{}
	}
	if len(clusterResources) == 0 {
		clusterResources = nil
	}
	if len(rehydrated) == 0 {
		rehydrated = nil
	}

	raw, err := json.Marshal(payload{
		UserText:           in.UserText,
		History:            hist,
		PriorDiagnostics:   priors,
		PriorRunDetails:    priorRuns,
		Observations:       observations,
		Tools:              toolItems,
		ClusterResources:   clusterResources,
		RehydratedMessages: rehydrated,
	})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// 检查工具名是否在规格白名单
func towerToolNameAllowed(name string, specs []tools.ToolSpec) bool {
	for _, s := range specs {
		if s.Name == name {
			return true
		}
	}
	return false
}

// 参数须为对象或空（空表示空对象）
func validateTowerToolArguments(args json.RawMessage) error {
	if len(args) == 0 {
		return nil
	}
	trimmed := bytes.TrimSpace(args)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] != '{' {
		return errors.New("tool_call.arguments must be a JSON object")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return fmt.Errorf("tool_call.arguments: %w", err)
	}
	return nil
}
