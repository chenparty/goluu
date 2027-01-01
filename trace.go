package goluu

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const (
	// TraceparentHeader 是 W3C Trace Context 标准传播头。
	TraceparentHeader = "traceparent"
	// TracestateHeader 是可选的 W3C Trace Context 厂商状态头。
	TracestateHeader = "tracestate"
	// TraceFlagsSampled 表示链路被采样。
	TraceFlagsSampled byte = 0x01
)

// Carrier 抽象 HTTP Header 与 NATS Header 的读写接口。
type Carrier interface {
	Get(key string) string
	Set(key, value string)
}

// TraceContext 表示 W3C Trace Context。
type TraceContext struct {
	TraceID    string
	SpanID     string
	Flags      byte
	TraceState string
}

// NewTraceContext 创建一个新的 root trace（默认 sampled）。
func NewTraceContext() TraceContext {
	return TraceContext{
		TraceID: newTraceID(),
		SpanID:  newSpanID(),
		Flags:   TraceFlagsSampled,
	}
}

// Traceparent 按 W3C 格式渲染 traceparent；无效时返回空串。
func (tc TraceContext) Traceparent() string {
	if !tc.Valid() {
		return ""
	}
	return fmt.Sprintf("00-%s-%s-%02x", tc.TraceID, tc.SpanID, tc.Flags)
}

// Valid 判断 trace_id 与 span_id 是否合法。
func (tc TraceContext) Valid() bool {
	return validTraceID(tc.TraceID) && validSpanID(tc.SpanID)
}

// ParseTraceparent 校验并解析 W3C traceparent。
func ParseTraceparent(value string) (TraceContext, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return TraceContext{}, errors.New("empty traceparent")
	}
	parts := strings.Split(value, "-")
	if len(parts) < 4 {
		return TraceContext{}, errors.New("traceparent must have at least four fields")
	}
	version := strings.ToLower(parts[0])
	if len(version) != 2 || !isHex(version) || version == "ff" {
		return TraceContext{}, errors.New("traceparent has an invalid version")
	}
	if version == "00" && len(parts) != 4 {
		return TraceContext{}, errors.New("version 00 traceparent must have exactly four fields")
	}
	traceID := strings.ToLower(parts[1])
	spanID := strings.ToLower(parts[2])
	flags := strings.ToLower(parts[3])
	if !validTraceID(traceID) {
		return TraceContext{}, errors.New("traceparent has an invalid trace-id")
	}
	if !validSpanID(spanID) {
		return TraceContext{}, errors.New("traceparent has an invalid parent-id")
	}
	if len(flags) != 2 || !isHex(flags) {
		return TraceContext{}, errors.New("traceparent has invalid trace-flags")
	}
	flagValue, err := strconv.ParseUint(flags, 16, 8)
	if err != nil {
		return TraceContext{}, fmt.Errorf("parse traceparent trace-flags: %w", err)
	}
	return TraceContext{
		TraceID: traceID,
		SpanID:  spanID,
		Flags:   byte(flagValue),
	}, nil
}

// WithTraceContext 将 TraceContext 写入 context。
func WithTraceContext(ctx context.Context, tc TraceContext) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, traceContextKey{}, tc)
}

// TraceFromContext 从 context 读取 TraceContext。
func TraceFromContext(ctx context.Context) (TraceContext, bool) {
	if ctx == nil {
		return TraceContext{}, false
	}
	tc, ok := ctx.Value(traceContextKey{}).(TraceContext)
	if !ok || !tc.Valid() {
		return TraceContext{}, false
	}
	return tc, true
}

// TraceIDFromContext 返回当前 trace_id，缺失时为空串。
func TraceIDFromContext(ctx context.Context) string {
	tc, _ := TraceFromContext(ctx)
	return tc.TraceID
}

// SpanIDFromContext 返回当前 span_id，缺失时为空串。
func SpanIDFromContext(ctx context.Context) string {
	tc, _ := TraceFromContext(ctx)
	return tc.SpanID
}

// StartSpan 延续已有 trace 生成新 span，或创建新的 root trace。
func StartSpan(ctx context.Context) (context.Context, TraceContext) {
	next, ok := TraceFromContext(ctx)
	if !ok {
		next = NewTraceContext()
	} else {
		next.SpanID = newSpanID()
	}
	return WithTraceContext(ctx, next), next
}

// ExtractTrace 从 carrier 读取 traceparent / tracestate。
func ExtractTrace(ctx context.Context, carrier Carrier) (context.Context, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	if carrier == nil {
		return ctx, false
	}
	tc, err := ParseTraceparent(carrier.Get(TraceparentHeader))
	if err != nil {
		return ctx, false
	}
	tc.TraceState = carrier.Get(TracestateHeader)
	return WithTraceContext(ctx, tc), true
}

// InjectTrace 将 context 中的 trace 信息写入 carrier。
func InjectTrace(ctx context.Context, carrier Carrier) {
	if carrier == nil {
		return
	}
	tc, ok := TraceFromContext(ctx)
	if !ok {
		return
	}
	carrier.Set(TraceparentHeader, tc.Traceparent())
	if tc.TraceState != "" {
		carrier.Set(TracestateHeader, tc.TraceState)
	}
}

// TraceMiddleware 提取入站 W3C trace 并为请求创建新 span。
func TraceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, _ := ExtractTrace(r.Context(), r.Header)
		ctx, _ = StartSpan(ctx)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type traceContextKey struct{}

// newTraceID 生成 32 位非全零十六进制 trace_id。
func newTraceID() string { return randomHex(16) }

// newSpanID 生成 16 位非全零十六进制 span_id。
func newSpanID() string { return randomHex(8) }

// randomHex 生成指定字节数的非全零随机十六进制字符串。
func randomHex(size int) string {
	b := make([]byte, size)
	for {
		_, _ = rand.Read(b)
		allZero := true
		for _, v := range b {
			if v != 0 {
				allZero = false
				break
			}
		}
		if !allZero {
			return hex.EncodeToString(b)
		}
	}
}

// validTraceID 判断是否为 32 位非全零小写十六进制。
func validTraceID(v string) bool {
	return len(v) == 32 && isLowerHex(v) && v != strings.Repeat("0", 32)
}

// validSpanID 判断是否为 16 位非全零小写十六进制。
func validSpanID(v string) bool {
	return len(v) == 16 && isLowerHex(v) && v != strings.Repeat("0", 16)
}

// isLowerHex 判断是否全部为小写十六进制字符。
func isLowerHex(v string) bool {
	for _, r := range v {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// isHex 判断是否全部为十六进制字符（大小写均可）。
func isHex(v string) bool {
	for _, r := range v {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}
