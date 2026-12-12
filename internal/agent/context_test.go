package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Aruing/Aruing/internal/session"
)

// 短消息远超原最近二十条时，预算内应全量进载荷，禁止按固定条数截断
func TestTowerPayloadHistory(t *testing.T) {
	history := make([]session.Message, 0, 30)
	for i := 0; i < 30; i++ {
		history = append(history, session.Message{
			Role:    session.RoleUser,
			Content: "msg",
		})
	}
	// 短消息全量在预算内：assembler 直接返回完整历史，不压缩
	view := towerContextView{Hist: messagesToHist(history), Priors: extractPriorDiagnostics(history)}
	raw, err := buildTowerUserPayload(session.RespondInput{
		UserText: "hi",
		History:  history,
	}, view, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	var p struct {
		History []towerHistMsg `json:"history"`
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(p.History) != 30 {
		t.Fatalf("history len: got %d want 30 (no last-N)", len(p.History))
	}
}

// 载荷可注入集群资源；空列表省略
func TestTowerPayloadClusterResources(t *testing.T) {
	view := towerContextView{}
	with, err := buildTowerUserPayload(session.RespondInput{UserText: "hi"}, view, nil, nil, nil, []ClusterResource{
		{Name: "ingressroutes", Kind: "IngressRoute", Namespaced: true, APIGroup: "traefik.io"},
	}, nil)
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	if !strings.Contains(with, "IngressRoute") || !strings.Contains(with, `"cluster_resources"`) {
		t.Fatalf("want cluster_resources with IngressRoute: %s", with)
	}
	without, err := buildTowerUserPayload(session.RespondInput{UserText: "hi"}, view, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("payload empty: %v", err)
	}
	if strings.Contains(without, `"cluster_resources"`) {
		t.Fatalf("empty resources must omit field: %s", without)
	}
}

// 既往诊断只收录诊断助手消息，不含基线闲聊
func TestTowerPayloadPrior(t *testing.T) {
	history := []session.Message{
		{Role: session.RoleUser, Content: "查 demo-api"},
		{
			Role:    session.RoleAssistant,
			Content: "根因：镜像拉取失败",
			Mode:    session.ModeDiagnostic,
			RunID:   "run_1",
		},
		{Role: session.RoleUser, Content: "谢谢"},
		{
			Role:    session.RoleAssistant,
			Content: "不客气",
			Mode:    session.ModeBaseline,
		},
	}
	view := towerContextView{
		Hist:   messagesToHist(history),
		Priors: extractPriorDiagnostics(history),
	}
	raw, err := buildTowerUserPayload(session.RespondInput{
		UserText: "为什么上次那么判断",
		History:  history,
	}, view, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	var p struct {
		Prior []towerPriorDiagnostic `json:"prior_diagnostics"`
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(p.Prior) != 1 {
		t.Fatalf("prior: got %d want 1", len(p.Prior))
	}
	if p.Prior[0].RunID != "run_1" || !strings.Contains(p.Prior[0].Summary, "镜像") {
		t.Fatalf("prior: %+v", p.Prior[0])
	}
}

// 零级压缩对超长单条打截断标记，体积须小于原文
func TestCompactL0(t *testing.T) {
	long := strings.Repeat("字", 5000)
	hist := []towerHistMsg{{
		Role:    session.RoleAssistant,
		Content: long,
		Mode:    session.ModeDiagnostic,
		RunID:   "run_x",
	}}
	out := compactL0(hist, 100, 40)
	if estimateTokens(out[0].Content) >= estimateTokens(long) {
		t.Fatal("expected truncation")
	}
	if !strings.Contains(out[0].Content, "truncated") {
		n := min(80, len(out[0].Content))
		t.Fatalf("want truncated marker, got %q", out[0].Content[:n])
	}
}

// 一级压缩优先折叠非诊断；带运行编号的诊断不得当非诊断折叠
func TestCompactL1(t *testing.T) {
	hist := []towerHistMsg{
		{Role: session.RoleUser, Content: "闲聊很长" + strings.Repeat("x", 200)},
		{Role: session.RoleAssistant, Content: "闲聊答", Mode: session.ModeBaseline},
		{
			Role:    session.RoleAssistant,
			Content: "诊断结论要点",
			Mode:    session.ModeDiagnostic,
			RunID:   "run_keep",
		},
	}
	// 中等偏紧预算：应先折非诊断
	out := compactL1(hist, 80, nil)
	folded := 0
	for _, m := range out {
		if strings.HasPrefix(m.Content, "[folded]") {
			folded++
		}
	}
	if folded == 0 {
		t.Fatalf("expected non-diagnostic fold, got %+v", out)
	}
	var diag *towerHistMsg
	for i := range out {
		if out[i].RunID == "run_keep" {
			diag = &out[i]
			break
		}
	}
	if diag == nil {
		t.Fatal("diagnostic message missing")
	} else if strings.HasPrefix(diag.Content, "[folded]") {
		t.Fatal("diagnostic should not be folded as non-diagnostic")
	}
}

// 检查点消息不得进入既往诊断
func TestExtractPriorCheckpoint(t *testing.T) {
	history := []session.Message{
		{
			Role:    session.RoleAssistant,
			Mode:    session.ModeCheckpoint,
			Content: "[checkpoint] old",
		},
		{
			Role:    session.RoleAssistant,
			Mode:    session.ModeDiagnostic,
			RunID:   "run_1",
			Content: "结论",
		},
	}
	priors := extractPriorDiagnostics(history)
	if len(priors) != 1 || priors[0].RunID != "run_1" {
		t.Fatalf("priors: %+v", priors)
	}
}
