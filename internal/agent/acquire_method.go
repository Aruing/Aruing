// EXPERIMENT ARM MARKER: acquire 实验臂开关（AcquireMethod B1/B2/B3/B4）定义在本文件；b1-serial 为裸编排零值
// ours 为产品默认（K-7 保留）；实验臂裁撤时见 code-health decisions S-3

package agent

import (
	"fmt"
	"strings"
)

// 调查阶段取证决策方法开关（config agent.acquire.method 的解析结果）
type AcquireMethod int

const (
	// B1 基线：旧 investigateLoop 固定顺序全量串行（零改动保真现实现口径）。
	// 作为零值：裸编排器（未注入决策角色）默认行为与历史一致；产品装配层
	// 经 SetAcquireMethod 注入 config 解析结果（config 空 = ours，见 ParseAcquireMethod）
	AcquireMethodB1Serial AcquireMethod = iota
	// Ours 决策循环（产品默认）：a* ← argmax EIG/c 序贯取证 + MSPRT 停止
	AcquireMethodOurs
	// B2 实验臂：种子随机选择——复用 Ours 决策循环全部机制只换选择策略
	// （对照口径「其余一切同构」；种子经 config agent.acquire.seed 可复现）
	AcquireMethodB2Random
	// B4 实验臂：恒选最低成本动作——同上复用，只换选择策略（并列取索引小）
	AcquireMethodB4Cheapest
	// B3 实验臂：ReAct 式 LLM 自由决策（统一实验批强对照，业界 agent 现状
	// 代表）——复用决策循环骨架，每轮一次 LLM 选择调用，无贝叶斯更新、无
	// EIG、无 MSPRT；无显式信念状态正是对照点。LLM 声明足够 → 正式 Verify
	// （不回写 Confidence）；选择器经 SetReActSelector 注入
	AcquireMethodB3React
)

// 解析方法名（config 口径）：空或 "ours" → Ours（产品默认）；"b1-serial" → B1；
// "b2-random" / "b4-cheapest" / "b3-react" → 实验臂（复用决策循环只换选择策略）；
// 其余报错（启动明确失败）。注意与编排零值的区别：未显式配置的裸编排器走 B1
func ParseAcquireMethod(name string) (AcquireMethod, error) {
	switch strings.TrimSpace(strings.ToLower(name)) {
	case "", "ours":
		return AcquireMethodOurs, nil
	case "b1-serial":
		return AcquireMethodB1Serial, nil
	case "b2-random":
		return AcquireMethodB2Random, nil
	case "b4-cheapest":
		return AcquireMethodB4Cheapest, nil
	case "b3-react":
		return AcquireMethodB3React, nil
	default:
		return 0, fmt.Errorf("unknown agent.acquire.method %q (want ours, b1-serial, b2-random, b4-cheapest or b3-react)", name)
	}
}

// 方法名展示（进度与日志用）
func (m AcquireMethod) String() string {
	switch m {
	case AcquireMethodB1Serial:
		return "b1-serial"
	case AcquireMethodB2Random:
		return "b2-random"
	case AcquireMethodB4Cheapest:
		return "b4-cheapest"
	case AcquireMethodB3React:
		return "b3-react"
	default:
		return "ours"
	}
}
