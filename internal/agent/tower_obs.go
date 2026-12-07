// 基线工具观察的截断与预算控制：从取证输出中按 token 预算修剪原始输出
// 多条观察共享同一总预算，从最新向前保留，超预算截断或占位（#18：不截肢）
// 仅供本轮 prompt 注入用；进程内索引全量不受影响

package agent

import (
	"encoding/json"
	"fmt"
)

func prepareTowerObservationsForPrompt(obs []towerObservation, budgetTokens int) []towerObservation {
	if len(obs) == 0 {
		return obs
	}
	if budgetTokens <= 0 {
		budgetTokens = defaultTowerObservationsBudgetTokens
	}

	// 深拷贝原始输出，避免后续截断写穿权威切片
	out := make([]towerObservation, len(obs))
	for i, o := range obs {
		out[i] = o
		out[i].RawTruncated = false
		if len(o.Raw) == 0 {
			out[i].Raw = nil
			continue
		}
		out[i].Raw = append(json.RawMessage(nil), o.Raw...)
	}

	// 从尾部（最新）向前扣减；够则全文，不够则截断预览，耗尽则占位
	remaining := budgetTokens
	for i := len(out) - 1; i >= 0; i-- {
		if len(out[i].Raw) == 0 {
			continue
		}
		cost := estimateTokens(string(out[i].Raw))
		if cost <= remaining {
			remaining -= cost
			continue
		}
		if remaining > 0 {
			out[i].Raw = truncateObservationRaw(out[i].Raw, remaining)
			out[i].RawTruncated = true
			remaining = 0
			continue
		}
		out[i].Raw = omitObservationRawForBudget()
		out[i].RawTruncated = true
	}
	return out
}

// 将超预算原始输出收成合法对象，附截断预览；完整结果仍在轮内内存
// 预算按估算单位换算为预览字符上限
func truncateObservationRaw(raw json.RawMessage, budgetTokens int) json.RawMessage {
	runes := []rune(string(raw))
	maxRunes := budgetTokens * 4
	if maxRunes <= 0 {
		maxRunes = 200
	}
	preview := string(runes)
	shown := len(runes)
	if len(runes) > maxRunes {
		preview = string(runes[:maxRunes])
		shown = maxRunes
	}
	wrapped, err := json.Marshal(struct {
		Truncated bool   `json:"truncated"`
		Preview   string `json:"preview"`
		Note      string `json:"note"`
	}{
		Truncated: true,
		Preview:   preview,
		Note: fmt.Sprintf(
			"truncated for model budget; full result retained in-turn; shown %d/%d runes",
			shown, len(runes),
		),
	})
	if err != nil {
		return json.RawMessage(`{"truncated":true,"preview":"","note":"truncate marshal failed"}`)
	}
	return wrapped
}

// 共享预算已耗尽时写入的原始输出占位对象
// 摘要与命令视图仍注入模型，完整原始输出仍在轮内内存
func omitObservationRawForBudget() json.RawMessage {
	return json.RawMessage(
		`{"truncated":true,"preview":"","note":"omitted for shared model budget; newer observations prioritized; full result retained in-turn"}`,
	)
}

// 将提示词中的工具规格占位符替换为名称与描述摘要（截断参数模式，避免撑爆上下文）
