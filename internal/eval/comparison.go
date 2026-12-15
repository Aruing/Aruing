// 理论 vs 实际对比：场景难度理论值与 bench 实际产物的逐维对比（纯函数，零 LLM，零集群）
//
// 输入：bench OUT 目录（diag/<scenario>/records + judge JSON）+ scenarios/ 场景规格
// 输出：ComparisonRow 切片（Markdown 表 + CSV）；缺任一输入明确报错，不静默跳行
package eval

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ComparisonRow 一个场景的理论 vs 实际逐维数据
type ComparisonRow struct {
	Scenario string

	// 理论值（来自 scenario.yaml difficulty 段）
	TheoryFaults          int
	TheoryEvidenceSources int
	TheoryDecoys          int
	TheoryEnvScore        int // DeriveDifficulty 派生
	TheoryLayers          int
	TheoryRounds          int
	TheoryInfoGap         bool

	// 实际值（来自 RunRecord + JudgeResult）
	ActualFaults          int // supported 结论命中 fault_signature 的条数
	ActualEvidenceSources int // 被引用证据中 distinct 命令类别数
	ActualDecoysConsulted int // decoy_resources 名出现在工具命令中的次数
	ActualDecoysRefuted   int // result=refuted 且有引用证据的结论条数
	ActualEnvEvents       int // 摘要含环境严苛标记的工具调用数
	ActualLayers          int // 所有工具调用覆盖的 distinct 资源层桶数
	ActualRounds          int
	ActualInfoGap         bool // completed=false 或 acquire_exit=insufficient+gap 非空

	// 结果
	RootCauseHit       bool
	CitationViolations int
	AcquireExit        string

	// 输入缺失时非空；非空行不参与聚合
	Err string
}

// evidenceSourceClass 把 kubectl 命令归入证据来源类别（logs/object-detail/events/config/object-state）。
// 非 kubectl 命令或无法归类时返回 ""
func evidenceSourceClass(cmd string) string {
	lower := strings.ToLower(strings.TrimSpace(cmd))
	if !strings.HasPrefix(lower, "kubectl ") {
		return ""
	}
	rest := strings.TrimSpace(lower[len("kubectl "):])
	parts := strings.SplitN(rest, " ", 2)
	sub := parts[0]
	switch sub {
	case "logs":
		return "logs"
	case "describe":
		return "object-detail"
	case "events":
		return "events"
	case "get":
		args := ""
		if len(parts) > 1 {
			args = parts[1]
		}
		if strings.Contains(lower, " events") || strings.Contains(lower, ",events") {
			return "events"
		}
		if outVal := kubectlOutputValue(lower); outVal == "yaml" || outVal == "json" || strings.HasPrefix(outVal, "jsonpath") {
			return "config"
		}
		for _, r := range extractKubectlResources(args) {
			if r == "cm" || r == "configmap" || r == "secret" {
				return "config"
			}
		}
		return "object-state"
	}
	return ""
}

// flagsWithValue is the set of kubectl flags that consume the next token as their value.
var flagsWithValue = map[string]bool{
	"-n": true, "--namespace": true,
	"-l": true, "--selector": true,
	"-o": true, "--output": true,
	"-f": true, "--filename": true,
	"--context": true, "--kubeconfig": true,
	"--field-selector": true, "--label-selector": true,
}

// kubectlOutputValue returns the value passed to kubectl's -o/--output flag.
// It recognizes "-o yaml", "-oyaml", "-o=yaml", "--output yaml", and "--output=yaml".
func kubectlOutputValue(lowerCmd string) string {
	fields := strings.Fields(lowerCmd)
	for i, field := range fields {
		switch {
		case field == "-o" || field == "--output":
			if i+1 >= len(fields) {
				return ""
			}
			return strings.Trim(fields[i+1], "\"'")
		case strings.HasPrefix(field, "-o") && len(field) > 2:
			return strings.Trim(strings.TrimPrefix(field[2:], "="), "\"'")
		case strings.HasPrefix(field, "--output") && len(field) > 8:
			return strings.Trim(strings.TrimPrefix(field[8:], "="), "\"'")
		default:
			continue
		}
	}
	return ""
}

// extractKubectlResources extracts resource-type names from args after a kubectl subcommand.
// E.g. "pods,deploy,svc -n foo" → ["pods", "deploy", "svc"]
func extractKubectlResources(args string) []string {
	skipNext := false
	for _, part := range strings.Fields(args) {
		if skipNext {
			skipNext = false
			continue
		}
		if strings.HasPrefix(part, "-") {
			if flagsWithValue[part] {
				skipNext = true
			}
			continue
		}
		raw := strings.Split(part, ",")
		result := make([]string, 0, len(raw))
		for _, r := range raw {
			r = strings.ToLower(strings.TrimSpace(r))
			if i := strings.IndexByte(r, '/'); i >= 0 {
				r = r[:i]
			}
			if r != "" {
				result = append(result, r)
			}
		}
		return result
	}
	return nil
}

// resourceLayerMap maps k8s resource type names to infrastructure layer buckets.
var resourceLayerMap = map[string]string{
	"pod": "workload", "pods": "workload",
	"deploy": "workload", "deployment": "workload", "deployments": "workload",
	"rs": "workload", "replicaset": "workload", "replicasets": "workload",
	"sts": "workload", "statefulset": "workload", "statefulsets": "workload",
	"job": "workload", "jobs": "workload", "cronjob": "workload", "cronjobs": "workload",
	"svc": "workload", "service": "workload", "services": "workload",
	"endpoints": "workload", "ep": "workload",
	"events": "workload",
	"node":   "node", "nodes": "node",
	"pvc": "storage", "persistentvolumeclaim": "storage", "persistentvolumeclaims": "storage",
	"pv": "storage", "persistentvolume": "storage", "persistentvolumes": "storage",
	"sc": "storage", "storageclass": "storage", "storageclasses": "storage",
	"networkpolicy": "policy", "networkpolicies": "policy", "netpol": "policy",
	"role": "policy", "roles": "policy",
	"rolebinding": "policy", "rolebindings": "policy",
	"clusterrole": "policy", "clusterroles": "policy",
	"clusterrolebinding": "policy", "clusterrolebindings": "policy",
	"serviceaccount": "policy", "serviceaccounts": "policy", "sa": "policy",
	"cm": "config", "configmap": "config", "configmaps": "config",
	"secret": "config", "secrets": "config",
	"resourcequota": "quota", "resourcequotas": "quota",
	"limitrange": "quota", "limitranges": "quota",
	"hpa": "quota", "horizontalpodautoscaler": "quota",
}

// resourceLayerBuckets returns the distinct layer bucket(s) touched by a kubectl command.
func resourceLayerBuckets(cmd string) []string {
	lower := strings.ToLower(strings.TrimSpace(cmd))
	if !strings.HasPrefix(lower, "kubectl ") {
		return nil
	}
	rest := strings.TrimSpace(lower[len("kubectl "):])
	parts := strings.SplitN(rest, " ", 2)
	sub := parts[0]
	args := ""
	if len(parts) > 1 {
		args = parts[1]
	}

	var resources []string
	switch sub {
	case "logs":
		return []string{"workload"}
	case "describe":
		resources = extractKubectlResources(args)
	case "events":
		return []string{"workload"}
	case "get":
		resources = extractKubectlResources(args)
	default:
		return nil
	}

	seen := make(map[string]struct{})
	for _, r := range resources {
		if b := resourceLayerMap[r]; b != "" {
			seen[b] = struct{}{}
		}
	}
	result := make([]string, 0, len(seen))
	for b := range seen {
		result = append(result, b)
	}
	return result
}

// envStrictnessMarkers are substrings in tool call summaries indicating an env strictness event.
var envStrictnessMarkers = []string{
	"已完整落盘", "evidence.read", "投影子集", "Forbidden", "CreateContainerConfigError", "截断",
}

// hasEnvStrictnessEvent reports whether a summary contains any strictness marker.
func hasEnvStrictnessEvent(summary string) bool {
	for _, m := range envStrictnessMarkers {
		if strings.Contains(summary, m) {
			return true
		}
	}
	return false
}

// extractK parses the numeric K value from a bench record filename of the form
// "...__k<N>__...json". Returns 0 if the pattern is not found (sorts first).
func extractK(name string) int {
	lower := strings.ToLower(name)
	idx := strings.Index(lower, "__k")
	if idx < 0 {
		return 0
	}
	rest := lower[idx+3:]
	end := strings.IndexAny(rest, "__.")
	if end < 0 {
		end = len(rest)
	}
	n, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0
	}
	return n
}

// loadFirstRecord returns the lexicographically first record JSON for a scenario in a bench dir.
// When REPS=1 there is exactly one record; multiple records → first by numeric K value
// (lexicographic order would place k10 before k2, so we parse K explicitly).
func loadFirstRecord(benchDir, scenario string) (RunRecord, error) {
	dir := filepath.Join(benchDir, "diag", scenario, "records", scenario)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return RunRecord{}, fmt.Errorf("read records dir %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return RunRecord{}, fmt.Errorf("no record JSON in %s", dir)
	}
	sort.Slice(names, func(i, j int) bool {
		ki, kj := extractK(names[i]), extractK(names[j])
		if ki != kj {
			return ki < kj
		}
		return names[i] < names[j]
	})
	raw, err := os.ReadFile(filepath.Join(dir, names[0]))
	if err != nil {
		return RunRecord{}, fmt.Errorf("read record: %w", err)
	}
	var rec RunRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return RunRecord{}, fmt.Errorf("parse record: %w", err)
	}
	return rec, nil
}

// loadJudgeResult finds the judge result matching runID from the scenario's judge JSON.
func loadJudgeResult(benchDir, scenario, runID string) (JudgeResult, error) {
	path := filepath.Join(benchDir, "diag", scenario, fmt.Sprintf("judge-%s.json", scenario))
	raw, err := os.ReadFile(path)
	if err != nil {
		return JudgeResult{}, fmt.Errorf("read judge %s: %w", path, err)
	}
	var results []JudgeResult
	if err := json.Unmarshal(raw, &results); err != nil {
		return JudgeResult{}, fmt.Errorf("parse judge %s: %w", path, err)
	}
	for _, r := range results {
		if r.RunID == runID {
			return r, nil
		}
	}
	return JudgeResult{}, fmt.Errorf("run %s not found in %s", runID, path)
}

// computeRow builds a ComparisonRow from a loaded spec, record, and judge result.
// Pre-condition: spec.Difficulty is non-nil — LoadScenarioSpec enforces this and
// BuildComparisonRows propagates the error as row.Err, so computeRow is never called
// with a nil Difficulty.
func computeRow(spec ScenarioSpec, rec RunRecord, judge JudgeResult) ComparisonRow {
	d := spec.Difficulty
	score := DeriveDifficulty(*d)
	row := ComparisonRow{
		Scenario:              spec.Name,
		TheoryFaults:          d.Faults,
		TheoryEvidenceSources: d.EvidenceSources,
		TheoryDecoys:          d.Decoys,
		TheoryEnvScore:        score.Environment,
		TheoryLayers:          d.Layers,
		TheoryRounds:          d.SessionRounds,
		TheoryInfoGap:         d.InfoGap,
		ActualRounds:          rec.Rounds,
		ActualInfoGap:         !rec.Completed || (rec.AcquireExit == "insufficient" && rec.AcquireGap != ""),
		RootCauseHit:          judge.RootCauseHit,
		CitationViolations:    len(judge.CitationViolations),
		AcquireExit:           rec.AcquireExit,
	}

	// Actual faults: supported conclusions hitting fault_signature
	want := strings.ToLower(spec.GroundTruth.ResourceName)
	for _, c := range rec.RootCauses {
		if c.Result == "supported" && reasonHitsSignature(c.Reason, want, spec.GroundTruth.FaultSignature) {
			row.ActualFaults++
		}
	}

	// Actual evidence sources: distinct command classes among cited evidence
	citedSet := make(map[string]struct{}, len(rec.EvidenceCited))
	for _, id := range rec.EvidenceCited {
		citedSet[id] = struct{}{}
	}
	srcClasses := make(map[string]struct{})
	for _, tc := range rec.ToolCalls {
		if _, ok := citedSet[tc.EvidenceID]; ok {
			if cls := evidenceSourceClass(tc.Command); cls != "" {
				srcClasses[cls] = struct{}{}
			}
		}
	}
	row.ActualEvidenceSources = len(srcClasses)

	// Actual decoys: consulted (resource name in command) and refuted (refuted + evidence)
	// Consulted: count distinct decoy resources that appear in any tool command.
	consultedDecoys := make(map[string]struct{}, len(spec.DecoyResources))
	for _, tc := range rec.ToolCalls {
		lower := strings.ToLower(tc.Command)
		for _, dr := range spec.DecoyResources {
			if strings.Contains(lower, strings.ToLower(dr)) {
				consultedDecoys[strings.ToLower(dr)] = struct{}{}
			}
		}
	}
	row.ActualDecoysConsulted = len(consultedDecoys)
	// Refuted: evidence-backed conclusions whose reason names a decoy resource.
	// Non-decoy refuted hypotheses must not inflate the R column.
	for _, c := range rec.RootCauses {
		if c.Result == "refuted" && len(c.EvidenceIDs) > 0 {
			reasonLower := strings.ToLower(c.Reason)
			for _, dr := range spec.DecoyResources {
				if strings.Contains(reasonLower, strings.ToLower(dr)) {
					row.ActualDecoysRefuted++
					break
				}
			}
		}
	}

	// Actual env strictness events
	for _, tc := range rec.ToolCalls {
		if hasEnvStrictnessEvent(tc.Summary) {
			row.ActualEnvEvents++
		}
	}

	// Actual layers: distinct resource-layer buckets across all tool calls
	layerBuckets := make(map[string]struct{})
	for _, tc := range rec.ToolCalls {
		for _, b := range resourceLayerBuckets(tc.Command) {
			layerBuckets[b] = struct{}{}
		}
	}
	row.ActualLayers = len(layerBuckets)

	return row
}

// BuildComparisonRows builds one ComparisonRow per scenario found in benchDir/diag/.
// scenarioRoot is the path to the scenarios directory (default "scenarios").
func BuildComparisonRows(benchDir, scenarioRoot string) ([]ComparisonRow, error) {
	if scenarioRoot == "" {
		scenarioRoot = "scenarios"
	}
	diagDir := filepath.Join(benchDir, "diag")
	entries, err := os.ReadDir(diagDir)
	if err != nil {
		return nil, fmt.Errorf("read bench diag dir %s: %w", diagDir, err)
	}

	var rows []ComparisonRow
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		scenario := e.Name()
		row := ComparisonRow{Scenario: scenario}

		specPath := filepath.Join(scenarioRoot, scenario, "scenario.yaml")
		spec, err := LoadScenarioSpec(specPath)
		if err != nil {
			row.Err = fmt.Sprintf("spec: %v", err)
			rows = append(rows, row)
			continue
		}

		rec, err := loadFirstRecord(benchDir, scenario)
		if err != nil {
			row.Err = fmt.Sprintf("record: %v", err)
			rows = append(rows, row)
			continue
		}

		judge, err := loadJudgeResult(benchDir, scenario, rec.RunID)
		if err != nil {
			row.Err = fmt.Sprintf("judge: %v", err)
			rows = append(rows, row)
			continue
		}

		rows = append(rows, computeRow(spec, rec, judge))
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Scenario < rows[j].Scenario })
	return rows, nil
}

// RenderComparisonMarkdown renders comparison rows as a Markdown table.
func RenderComparisonMarkdown(rows []ComparisonRow) string {
	var b strings.Builder
	b.WriteString("## 理论 vs 实际对比（diag 维）\n\n")
	b.WriteString("| 场景 | 根因命中 | 轮次 T→A | 证据来源 T→A | 诱饵 T→C/R | 层数 T→A | 信息缺口 T→A | exit |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		if r.Err != "" {
			fmt.Fprintf(&b, "| %s | — | — | — | — | — | — | ⚠ %s |\n", r.Scenario, r.Err)
			continue
		}
		hit := "✅"
		if !r.RootCauseHit {
			hit = "❌"
		}
		fmt.Fprintf(&b, "| %s | %s | %d→%d | %d→%d | %d→%d/%d | %d→%d | %s→%s | %s |\n",
			r.Scenario, hit,
			r.TheoryRounds, r.ActualRounds,
			r.TheoryEvidenceSources, r.ActualEvidenceSources,
			r.TheoryDecoys, r.ActualDecoysConsulted, r.ActualDecoysRefuted,
			r.TheoryLayers, r.ActualLayers,
			boolLabel(r.TheoryInfoGap), boolLabel(r.ActualInfoGap),
			r.AcquireExit,
		)
	}
	return b.String()
}

func boolLabel(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// WriteComparisonCSV writes comparison rows as CSV with header.
func WriteComparisonCSV(w io.Writer, rows []ComparisonRow) error {
	cw := csv.NewWriter(w)
	header := []string{
		"scenario", "root_cause_hit", "acquire_exit",
		"theory_rounds", "actual_rounds",
		"theory_evidence_sources", "actual_evidence_sources",
		"theory_decoys", "actual_decoys_consulted", "actual_decoys_refuted",
		"theory_env_score", "actual_env_events",
		"theory_layers", "actual_layers",
		"theory_info_gap", "actual_info_gap",
		"citation_violations", "err",
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		if err := cw.Write([]string{
			r.Scenario, boolLabel(r.RootCauseHit), r.AcquireExit,
			itoa(r.TheoryRounds), itoa(r.ActualRounds),
			itoa(r.TheoryEvidenceSources), itoa(r.ActualEvidenceSources),
			itoa(r.TheoryDecoys), itoa(r.ActualDecoysConsulted), itoa(r.ActualDecoysRefuted),
			itoa(r.TheoryEnvScore), itoa(r.ActualEnvEvents),
			itoa(r.TheoryLayers), itoa(r.ActualLayers),
			boolLabel(r.TheoryInfoGap), boolLabel(r.ActualInfoGap),
			itoa(r.CitationViolations), r.Err,
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }
