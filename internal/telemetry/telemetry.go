// 观测接入包：OTel trace provider 生命周期封装
//
// Enabled=false（默认）时返回 noop provider，零网络调用、零性能影响。
// Enabled=true 时初始化 OTLP gRPC exporter；连不上端点时 New 明确失败，
// 不静默回落 noop（#18：不用假成功掩盖配置错误）。
//
// 只暴露两个符号：Provider（持有 Shutdown）+ New（构造）。
// 包内不引用 internal/core / internal/agent，无业务依赖。
package telemetry

import (
	"context"
	"fmt"
	"net"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace/noop"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/Aruing/Aruing/internal/config"
)

// Provider 封装 TracerProvider 生命周期。
// Shutdown 由 cmd/aruing 在进程退出前调用，确保已缓冲的 span 全部刷出。
type Provider struct {
	sdk *sdktrace.TracerProvider // 仅 Enabled=true 时非空
}

// New 按配置初始化 provider 并设为全局 OTel provider。
//
//   - Enabled=false：设置 noop provider，后续 otel.Tracer 全部为空操作
//   - Enabled=true：初始化 OTLP gRPC exporter，连不上端点时返回错误
func New(ctx context.Context, cfg config.Telemetry) (*Provider, error) {
	if !cfg.Enabled {
		otel.SetTracerProvider(noop.NewTracerProvider())
		return &Provider{}, nil
	}
	if cfg.Endpoint == "" {
		return nil, fmt.Errorf("telemetry: endpoint is required when enabled=true")
	}

	svcName := cfg.ServiceName
	if svcName == "" {
		svcName = "aruing"
	}

	res, err := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName(svcName)),
	)
	if err != nil {
		return nil, fmt.Errorf("telemetry: build resource: %w", err)
	}

	dialOpts := []grpc.DialOption{}
	if cfg.Insecure {
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	} else {
		// Insecure=false（默认）：显式启用 TLS，不依赖 gRPC 内部默认（默认亦为 insecure）
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(credentials.NewTLS(nil)))
	}

	exp, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(cfg.Endpoint),
		otlptracegrpc.WithDialOption(dialOpts...),
	)
	if err != nil {
		return nil, fmt.Errorf("telemetry: create OTLP exporter: %w", err)
	}

	// OTLP gRPC exporter 默认惰性连接，New 成功不代表端点可达。
	// 做一次 TCP 探测满足「连不上端点启动明确失败」的设计要求（#18）；
	// 超时 5 秒：本地 Phoenix 毫秒级应答，远端网络问题不应长时间卡启动
	probe, dialErr := net.DialTimeout("tcp", cfg.Endpoint, 5*time.Second)
	if dialErr != nil {
		exp.Shutdown(context.Background()) //nolint:errcheck
		return nil, fmt.Errorf("telemetry: cannot reach endpoint %s: %w", cfg.Endpoint, dialErr)
	}
	probe.Close()

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	return &Provider{sdk: tp}, nil
}

// Shutdown 刷出缓冲 span 并关闭 exporter；noop provider 直接返回 nil。
func (p *Provider) Shutdown(ctx context.Context) error {
	if p == nil || p.sdk == nil {
		return nil
	}
	return p.sdk.Shutdown(ctx)
}
