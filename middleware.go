package goluu

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

type requestIDKey struct{}

// RequestIDFromContext 返回当前请求的 request_id，缺失时为空串。
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(requestIDKey{}).(string)
	return v
}

// requestIDMiddleware 为请求分配 request_id（优先复用入站 X-Request-ID），并写入响应头。
func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := r.Header.Get("X-Request-ID")
		if len(rid) == 0 || len(rid) > 128 {
			rid = randomHex(8)
		}
		w.Header().Set("X-Request-ID", rid)
		ctx := context.WithValue(r.Context(), requestIDKey{}, rid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// statusWriter 包装 http.ResponseWriter 以记录状态码与响应字节数。
type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

// WriteHeader 记录首次写入的状态码。
func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

// Write 写入响应并累计字节数。
func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}

// Unwrap 暴露底层 ResponseWriter，支持 http.ResponseController 的 Flush/Hijack 等能力。
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// accessLog 记录访问日志；trace_id / span_id 由日志 handler 自动注入。
func accessLog(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ww := &statusWriter{ResponseWriter: w}
			start := time.Now()
			defer func() {
				status := ww.status
				if status == 0 {
					status = http.StatusOK
				}
				logger.LogAttrs(r.Context(), slog.LevelInfo, "http request",
					slog.String("request_id", RequestIDFromContext(r.Context())),
					slog.String("method", r.Method),
					slog.String("path", r.URL.Path),
					slog.Int("status", status),
					slog.Int("bytes", ww.bytes),
					slog.Duration("latency", time.Since(start)),
				)
			}()
			next.ServeHTTP(ww, r)
		})
	}
}

// recoverer 捕获 panic，记录堆栈并返回统一 JSON 500。
func recoverer(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.LogAttrs(r.Context(), slog.LevelError, "panic recovered",
						slog.Any("panic", rec),
						slog.String("stack", string(debug.Stack())),
						slog.String("path", r.URL.Path),
					)
					writeError(w, r, http.StatusInternalServerError, CodeInternal, "internal error", nil)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// timeoutMiddleware 给请求上下文附加超时；超时控制依赖业务代码尊重 ctx。
func timeoutMiddleware(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if timeout <= 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// notFoundWriter 捕获 ServeMux 默认的纯文本 404/405 响应，以便改写为统一 JSON 错误体。
type notFoundWriter struct {
	http.ResponseWriter
	intercept bool
	status    int
}

// WriteHeader 拦截非 JSON 的 404/405。
func (w *notFoundWriter) WriteHeader(status int) {
	if (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) &&
		!strings.Contains(w.Header().Get("Content-Type"), "application/json") {
		w.intercept = true
		w.status = status
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

// Write 拦截期间丢弃 ServeMux 的纯文本响应体。
func (w *notFoundWriter) Write(p []byte) (int, error) {
	if w.intercept {
		return len(p), nil
	}
	return w.ResponseWriter.Write(p)
}

// Unwrap 暴露底层 ResponseWriter，支持 http.ResponseController。
func (w *notFoundWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// jsonErrorFallback 将标准库 ServeMux 默认的 404/405 纯文本响应转换为统一 JSON 错误体。
func jsonErrorFallback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nw := &notFoundWriter{ResponseWriter: w}
		next.ServeHTTP(nw, r)
		if !nw.intercept {
			return
		}
		w.Header().Del("Content-Type")
		w.Header().Del("X-Content-Type-Options")
		if nw.status == http.StatusMethodNotAllowed {
			writeError(w, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed", nil)
			return
		}
		writeError(w, r, http.StatusNotFound, CodeNotFound, "not found", nil)
	})
}

// throttle 是非阻塞并发限流：无空闲槽位时立即返回 429。
func throttle(limit int) func(http.Handler) http.Handler {
	sem := make(chan struct{}, limit)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
				next.ServeHTTP(w, r)
			default:
				writeError(w, r, http.StatusTooManyRequests, CodeTooManyRequests, "too many requests", nil)
			}
		})
	}
}
