// 对比报告分类器单测：覆盖证据来源分类、资源提取、环境严苛标记检测

package eval

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvidenceSourceClass(t *testing.T) {
	cases := []struct {
		cmd  string
		want string
	}{
		{"", ""},
		{"helm upgrade foo", ""},
		{"kubectl logs deploy/frontend -n edge --tail=50", "logs"},
		{"kubectl describe pod my-pod -n demo", "object-detail"},
		{"kubectl get events -n shop", "events"},
		{"kubectl events -n shop", "events"},
		{"kubectl get pods,events -n core", "events"},
		{"kubectl get deployment web-api -o yaml", "config"},
		// -o 的四种合法形式（pr-agent 第 N 轮发现）
		{"kubectl get deployment web-api -oyaml", "config"},
		{"kubectl get deployment web-api -o=yaml", "config"},
		{"kubectl get deployment web-api --output yaml", "config"},
		{"kubectl get deployment web-api --output=yaml", "config"},
		{"kubectl get pods -ojson", "config"},
		{"kubectl get pods --output=jsonpath={.items[0].metadata.name}", "config"},
		{"kubectl get cm app-config -n demo -o json", "config"},
		{"kubectl get secret tls-cert -n default", "config"},
		{"kubectl get configmap my-cfg", "config"},
		{"kubectl get pods -n demo -o wide", "object-state"},
		{"kubectl get pods,deploy,svc -n edge", "object-state"},
		{"kubectl get endpoints api -n core", "object-state"},
		{"kubectl api-resources", ""},
	}
	for _, tc := range cases {
		got := evidenceSourceClass(tc.cmd)
		assert.Equal(t, tc.want, got, "cmd=%q", tc.cmd)
	}
}

func TestExtractKubectlResources(t *testing.T) {
	cases := []struct {
		args string
		want []string
	}{
		{"", nil},
		{"-n demo", nil},
		{"pods -n demo", []string{"pods"}},
		{"pods,deploy,svc -n edge -o wide", []string{"pods", "deploy", "svc"}},
		{"deployment/web-api -n shop -o yaml", []string{"deployment"}},
		{"cm app-config -n demo", []string{"cm"}},
	}
	for _, tc := range cases {
		got := extractKubectlResources(tc.args)
		assert.Equal(t, tc.want, got, "args=%q", tc.args)
	}
}

func TestResourceLayerBuckets(t *testing.T) {
	cases := []struct {
		cmd  string
		want map[string]bool
	}{
		{"", map[string]bool{}},
		{"helm list", map[string]bool{}},
		{"kubectl logs deploy/api -n demo", map[string]bool{"workload": true}},
		{"kubectl describe pod -n core", map[string]bool{"workload": true}},
		{"kubectl get pods,networkpolicy -n edge", map[string]bool{"workload": true, "policy": true}},
		{"kubectl get pvc my-vol -n data", map[string]bool{"storage": true}},
		{"kubectl get resourcequota -n billing", map[string]bool{"quota": true}},
		{"kubectl api-resources", map[string]bool{}},
	}
	for _, tc := range cases {
		buckets := resourceLayerBuckets(tc.cmd)
		got := make(map[string]bool, len(buckets))
		for _, b := range buckets {
			got[b] = true
		}
		assert.Equal(t, tc.want, got, "cmd=%q", tc.cmd)
	}
}

func TestHasEnvStrictnessEvent(t *testing.T) {
	assert.False(t, hasEnvStrictnessEvent(""))
	assert.False(t, hasEnvStrictnessEvent("kubectl 输出（非表格，共 6 行）：NAME READY STATUS"))
	assert.True(t, hasEnvStrictnessEvent("kubectl 输出已完整落盘，可分页读取"))
	assert.True(t, hasEnvStrictnessEvent("返回 Forbidden: pods is forbidden"))
	assert.True(t, hasEnvStrictnessEvent("可用 evidence.read 按 offset/limit 翻页"))
	assert.True(t, hasEnvStrictnessEvent("CreateContainerConfigError: config not found"))
}

// TestExtractK 钉住文件名 K 值解析，确保 k10 不会字典序排在 k2 前面
func TestExtractK(t *testing.T) {
	cases := []struct {
		name string
		want int
	}{
		{"scenario__ours__k1__r1.json", 1},
		{"scenario__ours__k3__r2.json", 3},
		{"scenario__ours__k10__r1.json", 10},
		{"scenario__b1-serial__k8__r1.json", 8},
		{"no-k-segment.json", 0},
		{"", 0},
	}
	for _, tc := range cases {
		got := extractK(tc.name)
		assert.Equal(t, tc.want, got, "name=%q", tc.name)
	}

	// k10 must sort after k2, not before it
	names := []string{
		"scenario__ours__k10__r1.json",
		"scenario__ours__k2__r1.json",
		"scenario__ours__k1__r1.json",
	}
	sorted := make([]string, len(names))
	copy(sorted, names)
	require.Greater(t, extractK(sorted[0]), extractK(sorted[2])) // pre: k10 > k1 in original slice
	sort.Slice(sorted, func(i, j int) bool {
		ki, kj := extractK(sorted[i]), extractK(sorted[j])
		if ki != kj {
			return ki < kj
		}
		return sorted[i] < sorted[j]
	})
	assert.Equal(t, "scenario__ours__k1__r1.json", sorted[0])
	assert.Equal(t, "scenario__ours__k10__r1.json", sorted[2])
}

// TestComputeRowDecoys 钉住诱饵两列的计数语义：
// - Consulted 是 distinct 诱饵资源数，同资源多次查不重复计
// - Refuted 只计 reason 包含诱饵资源名的结论，非诱饵 refuted 不计
func TestComputeRowDecoys(t *testing.T) {
	diff := &Difficulty{
		Faults: 1, EvidenceSources: 1, Decoys: 2,
		OutputScale: OutputScalePlain, Layers: 1, SessionRounds: 1,
	}
	spec := ScenarioSpec{
		Name:           "test-scenario",
		Difficulty:     diff,
		DecoyResources: []string{"orders-api-canary", "payments-db"},
		GroundTruth: GroundTruth{
			ResourceName:   "demo-api",
			FaultSignature: []string{"bad image"},
		},
	}

	rec := RunRecord{
		Completed: true,
		ToolCalls: []ToolCallEntry{
			// same decoy queried twice → should count as 1, not 2
			{EvidenceID: "e1", Command: "kubectl get deploy orders-api-canary -n demo"},
			{EvidenceID: "e2", Command: "kubectl get deploy orders-api-canary -o yaml"},
			// second decoy queried once → +1
			{EvidenceID: "e3", Command: "kubectl get deploy payments-db -n demo"},
			// non-decoy tool call → not counted
			{EvidenceID: "e4", Command: "kubectl get deploy demo-api -n demo"},
		},
		RootCauses: []RootCauseEntry{
			// refuted + evidence + reason names a decoy → counted
			{Result: "refuted", EvidenceIDs: []string{"e1"}, Reason: "orders-api-canary image is correct"},
			// refuted + evidence but reason names no decoy → NOT counted
			{Result: "refuted", EvidenceIDs: []string{"e4"}, Reason: "resource quota not exceeded"},
			// refuted but no evidence → NOT counted
			{Result: "refuted", EvidenceIDs: []string{}, Reason: "payments-db not relevant"},
		},
	}

	row := computeRow(spec, rec, JudgeResult{})
	assert.Equal(t, 2, row.ActualDecoysConsulted, "distinct decoys consulted")
	assert.Equal(t, 1, row.ActualDecoysRefuted, "decoy-named refuted conclusions with evidence")
}
