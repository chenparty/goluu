package goluu

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestParseTraceparent 验证 W3C traceparent 的解析与校验。
func TestParseTraceparent(t *testing.T) {
	valid := "00-" + strings.Repeat("a", 32) + "-" + strings.Repeat("b", 16) + "-01"
	tc, err := ParseTraceparent(valid)
	if err != nil {
		t.Fatalf("ParseTraceparent: %v", err)
	}
	if tc.TraceID != strings.Repeat("a", 32) || tc.SpanID != strings.Repeat("b", 16) || tc.Flags != 1 {
		t.Fatalf("unexpected trace context: %+v", tc)
	}
	if tc.Traceparent() != valid {
		t.Fatalf("Traceparent = %q, want %q", tc.Traceparent(), valid)
	}

	invalid := []string{
		"",
		"00-short-1234-01",
		"00-" + strings.Repeat("0", 32) + "-" + strings.Repeat("b", 16) + "-01",
		"ff-" + strings.Repeat("a", 32) + "-" + strings.Repeat("b", 16) + "-01",
		"00-" + strings.Repeat("a", 32) + "-" + strings.Repeat("b", 16) + "-01-extra",
	}
	for _, v := range invalid {
		if _, err := ParseTraceparent(v); err == nil {
			t.Fatalf("expected error for %q", v)
		}
	}
}

// TestStartSpanAndCarrier 验证 span 延续、Carrier 注入与提取。
func TestStartSpanAndCarrier(t *testing.T) {
	ctx, parent := StartSpan(context.Background())
	ctx, child := StartSpan(ctx)
	if child.TraceID != parent.TraceID {
		t.Fatalf("trace id changed: %s != %s", child.TraceID, parent.TraceID)
	}
	if child.SpanID == parent.SpanID {
		t.Fatal("child span id should differ from parent")
	}

	header := http.Header{}
	InjectTrace(ctx, header)
	if header.Get(TraceparentHeader) != child.Traceparent() {
		t.Fatalf("injected traceparent = %q", header.Get(TraceparentHeader))
	}
	extracted, ok := ExtractTrace(context.Background(), header)
	if !ok {
		t.Fatal("ExtractTrace failed")
	}
	got, _ := TraceFromContext(extracted)
	if got.TraceID != child.TraceID || got.SpanID != child.SpanID {
		t.Fatalf("extracted = %+v, want trace=%s span=%s", got, child.TraceID, child.SpanID)
	}
}

// TestTraceMiddleware 验证入站请求自动创建 trace。
func TestTraceMiddleware(t *testing.T) {
	incoming := "00-" + strings.Repeat("c", 32) + "-" + strings.Repeat("d", 16) + "-01"
	var got TraceContext
	handler := TraceMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = TraceFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(TraceparentHeader, incoming)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if got.TraceID != strings.Repeat("c", 32) {
		t.Fatalf("trace id = %q", got.TraceID)
	}
	if got.SpanID == strings.Repeat("d", 16) {
		t.Fatal("middleware should create a new span id")
	}
}

// roundTripFunc 是测试用 RoundTripper 适配器。
type roundTripFunc func(*http.Request) (*http.Response, error)

// RoundTrip 调用测试函数。
func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestHTTPClientInjectsTrace 验证下游 HTTP 请求自动透传 traceparent。
func TestHTTPClientInjectsTrace(t *testing.T) {
	var got string
	client := NewHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		got = r.Header.Get(TraceparentHeader)
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: http.Header{}}, nil
	})})
	ctx := WithTraceContext(context.Background(), TraceContext{
		TraceID: strings.Repeat("e", 32),
		SpanID:  strings.Repeat("f", 16),
		Flags:   1,
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.com", nil)
	if _, err := client.Do(req); err != nil {
		t.Fatalf("client.Do: %v", err)
	}
	if got == "" || !strings.HasPrefix(got, "00-") {
		t.Fatalf("traceparent = %q", got)
	}
}
