// 命令行入口：解析参数、组装依赖、输出诊断结果
//
// 配置为配置文件加环境变量覆盖；产品路径要求大模型配置齐全
// 依赖在装配文件中组装；本文件只负责命令行边界与输出
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Aruing/Aruing/internal/agent"
	"github.com/Aruing/Aruing/internal/config"
	"github.com/Aruing/Aruing/internal/core"
	"github.com/Aruing/Aruing/internal/eval"
	"github.com/Aruing/Aruing/internal/llm"
	"github.com/Aruing/Aruing/internal/session"
	"github.com/Aruing/Aruing/internal/telemetry"
	"github.com/Aruing/Aruing/internal/tui"

	"golang.org/x/term"
)

// 构建期版本信息，经 -ldflags -X 注入（Makefile 与发布流水线同源注入）
// 源码直接 go run / go build 不经注入时保留默认值，仅表示开发自建
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// 顶层帮助文案覆盖当前支持的入口，保持和命令分发逻辑一致
const usage = `aruing is a Kubernetes diagnosis assistant.

Usage:
  aruing <command> [flags]

Commands:
  version          Print version information
  help             Print this help message
  connect          Interactive wizard: configure LLM (base URL / API key / model)
  update           Self-update to the latest release (npm installs: npm update -g @aruing/aruing)
  run <question>   Run a one-shot diagnosis (requires LLM)
  chat [question]  Multi-turn chat via Session.Turn + Tower (requires LLM)
  sessions        List saved sessions: id, times, message count, first question
  scenarios        List kind scenarios with their difficulty theory scores
  judge            Score eval records against scenario ground truth
  bench            Run the mechanical projection benchmark (no LLM, no cluster)
  compare          Compare theory difficulty vs bench actual values (no LLM, no cluster)
  probe            Drive one scripted long session with tail probes (experiment rig)

Configuration (file then env, env wins):
  --config PATH            config YAML (or ARUING_CONFIG)
  playground/config.yaml   default search from cwd
  $XDG_CONFIG_HOME/aruing/config.yaml
  /etc/aruing/config.yaml  (non-Windows)

LLM (required for run/chat; easiest: run "aruing connect"):
  llm.base_url / ARUING_LLM_BASE_URL
  llm.api_key  / ARUING_LLM_API_KEY
  llm.model    / ARUING_LLM_MODEL

Examples:
  aruing version
  aruing connect
  aruing update --check
  aruing run --config playground/config.yaml why is demo-api unreachable
  aruing chat hello
  aruing chat --session sess_xxx what about the redis dependency
`

// 进程入口只负责连接系统参数、标准输出和标准错误，实际逻辑放在可测试的运行函数中
func main() {
	if err := dispatch(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "aruing:", err)
		os.Exit(1)
	}
}

// 根据首个参数选择子命令，并把输出目标透传给具体处理函数
// 空参数默认打印帮助，避免用户误触发有副作用的诊断流程
func dispatch(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return nil
	}

	// 入口分发只识别稳定的顶层命令，未知命令直接返回包含帮助文案的错误
	switch args[0] {
	case "version":
		return runVersion(args[1:], stdout)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	case "connect":
		return runConnect(args[1:], os.Stdin, stdout, stderr)
	case "update":
		return runUpdate(args[1:], stdout, stderr)
	case "run":
		return runRun(args[1:], stdout, stderr)
	case "chat":
		return runChat(args[1:], stdout, stderr)
	case "sessions":
		return runSessions(args[1:], stdout, stderr)
	case "scenarios":
		return runScenarios(args[1:], stdout, stderr)
	case "judge":
		return runJudge(args[1:], stdout, stderr)
	case "bench":
		return runBench(args[1:], stdout, stderr)
	case "compare":
		return runCompare(args[1:], stdout, stderr)
	case "probe":
		return runProbe(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
	}
}

// 解析版本子命令的参数并输出当前版本信息
// 这里保留独立参数集，后续扩展版本命令时不会影响其他子命令
// 首行格式（aruing version <版本>）保持稳定，供脚本与后续自更新能力解析
func runVersion(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(stdout)
	fs.Usage = func() { fmt.Fprint(stdout, usage) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "aruing version %s\n", version)
	fmt.Fprintf(stdout, "commit: %s\n", commit)
	fmt.Fprintf(stdout, "built:  %s\n", date)
	return nil
}

// 解析运行子命令的用户问题，执行诊断编排并按指定格式输出报告
// 所有非标志参数拼接为问题文本，因此用户不需要用引号包裹带空格的问题
// 默认输出标记文本报告；结构化格式输出结构化结果供机器消费
// 标准错误用于参数错误和局部帮助，标准输出只承载正常命令结果
func runRun(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "markdown", "output format: markdown|json")
	configPath := fs.String("config", "", "path to config YAML (or ARUING_CONFIG / search paths)")
	verbose := fs.Bool("verbose", false, "print orchestrator progress to stderr (same as ARUING_DEBUG=1)")
	evalJSON := fs.String("eval-json", "", "write an evaluation record (JSON) to this path; suspended and failed runs are recorded too")
	dataDir := fs.String("data-dir", "", "data directory for session persistence (overrides storage.data_dir / default ~/.aruing/data)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: aruing run [flags] <question>")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Run a diagnosis for the given question (requires LLM).")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Flags:")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return err
	}

	// 拼接所有非标志参数作为问题文本，支持带空格的自然语言提问
	question := strings.Join(fs.Args(), " ")
	if question == "" {
		return errors.New("run requires a question, e.g. aruing run why is demo-api unreachable")
	}
	switch *format {
	case "markdown", "json":
	default:
		return fmt.Errorf("unknown format %q: use markdown or json", *format)
	}

	cfg, usedPath, err := config.LoadResolved(*configPath)
	if err != nil {
		return formatRunError(err)
	}
	if *verbose {
		cfg.Debug = true
	}
	// 显式数据目录优先（同 --verbose 覆盖模式）；空则沿用加载链默认
	if d := strings.TrimSpace(*dataDir); d != "" {
		cfg.Storage.DataDir = d
	}
	// 会话开始前打印生效配置来源、模型与 k8s 连接信息，便于确认覆盖结果与集群归属
	ci := resolveCluster(context.Background(), cfg.Tools, defaultKubectlContext)
	writeStartupBanner(stderr, usedPath, cfg, ci)

	// OTel trace 旁路（0.1.7 telemetry）：默认 noop，零网络零性能影响；
	// 连不上端点启动明确失败，不静默回落（#18）
	tp, err := telemetry.New(context.Background(), cfg.Telemetry)
	if err != nil {
		return formatRunError(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tp.Shutdown(ctx) //nolint:errcheck
	}()

	factory := core.NewFactory()

	// 存储先开：spool 留存随磁盘路径注入工具层，编排器组装时带上
	st, ledger, susp, spoolStore, err := openStores(context.Background(), cfg.Storage.DataDir)
	if err != nil {
		return formatRunError(fmt.Errorf("open stores: %w", err))
	}
	// 退出前归还磁盘句柄（内存实现无 Close，不受影响）
	defer closeStores(st)

	orchestrator, tracker, err := newOrchestrator(factory, cfg, stderr, spoolStore)
	if err != nil {
		return formatRunError(fmt.Errorf("build orchestrator: %w", err))
	}
	// run 与 chat 统一为会话模型：单次 run 也建会话（一问一答），产物落盘可经
	// aruing chat --session 续聊追问；诊断执行仍走同一编排器与调度器（#17）。
	// 挂起快照落盘：run 进程随后即退出，落盘后澄清问题才能跨进程恢复
	diagnose := session.NewDiagnoseResponder(factory, orchestrator, ledger)
	diagnose.SetSuspensionStore(susp)
	svc := session.NewService(st, factory, diagnose)
	sess, err := svc.NewSession(context.Background())
	if err != nil {
		return formatRunError(fmt.Errorf("create session: %w", err))
	}
	fmt.Fprintf(stderr, "session: %s\n", sess.ID)

	start := time.Now()
	// 运行编号在轮次内由升级内核发放，轮次成功后回填；失败路径评测记录无运行编号
	runID := ""
	emitEval := func(completed bool, errMsg string, report *core.Report, evidence []core.Evidence) {
		if *evalJSON == "" {
			return
		}
		var tokens map[string]llm.UsageTotals
		if tracker != nil {
			tokens = tracker.UsageSnapshot()
		}
		stats := orchestrator.LastRunStats()
		// 规范化方法名入记录（空串与 "ours" 归一，实验分组无歧义）；
		// 解析在此不会失败（newOrchestrator 已在启动时校验过同一配置）
		method := cfg.Agent.Acquire.Method
		if m, perr := agent.ParseAcquireMethod(method); perr == nil {
			method = m.String()
		}
		rec := eval.BuildRunRecord(
			runID, question, cfg.LLM.Model, cfg.Tools.Projection.Method,
			eval.AcquireRecordInfo{
				Method:    method,
				MaxRounds: cfg.Agent.Acquire.MaxRounds,
				Seed:      cfg.Agent.Acquire.Seed,
				Exit:      stats.AcquireExit,
				Gap:       stats.AcquireGap,
				Trace:     convertDecisionTrace(stats.DecisionTrace),
			},
			completed, errMsg, report, evidence,
			tokens, stats.InvestigateRounds, time.Since(start),
		)
		if werr := writeEvalRecord(*evalJSON, rec); werr != nil {
			fmt.Fprintf(stderr, "写评测记录失败 %s：%v\n", *evalJSON, werr)
		}
	}

	result, err := svc.Turn(context.Background(), sess.ID, question)
	if err != nil {
		emitEval(false, err.Error(), nil, nil)
		return formatRunError(fmt.Errorf("execute diagnosis: %w", err))
	}
	runID = result.RunID

	// 澄清挂起：单次 run 无交互环，打印问题退出；跨进程挂起恢复归后续挂起快照步骤
	if result.AssistantMessage.Mode == session.ModeClarify {
		emitEval(false, "suspended waiting for user clarification", nil, result.Evidence)
		fmt.Fprintf(stderr, "需要澄清才能继续（run %s）：\n%s\n", result.RunID, result.AssistantMessage.Content)
		fmt.Fprintf(stderr, "提示：aruing chat --session %s 可带上下文续聊；挂起诊断的跨进程恢复在后续版本交付。\n", sess.ID)
		return fmt.Errorf("diagnosis suspended waiting for user clarification")
	}
	if result.Report == nil {
		emitEval(false, "empty outcome", nil, result.Evidence)
		return formatRunError(fmt.Errorf("execute diagnosis: empty outcome"))
	}
	emitEval(true, "", result.Report, result.Evidence)
	return writeReport(stdout, *format, *result.Report, result.Evidence)
}

// writeEvalRecord 把评测记录以 JSON 落盘；父目录不存在时创建
// 落盘失败只警告不中断主流程：评测记录是旁路产物，不能反噬诊断本身
func writeEvalRecord(path string, rec eval.RunRecord) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create eval dir: %w", err)
		}
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal eval record: %w", err)
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

// 决策轨迹桥接（agent 只读观测 → eval 记录侧镜像结构）：eval 不 import agent，
// 与 DiagnoseStats / AcquireRecordInfo 同先例；得分封顶已在编排侧完成，此处纯拷贝
func convertDecisionTrace(in []agent.DecisionTraceEntry) []eval.DecisionTraceEntry {
	if len(in) == 0 {
		return nil
	}
	out := make([]eval.DecisionTraceEntry, len(in))
	for i, e := range in {
		out[i] = eval.DecisionTraceEntry{
			Round:        e.Round,
			Chosen:       e.Chosen,
			BeliefBefore: append([]float64(nil), e.BeliefBefore...),
			BeliefAfter:  append([]float64(nil), e.BeliefAfter...),
			Reason:       e.Reason,
			Sufficient:   e.Sufficient,
		}
		for _, s := range e.Scores {
			out[i].Scores = append(out[i].Scores, eval.ActionScore{Name: s.Name, Score: s.Score})
		}
	}
	return out
}

// 多轮入口：会话轮次加基线塔；无位置参数进入交互式 TUI
// 必须配置大模型；进度与会话编号写标准错误，助手内容与诊断报告写标准输出
func runChat(args []string, stdout, stderr io.Writer) error {
	return runChatWith(args, stdout, stderr)
}

// 与多轮入口相同；单句模式直接 Turn，交互模式进入 TUI
func runChatWith(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sessionIDFlag := fs.String("session", "", "existing session id (omit to create a new session)")
	format := fs.String("format", "markdown", "diagnostic report format: markdown|json (baseline is always plain text)")
	configPath := fs.String("config", "", "path to config YAML (or ARUING_CONFIG / search paths)")
	verbose := fs.Bool("verbose", false, "print Tower debug progress to stderr (same as ARUING_DEBUG=1)")
	uiMode := fs.String("ui", "", "interactive chat UI: inline|app (overrides tui.mode config; default inline)")
	dataDir := fs.String("data-dir", "", "data directory for session persistence (overrides storage.data_dir / default ~/.aruing/data)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: aruing chat [flags] [question]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Multi-turn chat via Session.Turn and Tower (requires LLM).")
		fmt.Fprintln(stderr, "With a question: one Turn then exit. Without: read lines from stdin until exit/quit/EOF.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Flags:")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return err
	}

	question := strings.Join(fs.Args(), " ")
	formatVal := *format
	switch formatVal {
	case "markdown", "json":
	default:
		return fmt.Errorf("unknown format %q: use markdown or json", formatVal)
	}
	// 交互模式值校验提前失败（覆盖 cfg 在加载后做）
	if m := strings.TrimSpace(*uiMode); m != "" && m != "inline" && m != "app" {
		return fmt.Errorf("unknown ui mode %q: use inline or app", m)
	}

	cfg, usedPath, err := config.LoadResolved(*configPath)
	if err != nil {
		return formatRunError(err)
	}
	if *verbose {
		cfg.Debug = true
	}
	// --ui 非空时覆盖配置的模式（与 --verbose 覆盖 Debug 同模式）；仅影响交互模式
	if m := strings.TrimSpace(*uiMode); m != "" {
		cfg.TUI.Mode = m
	}
	// 显式数据目录优先（同 --verbose 覆盖模式）；空则沿用加载链默认
	if d := strings.TrimSpace(*dataDir); d != "" {
		cfg.Storage.DataDir = d
	}
	// 会话开始前打印生效配置来源、模型与 k8s 连接信息，便于确认覆盖结果与集群归属
	ci := resolveCluster(context.Background(), cfg.Tools, defaultKubectlContext)
	writeStartupBanner(stderr, usedPath, cfg, ci)

	// OTel trace 旁路（0.1.7 telemetry）：默认 noop，零网络零性能影响
	tp, err := telemetry.New(context.Background(), cfg.Telemetry)
	if err != nil {
		return formatRunError(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tp.Shutdown(ctx) //nolint:errcheck
	}()

	factory := core.NewFactory()
	// 进度协调器：编排/Tower 的 progress 行先落到这里；inline 模式绑定终端后
	// 与 spinner 同屏重绘，其余模式（单句 / stdin 行 / app）透传 stderr 维持现状
	progress := tui.NewTurnProgress(stderr)
	stack, err := newSessionStackFull(factory, cfg, progress)
	if err != nil {
		return formatRunError(err)
	}
	svc := stack.service
	// 退出前归还磁盘句柄（内存实现无 Close，不受影响）
	defer closeStores(stack.store)

	ctx := context.Background()
	sessionID := strings.TrimSpace(*sessionIDFlag)
	if sessionID == "" {
		sess, err := svc.NewSession(ctx)
		if err != nil {
			return fmt.Errorf("create session: %w", err)
		}
		sessionID = sess.ID
		fmt.Fprintf(stderr, "session: %s\n", sessionID)
	}

	// 单句模式：一次会话后退出。无交互界面，TUI 主题/样式不参与（纯文本输出），
	// 加提示避免「配置了主题没生效」的误解
	if question != "" {
		if cfg.TUI.ThemeFile != "" {
			fmt.Fprintln(stderr, "config: note: 单句模式无界面，tui.theme_file 不参与渲染（交互模式生效）")
		}
		return chatTurn(ctx, svc, sessionID, question, formatVal, stdout)
	}

	// 主题文件相对路径以 config 文件所在目录为基准（配置引用跟着配置走，与 cwd 无关）
	resolveThemeFilePath(&cfg, usedPath)

	// 非 tty stdin：逐行读取直到 exit/quit/EOF（usage 承诺的行为；供脚本/smoke 驱动多轮）
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return chatStdinLoop(ctx, svc, sessionID, formatVal, stdout, os.Stdin)
	}

	// 交互模式：bubbletea TUI 接管终端（Step 2）；单句模式已在上方返回。
	// 会话发现能力注入运行时命令（磁盘/内存存储均实现，断言保守；
	// 缺能力时 /sessions、/session 报不可用，其余命令不受影响）
	var lister session.SessionLister
	if l, ok := stack.store.(session.SessionLister); ok {
		lister = l
	}
	return tui.Run(ctx, svc, sessionID, stdout, cfg.TUI, progress, lister)
}

// 退出前关闭磁盘存储句柄（P2-3 生命周期收口）；内存实现无 Close 不受影响，
// 关闭失败不阻断退出（写路径无缓冲，内容已入页缓存）
func closeStores(st session.Store) {
	if c, ok := st.(io.Closer); ok {
		_ = c.Close()
	}
}

// 非 tty stdin 行模式：每行一 Turn，同会话；空行忽略，exit/quit 停止。
// 任一 Turn 失败即返回（严格失败，便于脚本感知）。
func chatStdinLoop(ctx context.Context, svc *session.Service, sessionID, format string, stdout io.Writer, in io.Reader) error {
	scanner := bufio.NewScanner(in)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if line == "exit" || line == "quit" {
			return nil
		}
		if err := chatTurn(ctx, svc, sessionID, line, format, stdout); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// 执行一轮会话并按约定写标准输出
func chatTurn(ctx context.Context, svc *session.Service, sessionID, userText, format string, stdout io.Writer) error {
	result, err := svc.Turn(ctx, sessionID, userText)
	if err != nil {
		return formatRunError(fmt.Errorf("turn: %w", err))
	}
	return writeTurnResult(stdout, format, result)
}

// 基线模式只写助手正文；诊断模式在正文后可选分隔线与报告（证据本步不透传）
func writeTurnResult(stdout io.Writer, format string, result session.TurnResult) error {
	content := result.AssistantMessage.Content
	if content != "" {
		if _, err := fmt.Fprintln(stdout, content); err != nil {
			return fmt.Errorf("write content: %w", err)
		}
	}

	if result.Report == nil {
		return nil
	}
	// 仅诊断模式附加报告块；无模式标记但已有报告时仍打印（防御）
	if result.AssistantMessage.Mode != "" && result.AssistantMessage.Mode != session.ModeDiagnostic {
		return nil
	}
	if content != "" {
		if _, err := fmt.Fprintln(stdout, "---"); err != nil {
			return fmt.Errorf("write separator: %w", err)
		}
	}
	// 本步回合结果无证据切片，明细表以运行子命令为准
	return writeReport(stdout, format, *result.Report, nil)
}

// 按指定格式把报告写入标准输出
func writeReport(stdout io.Writer, format string, report core.Report, evidence []core.Evidence) error {
	switch format {
	case "markdown":
		if _, err := io.WriteString(stdout, renderMarkdown(report, evidence)); err != nil {
			return fmt.Errorf("write report: %w", err)
		}
		return nil
	case "json":
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			return fmt.Errorf("write report: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unknown format %q: use markdown or json", format)
	}
}

// theme_file 相对路径基准：config 文件所在目录（绝对路径不动；configPath 空则不动）
func resolveThemeFilePath(cfg *config.Config, configPath string) {
	if cfg == nil || cfg.TUI.ThemeFile == "" || configPath == "" {
		return
	}
	if filepath.IsAbs(cfg.TUI.ThemeFile) {
		return
	}
	cfg.TUI.ThemeFile = filepath.Join(filepath.Dir(configPath), cfg.TUI.ThemeFile)
}
