// 会话历史压缩原语：存储层全量历史为权威源，注入视图按预算分层压缩
// （L0 单条截断预览 / L1 折叠旧轮 / L2 交接摘要），禁止按固定条数静默截断
// 调用方为 tier-aware 组装器（assembler.go）：组装策略在彼处，本文件只提供原语
// L2 摘要依赖客户端；客户端为空时调用方走 L0/L1 降级路径（单测与无大模型路径）
package agent

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Aruing/Aruing/internal/llm"
	"github.com/Aruing/Aruing/internal/session"
)

//go:embed prompts/compact.md
var compactPromptTemplate string

const (
	// 用户侧载荷默认词元预算（估算单位）；预留系统提示、工具说明与输出
	defaultTowerContextBudgetTokens = 24_000
	// 单条消息正文超过此估算则浅层截断预览（完整仍在存储层）
	defaultMaxMessageContentTokens = 4_000
	// 浅层截断后保留的估算词元上限（预览窗口）
	defaultTruncatedPreviewTokens = 800
)

// 写入提示词的精简历史项
// 字段可能经压缩折叠或截断；完整原文仍在存储层
type towerHistMsg struct {
	// 消息角色（用户或助手）
	Role string `json:"role"`
	// 消息正文（可能经压缩折叠或截断）
	Content string `json:"content"`
	// 可选展示模式（基线、诊断或检查点）
	Mode string `json:"mode,omitempty"`
	// 可选关联诊断运行编号
	RunID string `json:"runId,omitempty"`
}

// 会话内既有诊断摘要，供解释路径引用
// 无条数上限，体积由预算统一治理
type towerPriorDiagnostic struct {
	// 诊断运行编号
	RunID string `json:"run_id"`
	// 该助手消息正文（已落库的诊断摘要）
	Summary string `json:"summary"`
}

// 一轮应答的模型侧上下文视图
// 深层压缩时附带可落库的检查点正文
type towerContextView struct {
	// 注入历史字段的消息列表
	Hist []towerHistMsg
	// 注入先前诊断字段的诊断摘要
	Priors []towerPriorDiagnostic
	// 深层压缩交接摘要；非空时会话轮次写入检查点消息
	CheckpointContent string
}

// 深层压缩调用结构化生成时的输出
type compactLLMOutput struct {
	// 接续摘要正文
	Summary string `json:"summary"`
	// 旧段中出现的诊断运行编号
	RunIDs []string `json:"run_ids"`
	// 未决问题列表
	OpenQuestions []string `json:"open_questions"`
}

// 按字符近似估算文本占用的词元，非精确计费
// 约四个字符单元计一词元，仅用于预算比较
func estimateTokens(s string) int {
	n := utf8.RuneCountInString(s)
	if n == 0 {
		return 0
	}
	return (n + 3) / 4
}

// 估算历史列表的词元总量（含角色等字段开销）
func estimateHistTokens(msgs []towerHistMsg) int {
	total := 0
	for _, m := range msgs {
		total += estimateTokens(m.Role) + estimateTokens(m.Content) +
			estimateTokens(m.Mode) + estimateTokens(m.RunID) + 8
	}
	return total
}

// 估算先前诊断列表的词元总量
func estimatePriorTokens(priors []towerPriorDiagnostic) int {
	total := 0
	for _, p := range priors {
		total += estimateTokens(p.RunID) + estimateTokens(p.Summary) + 8
	}
	return total
}

// 从全量历史提取诊断助手消息，无条数上限
// 检查点不进先前诊断；须有诊断模式或非空运行编号
func extractPriorDiagnostics(history []session.Message) []towerPriorDiagnostic {
	out := make([]towerPriorDiagnostic, 0)
	for _, m := range history {
		if m.Role != session.RoleAssistant {
			continue
		}
		if m.Mode == session.ModeCheckpoint {
			continue
		}
		if m.Mode != session.ModeDiagnostic && strings.TrimSpace(m.RunID) == "" {
			continue
		}
		runID := strings.TrimSpace(m.RunID)
		summary := strings.TrimSpace(m.Content)
		if runID == "" && summary == "" {
			continue
		}
		out = append(out, towerPriorDiagnostic{RunID: runID, Summary: summary})
	}
	return out
}

// 将全量历史转为历史消息视图，不做条数截断
func messagesToHist(history []session.Message) []towerHistMsg {
	msgs := make([]towerHistMsg, 0, len(history))
	for _, m := range history {
		msgs = append(msgs, towerHistMsg{
			Role:    m.Role,
			Content: m.Content,
			Mode:    m.Mode,
			RunID:   m.RunID,
		})
	}
	return msgs
}

// 从已压缩的历史重生先前诊断，规则与从全量历史提取一致
// 额外跳过折叠行，避免把骨架摘要当诊断结论
func extractPriorFromHist(hist []towerHistMsg) []towerPriorDiagnostic {
	out := make([]towerPriorDiagnostic, 0)
	for _, m := range hist {
		if m.Role != session.RoleAssistant {
			continue
		}
		if m.Mode == session.ModeCheckpoint {
			continue
		}
		if m.Mode != session.ModeDiagnostic && strings.TrimSpace(m.RunID) == "" {
			continue
		}
		if strings.HasPrefix(m.Content, "[folded]") {
			continue
		}
		runID := strings.TrimSpace(m.RunID)
		summary := strings.TrimSpace(m.Content)
		if runID == "" && summary == "" {
			continue
		}
		out = append(out, towerPriorDiagnostic{RunID: runID, Summary: summary})
	}
	return out
}

// 判断是否为正式诊断助手消息（诊断模式或带运行编号）
// 检查点不算诊断消息
func isDiagnosticHist(m towerHistMsg) bool {
	if m.Mode == session.ModeCheckpoint {
		return false
	}
	return m.Role == session.RoleAssistant &&
		(m.Mode == session.ModeDiagnostic || strings.TrimSpace(m.RunID) != "")
}

// 浅层：单条正文超长则截断并标注截断
// 完整正文仍在存储层，此处只改注入模型的视图
func compactL0(hist []towerHistMsg, maxMsgTokens, previewTokens int) []towerHistMsg {
	out := make([]towerHistMsg, len(hist))
	copy(out, hist)
	for i := range out {
		if estimateTokens(out[i].Content) <= maxMsgTokens {
			continue
		}
		out[i].Content = truncateContentPreview(out[i].Content, previewTokens)
	}
	return out
}

// 按预览词元上限截断正文，并附截断标记说明存储层仍全量
// 截断有损，出口过 C1：预览缺失的地址以 [addr_refs] 行补附，锦点不随截断丢失
func truncateContentPreview(content string, previewTokens int) string {
	runes := []rune(content)
	// 预览词元乘四约等于字符数，与估算对齐
	maxRunes := previewTokens * 4
	if maxRunes <= 0 {
		maxRunes = 200
	}
	if len(runes) <= maxRunes {
		return content
	}
	preview := string(runes[:maxRunes]) + fmt.Sprintf(
		"\n…[truncated, full message retained in store; shown %d/%d runes]",
		maxRunes, len(runes))
	return ensureAddrCoverage(content, preview, nil)
}

// 中层：从最旧开始折叠非诊断消息，尽量保留诊断全文
// 无法再压仍超预算时停止；存储层仍全量
func compactL1(hist []towerHistMsg, budgetTokens int, _ []towerPriorDiagnostic) []towerHistMsg {
	if len(hist) == 0 {
		return hist
	}
	out := make([]towerHistMsg, len(hist))
	copy(out, hist)

	// 有限轮次避免异常输入下死循环
	const maxPasses = 10_000
	for pass := 0; pass < maxPasses && estimateHistTokens(out) > budgetTokens; pass++ {
		// 优先折叠最旧非诊断（含检查点），诊断尽量不折叠
		if idx := firstUnfoldedNonDiagnostic(out); idx >= 0 {
			out[idx].Content = foldLine(out[idx])
			continue
		}
		// 再截最旧未截诊断
		if idx := firstUntruncatedDiagnostic(out); idx >= 0 {
			prev := out[idx].Content
			out[idx].Content = truncateContentPreview(prev, defaultTruncatedPreviewTokens/2)
			if out[idx].Content == prev {
				// 已无法再缩：强制标记，避免死循环
				out[idx].Content = forceCompactMark(prev)
			}
			continue
		}
		// 无可折可截
		break
	}
	return out
}

// 返回最旧尚未折叠的非诊断下标；检查点视为可折叠
// 无候选时返回负一
func firstUnfoldedNonDiagnostic(hist []towerHistMsg) int {
	for i, m := range hist {
		if isDiagnosticHist(m) {
			continue
		}
		if strings.HasPrefix(m.Content, "[folded]") {
			continue
		}
		return i
	}
	return -1
}

// 返回最旧尚未截断或折叠的诊断消息下标
// 无候选时返回负一
func firstUntruncatedDiagnostic(hist []towerHistMsg) int {
	for i, m := range hist {
		if !isDiagnosticHist(m) {
			continue
		}
		if strings.Contains(m.Content, "[truncated") || strings.HasPrefix(m.Content, "[folded]") {
			continue
		}
		return i
	}
	return -1
}

// 在已无法按预览窗口再缩时打截断标记，防止中层压缩死循环
// 出口过 C1：极限压缩后地址仍以 [addr_refs] 补附保留
func forceCompactMark(content string) string {
	runes := []rune(strings.TrimSpace(content))
	const n = 40
	var marked string
	if len(runes) > n {
		marked = string(runes[:n]) + "…[truncated, full message retained in store]"
	} else if content == "" {
		marked = "[truncated, full message retained in store]"
	} else {
		marked = content + "\n…[truncated, full message retained in store]"
	}
	return ensureAddrCoverage(content, marked, nil)
}

// 将单条消息压成一行折叠骨架，保留角色、模式、运行编号与短预览
// 折叠有损，出口过 C1：骨架之外再补正文中的 ID 族地址（runId 字段之外 e_ 等不丢）
func foldLine(m towerHistMsg) string {
	preview := strings.TrimSpace(m.Content)
	runes := []rune(preview)
	if len(runes) > 80 {
		preview = string(runes[:80]) + "…"
	}
	mode := m.Mode
	if mode == "" {
		mode = "-"
	}
	runID := m.RunID
	if runID == "" {
		runID = "-"
	}
	line := fmt.Sprintf("[folded] %s mode=%s runId=%s | %s", m.Role, mode, runID, preview)
	return ensureAddrCoverage(m.Content, line, nil)
}

// 把深层压缩结构化输出格式化为可落库的检查点正文
func formatCheckpointContent(summary compactLLMOutput) string {
	var b strings.Builder
	b.WriteString("[checkpoint] session handoff summary\n")
	b.WriteString(strings.TrimSpace(summary.Summary))
	if len(summary.RunIDs) > 0 {
		b.WriteString("\nrun_ids: ")
		b.WriteString(strings.Join(summary.RunIDs, ", "))
	}
	if len(summary.OpenQuestions) > 0 {
		b.WriteString("\nopen_questions: ")
		b.WriteString(strings.Join(summary.OpenQuestions, "; "))
	}
	return b.String()
}

// 调用大模型对旧段生成交接摘要
// 序列化前对单条再压预览，避免深层请求本身爆窗；摘要为空时规则回退
func generateHandoffSummary(
	ctx context.Context,
	client llm.Client,
	oldSeg []towerHistMsg,
) (compactLLMOutput, error) {
	// 旧段可能很大：先浅层压单条，控制深层请求体积
	seg := compactL0(oldSeg, defaultMaxMessageContentTokens, defaultTruncatedPreviewTokens)
	raw, err := json.Marshal(struct {
		Messages []towerHistMsg `json:"messages"`
	}{Messages: seg})
	if err != nil {
		return compactLLMOutput{}, fmt.Errorf("compact marshal: %w", err)
	}

	var out compactLLMOutput
	if gErr := client.GenerateJSON(ctx, llm.Request{
		System: compactPromptTemplate,
		User:   string(raw),
	}, &out); gErr != nil {
		return compactLLMOutput{}, fmt.Errorf("compact summary: %w", gErr)
	}
	if strings.TrimSpace(out.Summary) == "" {
		// 模型空摘要时用规则骨架，避免整轮应答失败
		out.Summary = fallbackHandoffSummary(oldSeg)
		out.RunIDs = collectRunIDs(oldSeg)
	}
	if out.RunIDs == nil {
		out.RunIDs = []string{}
	}
	if out.OpenQuestions == nil {
		out.OpenQuestions = []string{}
	}
	return out, nil
}

// 从历史中按出现顺序收集去重后的运行编号
func collectRunIDs(hist []towerHistMsg) []string {
	seen := make(map[string]struct{})
	var ids []string
	for _, m := range hist {
		id := strings.TrimSpace(m.RunID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

// 模型摘要为空时的规则回退：拼诊断要点骨架，保证检查点非空
func fallbackHandoffSummary(hist []towerHistMsg) string {
	var parts []string
	for _, m := range hist {
		if !isDiagnosticHist(m) {
			continue
		}
		line := strings.TrimSpace(m.Content)
		runes := []rune(line)
		if len(runes) > 120 {
			line = string(runes[:120]) + "…"
		}
		if m.RunID != "" {
			parts = append(parts, fmt.Sprintf("run %s: %s", m.RunID, line))
		} else {
			parts = append(parts, line)
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("Earlier conversation (%d messages) compacted; full history retained in store.", len(hist))
	}
	return "Prior diagnostics: " + strings.Join(parts, " | ")
}
