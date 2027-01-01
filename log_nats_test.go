package goluu

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

// capturePublisher 记录发布到 NATS 的日志消息。
type capturePublisher struct {
	subject string
	data    []byte
}

// Publish 实现 logPublisher 接口。
func (p *capturePublisher) Publish(_ context.Context, subject string, data []byte) error {
	p.subject = subject
	p.data = data
	return nil
}

// TestNATSLogHandler 验证日志编码为 JSON 并包含 service 与 trace 字段。
func TestNATSLogHandler(t *testing.T) {
	pub := &capturePublisher{}
	ref := &logPublisherRef{}
	ref.SetPublisher(pub)

	h := slog.Handler(&natsLogHandler{ref: ref, subject: "logs.demo", level: slog.LevelInfo})
	h = h.WithAttrs([]slog.Attr{slog.String("service", "demo")})
	logger := slog.New(&traceHandler{next: h})

	ctx := WithTraceContext(context.Background(), TraceContext{
		TraceID: strings.Repeat("a", 32),
		SpanID:  strings.Repeat("b", 16),
		Flags:   1,
	})
	logger.InfoContext(ctx, "hello", "k", "v")

	if pub.subject != "logs.demo" {
		t.Fatalf("subject = %q", pub.subject)
	}
	var payload map[string]any
	if err := json.Unmarshal(pub.data, &payload); err != nil {
		t.Fatalf("decode payload: %v (data=%s)", err, pub.data)
	}
	if payload["service"] != "demo" || payload["msg"] != "hello" || payload["k"] != "v" {
		t.Fatalf("unexpected payload: %+v", payload)
	}
	if payload["trace_id"] != strings.Repeat("a", 32) || payload["span_id"] != strings.Repeat("b", 16) {
		t.Fatalf("trace fields missing: %+v", payload)
	}
}
