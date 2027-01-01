package goluu

import "net/http"

// traceTransport 在发起下游请求时自动注入 W3C traceparent / tracestate。
type traceTransport struct {
	base http.RoundTripper
}

// RoundTrip 注入 trace 头后转发请求；已有 traceparent 时不覆盖。
func (t *traceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get(TraceparentHeader) == "" {
		InjectTrace(req.Context(), req.Header)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

// NewHTTPClient 返回一个会自动透传 trace 信息的 http.Client。
// 传入 nil 时基于默认 http.Client 创建。
func NewHTTPClient(base *http.Client) *http.Client {
	if base == nil {
		base = &http.Client{}
	}
	c := *base
	c.Transport = &traceTransport{base: base.Transport}
	return &c
}
