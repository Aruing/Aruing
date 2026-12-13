package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 按环境变量键填充配置并去掉首尾空白；缺失键为空串
func TestLoadFrom(t *testing.T) {
	t.Parallel()

	env := map[string]string{
		"ARUING_LLM_BASE_URL":          "  https://example.com/v1  ",
		"ARUING_LLM_API_KEY":           " sk-test ",
		"ARUING_LLM_MODEL":             " gpt-test ",
		"ARUING_KUBECTL_PATH":          " /usr/bin/kubectl ",
		"ARUING_ALLOW_DIAGNOSTIC_EXEC": " true ",
		"ARUING_DEBUG":                 " 1 ",
		"IGNORED":                      "x",
	}
	cfg := LoadFrom(func(k string) string { return env[k] })
	if cfg.LLM.BaseURL != "https://example.com/v1" {
		t.Errorf("BaseURL = %q", cfg.LLM.BaseURL)
	}
	if cfg.LLM.APIKey != "sk-test" {
		t.Errorf("APIKey = %q", cfg.LLM.APIKey)
	}
	if cfg.LLM.Model != "gpt-test" {
		t.Errorf("Model = %q", cfg.LLM.Model)
	}
	if cfg.Tools.KubectlPath != "/usr/bin/kubectl" {
		t.Errorf("KubectlPath = %q", cfg.Tools.KubectlPath)
	}
	if !cfg.Tools.AllowDiagnosticExec {
		t.Error("AllowDiagnosticExec = false, want true")
	}
	if !cfg.Debug {
		t.Error("Debug = false, want true")
	}
	if !cfg.LLM.Ready() {
		t.Error("Ready = false, want true")
	}
}

// 投影方法与预算的环境变量解析：方法去空白、预算/λ 数值解析、非法值归零交默认兼底
func TestLoadFromProjectionEnv(t *testing.T) {
	env := map[string]string{
		"ARUING_TOOLS_PROJECTION_METHOD":         " greedy ",
		"ARUING_TOOLS_PROJECTION_BUDGET":         "2048",
		"ARUING_TOOLS_PROJECTION_LAMBDA":         "2",
		"ARUING_TOOLS_PROJECTION_UNIFORM_WEIGHT": "true",
	}
	cfg := LoadFrom(func(k string) string { return env[k] })
	p := cfg.Tools.Projection
	if p.Method != "greedy" || p.Budget != 2048 || p.Lambda != 2 || !p.UniformWeight {
		t.Fatalf("投影配置解析错误：%+v", p)
	}

	// 非法数值归零：方法名校验留给装配层，数值静默回退默认
	bad := LoadFrom(func(k string) string {
		if k == "ARUING_TOOLS_PROJECTION_BUDGET" {
			return "not-a-number"
		}
		return ""
	})
	if bad.Tools.Projection.Budget != 0 {
		t.Fatalf("非法预算应归零，got %d", bad.Tools.Projection.Budget)
	}
}

// 任一大模型字段缺失时就绪为否
func TestLLMReady(t *testing.T) {
	t.Parallel()

	full := LLM{BaseURL: "u", APIKey: "k", Model: "m"}
	if !full.Ready() {
		t.Fatal("full config should be ready")
	}
	for _, partial := range []LLM{
		{APIKey: "k", Model: "m"},
		{BaseURL: "u", Model: "m"},
		{BaseURL: "u", APIKey: "k"},
		{},
	} {
		if partial.Ready() {
			t.Errorf("Ready = true for partial %#v", partial)
		}
	}
}

// 映射客户端时只带出三字段，不臆造超时与重试
func TestToClientConfig(t *testing.T) {
	t.Parallel()

	c := LLM{BaseURL: "u", APIKey: "k", Model: "m"}.ToClientConfig()
	if c.BaseURL != "u" || c.APIKey != "k" || c.Model != "m" {
		t.Fatalf("mapped = %#v", c)
	}
	if c.Timeout != 0 || c.MaxRetries != 0 {
		t.Fatalf("want zero Timeout/MaxRetries, got %#v", c)
	}
}

// 注入空的环境读取函数不得崩溃，得到空配置且诊断执行默认关闭
func TestLoadFromNil(t *testing.T) {
	t.Parallel()

	cfg := LoadFrom(nil)
	if cfg.LLM.Ready() || cfg.Tools.KubectlPath != "" {
		t.Fatalf("want empty config, got %#v", cfg)
	}
	if cfg.Tools.AllowDiagnosticExec {
		t.Error("AllowDiagnosticExec should default to false")
	}
}

// 非布尔或空值的执行开关应解析为否，避免误开高自由度动作
func TestAllowDiagnosticExecParsing(t *testing.T) {
	t.Parallel()

	load := func(raw string) Config {
		return LoadFrom(func(k string) string {
			if k == "ARUING_ALLOW_DIAGNOSTIC_EXEC" {
				return raw
			}
			return ""
		})
	}
	if load("").Tools.AllowDiagnosticExec || load("notabool").Tools.AllowDiagnosticExec {
		t.Error("empty/invalid should be false")
	}
	if !load("true").Tools.AllowDiagnosticExec || !load("1").Tools.AllowDiagnosticExec {
		t.Error("true/1 should be true")
	}
}

// 三件套齐全通过；缺项时错误文案列出缺失键
func TestValidateLLM(t *testing.T) {
	t.Parallel()

	if err := ValidateLLM(Config{LLM: LLM{BaseURL: "u", APIKey: "k", Model: "m"}}); err != nil {
		t.Fatalf("full: %v", err)
	}
	err := ValidateLLM(Config{})
	if err == nil {
		t.Fatal("want error for empty")
	}
	if !strings.Contains(err.Error(), "ARUING_LLM_BASE_URL") {
		t.Fatalf("want missing list, got %v", err)
	}
	err = ValidateLLM(Config{LLM: LLM{Model: "m"}})
	if err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("partial model only: %v", err)
	}
}

// 完整配置文件与仅含部分字段的文件均可解析
func TestLoadFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
llm:
  base_url: https://api.example/v1
  api_key: sk-file
  model: file-model
tools:
  kubectl_path: /bin/kubectl
  allow_diagnostic_exec: true
debug: true
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LLM.Model != "file-model" || !cfg.Tools.AllowDiagnosticExec || !cfg.Debug {
		t.Fatalf("got %#v", cfg)
	}

	minimal := filepath.Join(dir, "min.yaml")
	if writeErr := os.WriteFile(minimal, []byte("llm:\n  model: only\n"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	cfg, err = LoadFile(minimal)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LLM.Model != "only" || cfg.LLM.BaseURL != "" || cfg.Debug {
		t.Fatalf("defaults: %#v", cfg)
	}
}

// 环境变量覆盖文件值；布尔键只要存在即覆盖，含显式假
func TestMergeEnvLookup(t *testing.T) {
	t.Parallel()

	base := Config{
		LLM:   LLM{BaseURL: "file-url", APIKey: "file-key", Model: "file-model"},
		Tools: Tools{KubectlPath: "/file/kubectl", AllowDiagnosticExec: true},
		Debug: true,
	}
	env := map[string]string{
		"ARUING_LLM_MODEL":             "env-model",
		"ARUING_ALLOW_DIAGNOSTIC_EXEC": "false",
		"ARUING_DEBUG":                 "0",
	}
	cfg := MergeEnvLookup(base, func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	})
	if cfg.LLM.BaseURL != "file-url" || cfg.LLM.Model != "env-model" {
		t.Fatalf("string merge: %#v", cfg.LLM)
	}
	if cfg.Tools.AllowDiagnosticExec || cfg.Debug {
		t.Fatalf("bool env false should win: %#v", cfg)
	}
}

type fakeFileInfo struct{ name string }

func (f fakeFileInfo) Name() string       { return f.name }
func (f fakeFileInfo) Size() int64        { return 1 }
func (f fakeFileInfo) Mode() fs.FileMode  { return 0o644 }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return false }
func (f fakeFileInfo) Sys() any           { return nil }

// 自动搜索优先演练目录；全无时未命中；显式路径缺失报错；配置环境变量优先于自动链
func TestResolveConfigPath(t *testing.T) {
	t.Parallel()

	exists := map[string]bool{}
	opt := ResolveOptions{
		Cwd:           "/proj",
		UserConfigDir: "/user",
		SystemPath:    "/etc/aruing/config.yaml",
		LookupEnv:     func(string) (string, bool) { return "", false },
		Stat: func(p string) (fs.FileInfo, error) {
			if exists[p] {
				return fakeFileInfo{name: filepath.Base(p)}, nil
			}
			return nil, os.ErrNotExist
		},
	}

	_, ok, err := ResolveConfigPath("", opt)
	if err != nil || ok {
		t.Fatalf("none: ok=%v err=%v", ok, err)
	}

	exists["/proj/playground/config.yaml"] = true
	exists["/user/aruing/config.yaml"] = true
	path, ok, err := ResolveConfigPath("", opt)
	if err != nil || !ok || path != "/proj/playground/config.yaml" {
		t.Fatalf("playground first: path=%q ok=%v err=%v", path, ok, err)
	}

	delete(exists, "/proj/playground/config.yaml")
	path, ok, err = ResolveConfigPath("", opt)
	if err != nil || !ok || path != "/user/aruing/config.yaml" {
		t.Fatalf("user: path=%q ok=%v err=%v", path, ok, err)
	}

	_, _, err = ResolveConfigPath("/missing.yaml", opt)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("explicit missing: %v", err)
	}

	exists["/forced.yaml"] = true
	opt.LookupEnv = func(k string) (string, bool) {
		if k == "ARUING_CONFIG" {
			return "/forced.yaml", true
		}
		return "", false
	}
	path, ok, err = ResolveConfigPath("", opt)
	if err != nil || !ok || path != "/forced.yaml" {
		t.Fatalf("ARUING_CONFIG: path=%q ok=%v err=%v", path, ok, err)
	}
}

// 文件与环境合并后通过校验；无大模型配置时返回校验错误
func TestLoadResolvedWith(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(`
llm:
  base_url: https://from-file/v1
  api_key: file-key
  model: file-model
`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, used, err := LoadResolvedWith(path, ResolveOptions{
		LookupEnv: func(k string) (string, bool) {
			if k == "ARUING_LLM_MODEL" {
				return "env-model", true
			}
			return "", false
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if used != path {
		t.Fatalf("used=%q", used)
	}
	if cfg.LLM.Model != "env-model" || cfg.LLM.BaseURL != "https://from-file/v1" {
		t.Fatalf("%#v", cfg.LLM)
	}

	_, _, err = LoadResolvedWith("", ResolveOptions{
		Cwd:           dir,
		UserConfigDir: dir,
		SystemPath:    "",
		LookupEnv:     func(string) (string, bool) { return "", false },
	})
	if err == nil {
		t.Fatal("want ValidateLLM error without LLM")
	}
}

// 无 LLM 的只读命令加载链：不校验大模型三件套（与 LoadResolvedWith 的差异点），
// 其余解析（文件 / 环境覆盖 / 数据目录默认）与主链一致。
// 环境变量经注入查找隔离：测试机若设置了 ARUING_STORAGE_DATA_DIR，
// 真实环境查找会覆盖文件值使断言翻转（环境依赖性 flake）
func TestLoadResolvedNoLLM(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("storage:\n  data_dir: /tmp/aruing-list-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, used, err := loadResolvedBase(path, ResolveOptions{
		LookupEnv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	if used != path {
		t.Fatalf("used=%q", used)
	}
	if cfg.Storage.DataDir != "/tmp/aruing-list-test" {
		t.Fatalf("data dir=%q", cfg.Storage.DataDir)
	}
}

// TUI.Mode 随环境变量加载与覆盖；空值默认
func TestTUIModeEnv(t *testing.T) {
	cfg := LoadFrom(func(k string) string {
		if k == "ARUING_TUI_MODE" {
			return "app"
		}
		return ""
	})
	if cfg.TUI.Mode != "app" {
		t.Fatalf("Mode = %q, want app", cfg.TUI.Mode)
	}

	// MergeEnvLookup 覆盖基底
	merged := MergeEnvLookup(Config{}, func(k string) (string, bool) {
		if k == "ARUING_TUI_MODE" {
			return "inline", true
		}
		return "", false
	})
	if merged.TUI.Mode != "inline" {
		t.Fatalf("merged Mode = %q, want inline", merged.TUI.Mode)
	}

	// 空 = 默认（零值）
	if (LoadFrom(nil)).TUI.Mode != "" {
		t.Fatal("default Mode should be empty")
	}
}

// config 文件的 tui 段必须完整带入（回归：此前 LoadFile 漏拷 TUI，
// 文件里的 theme/mode/theme_file 全部静默失效，只有 env 路径生效）
func TestLoadFileCarriesTUISection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := "llm:\n  base_url: x\n  api_key: k\n  model: m\n" +
		"tui:\n  theme: dark\n  mode: app\n  theme_file: theme.yaml\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TUI.Theme != "dark" || cfg.TUI.Mode != "app" || cfg.TUI.ThemeFile != "theme.yaml" {
		t.Fatalf("tui section lost: %+v", cfg.TUI)
	}
}

// 数据目录解析：空值填默认（home 直下与安装族同根）、环境变量覆盖、文件段带入
func TestStorageDataDir(t *testing.T) {
	t.Parallel()

	// 默认填充走注入的主目录；用户级与系统级配置路径同样注入为不存在路径，
	// 避免捡到本机真实配置（曾因本机 aruing connect 写入的用户级配置击穿「无 LLM 须报错」断言）
	cfg, _, err := LoadResolvedWith("", ResolveOptions{
		Cwd:           t.TempDir(),
		UserHomeDir:   "/home/tester",
		UserConfigDir: "/home/tester/.config",
		SystemPath:    "/home/tester/.config/aruing-system",
		LookupEnv:     func(string) (string, bool) { return "", false },
	})
	if err == nil {
		t.Fatal("want LLM validation error")
	}
	// 数据目录默认值在 LLM 校验前已填好（产品路径永远磁盘）
	if cfg.Storage.DataDir != filepath.Join("/home/tester", ".aruing", "data") {
		t.Fatalf("default data dir: %q", cfg.Storage.DataDir)
	}

	// 环境变量覆盖默认（同样注入不存在的配置路径，与首页链隔离一致）
	cfg, _, err = LoadResolvedWith("", ResolveOptions{
		Cwd:           t.TempDir(),
		UserHomeDir:   "/home/tester",
		UserConfigDir: "/home/tester/.config",
		SystemPath:    "/home/tester/.config/aruing-system",
		LookupEnv: func(k string) (string, bool) {
			switch k {
			case "ARUING_STORAGE_DATA_DIR":
				return "/data/env", true
			case "ARUING_LLM_BASE_URL":
				return "https://x/v1", true
			case "ARUING_LLM_API_KEY":
				return "k", true
			case "ARUING_LLM_MODEL":
				return "m", true
			}
			return "", false
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Storage.DataDir != "/data/env" {
		t.Fatalf("env data dir: %q", cfg.Storage.DataDir)
	}

	// 文件 storage 段带入（漏拷防护：段必须在 LoadFile 出现）
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(`
llm:
  base_url: https://x/v1
  api_key: k
  model: m
storage:
  data_dir: /data/from-file
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgFromFile, _, errFromFile := LoadResolvedWith(path, ResolveOptions{UserHomeDir: "/home/tester"})
	if errFromFile != nil {
		t.Fatal(errFromFile)
	}
	if cfgFromFile.Storage.DataDir != "/data/from-file" {
		t.Fatalf("file data dir: %q", cfg.Storage.DataDir)
	}
}

// 文件 telemetry 段必须完整带入（漏拷防护：照 TUI/storage 前科钉住）
func TestLoadFileCarriesTelemetrySection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := "telemetry:\n  enabled: true\n  endpoint: localhost:4317\n  service_name: test-svc\n  insecure: true\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Telemetry.Enabled || cfg.Telemetry.Endpoint != "localhost:4317" ||
		cfg.Telemetry.ServiceName != "test-svc" || !cfg.Telemetry.Insecure {
		t.Fatalf("telemetry section lost: %+v", cfg.Telemetry)
	}
}
