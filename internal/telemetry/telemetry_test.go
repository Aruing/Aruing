package telemetry_test

import (
	"context"
	"encoding/json"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Aruing/Aruing/internal/config"
	"github.com/Aruing/Aruing/internal/core"
	"github.com/Aruing/Aruing/internal/telemetry"
	"github.com/Aruing/Aruing/internal/tools"
	"github.com/Aruing/Aruing/internal/tools/toolstest"
)

// installMemoryExporter 注入内存 exporter 并返回恢复 noop 的 cleanup 函数
func installMemoryExporter(t *testing.T) *tracetest.InMemoryExporter {
	t.Helper()
	exp := tracetest.NewInMemoryExporter()
	sdkTP := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	otel.SetTracerProvider(sdkTP)
	t.Cleanup(func() {
		sdkTP.Shutdown(context.Background())                                  //nolint:errcheck
		telemetry.New(context.Background(), config.Telemetry{Enabled: false}) //nolint:errcheck
	})
	return exp
}

// TestNew_Disabled：Enabled=false 时返回无错，Shutdown 无错
func TestNew_Disabled(t *testing.T) {
	tp, err := telemetry.New(context.Background(), config.Telemetry{Enabled: false})
	if err != nil {
		t.Fatalf("New(disabled): unexpected error: %v", err)
	}
	if err := tp.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown(noop): unexpected error: %v", err)
	}
}

// TestNew_EnabledNoEndpoint：Enabled=true 且 Endpoint 为空时必须报错
func TestNew_EnabledNoEndpoint(t *testing.T) {
	_, err := telemetry.New(context.Background(), config.Telemetry{Enabled: true, Endpoint: ""})
	if err == nil {
		t.Fatal("New(enabled, no endpoint): expected error, got nil")
	}
}

// TestNew_Disabled_NoopSpan：Disabled 后 otel.Tracer 产生的 span IsRecording=false
func TestNew_Disabled_NoopSpan(t *testing.T) {
	tp, err := telemetry.New(context.Background(), config.Telemetry{Enabled: false})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := tp.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown(noop): unexpected error: %v", err)
	}

	_, span := otel.Tracer("aruing").Start(context.Background(), "test.op")
	defer span.End()
	if span.IsRecording() {
		t.Error("noop provider: span.IsRecording() should be false")
	}
}

// TestDispatcher_ToolCallSpan：aruing.tool.call span 必须含 tool.name / task.id；
// Evidence.Raw 不得出现在任何 attribute key/value 中（隐私底线）。
func TestDispatcher_ToolCallSpan(t *testing.T) {
	exp := installMemoryExporter(t)

	// 注册 fake 工具
	reg := tools.NewRegistry()
	fakeTool := toolstest.NewFakeListPodsTool()
	if err := reg.Register(fakeTool); err != nil {
		t.Fatalf("register fake tool: %v", err)
	}
	dispatcher := tools.NewDispatcher(reg, nil)

	task := core.Task{
		ID:        "t_test001",
		RunID:     "run_test001",
		ToolName:  fakeTool.Spec().Name,
		Arguments: json.RawMessage(`{}`),
	}

	ev, err := dispatcher.Execute(context.Background(), task)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if ev == nil {
		t.Fatal("evidence is nil")
	}

	spans := exp.GetSpans()
	if len(spans) == 0 {
		t.Fatal("no spans recorded")
	}

	// 找 aruing.tool.call span
	var toolSpan *tracetest.SpanStub
	for i := range spans {
		if spans[i].Name == "aruing.tool.call" {
			toolSpan = &spans[i]
			break
		}
	}
	if toolSpan == nil {
		t.Fatalf("span aruing.tool.call not found; got: %v", spanNames(spans))
	}

	attrs := attrMap(toolSpan)
	for _, key := range []string{"tool.name", "task.id"} {
		if _, ok := attrs[key]; !ok {
			t.Errorf("span missing attribute %q; attrs: %v", key, attrs)
		}
	}
	if attrs["tool.name"] != fakeTool.Spec().Name {
		t.Errorf("tool.name = %q, want %q", attrs["tool.name"], fakeTool.Spec().Name)
	}
	if attrs["task.id"] != task.ID {
		t.Errorf("task.id = %q, want %q", attrs["task.id"], task.ID)
	}

	// Raw 不得出现在 attribute 的 key 或 value 中
	rawContent := string(ev.Raw)
	for k, v := range attrs {
		if k == "raw" || k == "evidence.raw" {
			t.Errorf("attribute key %q must not carry Raw content", k)
		}
		if rawContent != "" && v == rawContent {
			t.Errorf("attribute %q value equals Evidence.Raw — Raw must not be sent to telemetry", k)
		}
	}
}

// --- helpers ---

func spanNames(spans tracetest.SpanStubs) []string {
	names := make([]string, len(spans))
	for i, s := range spans {
		names[i] = s.Name
	}
	return names
}

func attrMap(s *tracetest.SpanStub) map[string]string {
	m := make(map[string]string, len(s.Attributes))
	for _, kv := range s.Attributes {
		m[string(kv.Key)] = kv.Value.AsString()
	}
	return m
}
