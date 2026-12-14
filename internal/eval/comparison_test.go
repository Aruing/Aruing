// 对比报告分类器单测：覆盖证据来源分类、资源提取、环境严苛标记检测

package eval

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
