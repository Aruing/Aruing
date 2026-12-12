package config

import "testing"

// 记忆组装段：env 读取与文件同字段
func TestLoadFromMemoryEnv(t *testing.T) {
	cfg := LoadFrom(func(k string) string {
		switch k {
		case "ARUING_AGENT_MEMORY_METHOD":
			return "ours"
		default:
			return ""
		}
	})
	if cfg.Agent.Memory.Method != "ours" {
		t.Fatalf("method: %q", cfg.Agent.Memory.Method)
	}
}

// env 查找风格覆盖：仅非空覆盖
func TestMergeEnvLookupMemory(t *testing.T) {
	base := Config{}
	base.Agent.Memory.Method = "ours"

	out := MergeEnvLookup(base, func(k string) (string, bool) {
		switch k {
		case "ARUING_AGENT_MEMORY_METHOD":
			return "", true // 空串不覆盖
		default:
			return "", false
		}
	})
	if out.Agent.Memory.Method != "ours" {
		t.Fatalf("merge must keep base on empty: %+v", out.Agent.Memory)
	}
}
