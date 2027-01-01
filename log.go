package goluu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// parseLogLevel 将字符串解析为 slog.Level。
func parseLogLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unknown log level %q (want debug, info, warn or error)", s)
	}
}

// logPublisher 抽象日志到 NATS 的发布能力，便于测试替换。
type logPublisher interface {
	Publish(ctx context.Context, subject string, data []byte) error
}

// logPublisherRef 保存运行期才可用的 NATS 发布器（启动前/关闭后为 nil）。
type logPublisherRef struct {
	mu  sync.RWMutex
	pub logPublisher
}

// SetPublisher 设置或清空发布器。
func (r *logPublisherRef) SetPublisher(pub logPublisher) {
	r.mu.Lock()
	r.pub = pub
	r.mu.Unlock()
}

// Publish 将日志发布到 NATS；未连接时静默丢弃。
func (r *logPublisherRef) Publish(ctx context.Context, subject string, data []byte) error {
	r.mu.RLock()
	pub := r.pub
	r.mu.RUnlock()
	if pub == nil {
		return nil
	}
	return pub.Publish(ctx, subject, data)
}

// loggingSetup 保存初始化后的日志组件。
type loggingSetup struct {
	logger       *slog.Logger
	closers      []io.Closer
	publisherRef *logPublisherRef
}

// initLogging 根据配置构造多路输出日志器。
func initLogging(cfg *Config, custom *slog.Logger) (*loggingSetup, error) {
	serviceAttr := slog.String("service", cfg.App.Name)
	if custom != nil {
		h := custom.Handler().WithAttrs([]slog.Attr{serviceAttr})
		return &loggingSetup{logger: slog.New(&traceHandler{next: h})}, nil
	}

	var (
		handlers []slog.Handler
		closers  []io.Closer
		ref      = &logPublisherRef{}
	)

	for _, out := range cfg.Log.Outputs {
		level, err := parseLogLevel(out.Level)
		if err != nil {
			closeAll(closers)
			return nil, err
		}

		var h slog.Handler
		switch out.Type {
		case "stdout":
			h = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
		case "file":
			f, err := openLogFile(out.File)
			if err != nil {
				closeAll(closers)
				return nil, fmt.Errorf("goluu: open log file %q: %w", out.File, err)
			}
			closers = append(closers, f)
			h = slog.NewJSONHandler(f, &slog.HandlerOptions{Level: level})
		case "nats":
			h = &natsLogHandler{ref: ref, subject: out.Subject, level: level}
		default:
			closeAll(closers)
			return nil, fmt.Errorf("goluu: unsupported log output type %q", out.Type)
		}
		h = h.WithAttrs([]slog.Attr{serviceAttr})
		handlers = append(handlers, h)
	}

	if len(handlers) == 0 {
		closeAll(closers)
		return nil, errors.New("goluu: no log outputs configured")
	}

	logger := slog.New(&traceHandler{next: &fanoutHandler{handlers: handlers}})
	return &loggingSetup{logger: logger, closers: closers, publisherRef: ref}, nil
}

// openLogFile 创建父目录并以追加模式打开日志文件。
func openLogFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
}

// closeAll 关闭已打开的资源。
func closeAll(closers []io.Closer) {
	for _, c := range closers {
		_ = c.Close()
	}
}

// closeLogging 关闭日志文件资源。
func (s *loggingSetup) close() error {
	if s == nil {
		return nil
	}
	if s.publisherRef != nil {
		s.publisherRef.SetPublisher(nil)
	}
	var errs []error
	for _, c := range s.closers {
		if err := c.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	s.closers = nil
	return errors.Join(errs...)
}

// traceHandler 从 context 读取 W3C trace 信息并注入 trace_id / span_id。
type traceHandler struct {
	next slog.Handler
}

// Enabled 透传内层 handler 的级别判断。
func (h *traceHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

// Handle 为带 trace 上下文的日志记录注入 trace_id / span_id。
func (h *traceHandler) Handle(ctx context.Context, record slog.Record) error {
	if tc, ok := TraceFromContext(ctx); ok {
		record = record.Clone()
		record.AddAttrs(
			slog.String("trace_id", tc.TraceID),
			slog.String("span_id", tc.SpanID),
		)
	}
	return h.next.Handle(ctx, record)
}

// WithAttrs 透传预置属性。
func (h *traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &traceHandler{next: h.next.WithAttrs(attrs)}
}

// WithGroup 透传分组。
func (h *traceHandler) WithGroup(name string) slog.Handler {
	return &traceHandler{next: h.next.WithGroup(name)}
}

// fanoutHandler 将同一条日志分发给多个输出。
type fanoutHandler struct {
	handlers []slog.Handler
}

// Enabled 任一输出启用即启用。
func (h *fanoutHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, hh := range h.handlers {
		if hh.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

// Handle 分发给所有启用的输出，并合并错误。
func (h *fanoutHandler) Handle(ctx context.Context, record slog.Record) error {
	var errs []error
	for _, hh := range h.handlers {
		if !hh.Enabled(ctx, record.Level) {
			continue
		}
		if err := hh.Handle(ctx, record.Clone()); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// WithAttrs 将属性传递给所有输出。
func (h *fanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	next := make([]slog.Handler, len(h.handlers))
	for i, hh := range h.handlers {
		next[i] = hh.WithAttrs(attrs)
	}
	return &fanoutHandler{handlers: next}
}

// WithGroup 将分组传递给所有输出。
func (h *fanoutHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := make([]slog.Handler, len(h.handlers))
	for i, hh := range h.handlers {
		next[i] = hh.WithGroup(name)
	}
	return &fanoutHandler{handlers: next}
}

// natsLogHandler 将日志编码为 JSON 后发布到 NATS 普通主题（pub/sub）。
// 发布失败会被忽略，避免日志系统异常反向拖垮业务。
type natsLogHandler struct {
	ref     *logPublisherRef
	subject string
	level   slog.Level
	attrs   []slog.Attr
	groups  []string
}

// Enabled 按配置级别过滤。
func (h *natsLogHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level
}

// Handle 编码 JSON 并发布到 NATS，附带 trace 与属性字段。
func (h *natsLogHandler) Handle(ctx context.Context, record slog.Record) error {
	payload := make(map[string]any, 8+len(h.attrs)+record.NumAttrs())
	if !record.Time.IsZero() {
		payload["time"] = record.Time.Format(time.RFC3339Nano)
	}
	payload["level"] = record.Level.String()
	payload["msg"] = record.Message
	for _, a := range h.attrs {
		addLogAttr(payload, h.groups, a)
	}
	record.Attrs(func(a slog.Attr) bool {
		addLogAttr(payload, h.groups, a)
		return true
	})
	if tc, ok := TraceFromContext(ctx); ok {
		if _, exists := payload["trace_id"]; !exists {
			payload["trace_id"] = tc.TraceID
		}
		if _, exists := payload["span_id"]; !exists {
			payload["span_id"] = tc.SpanID
		}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	_ = h.ref.Publish(ctx, h.subject, data)
	return nil
}

// WithAttrs 保存预置属性。
func (h *natsLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	next := *h
	next.attrs = append(append([]slog.Attr{}, h.attrs...), attrs...)
	return &next
}

// WithGroup 保存分组前缀。
func (h *natsLogHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := *h
	next.groups = append(append([]string{}, h.groups...), name)
	return &next
}

// addLogAttr 将 slog.Attr 写入 map，嵌套 group 扁平化为 group.key。
func addLogAttr(m map[string]any, groups []string, a slog.Attr) {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return
	}
	if a.Value.Kind() == slog.KindGroup {
		prefix := append(append([]string{}, groups...), a.Key)
		for _, sub := range a.Value.Group() {
			addLogAttr(m, prefix, sub)
		}
		return
	}
	key := a.Key
	if len(groups) > 0 {
		key = strings.Join(groups, ".") + "." + key
	}
	m[key] = a.Value.Any()
}

// loggerKey 是请求上下文中 logger 的键。
type loggerKey struct{}

// withLogger 将当前 App 的 logger 注入请求上下文。
func withLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), loggerKey{}, logger)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// loggerFromContext 返回上下文中的 logger，缺失时回退到 slog.Default()。
func loggerFromContext(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok && l != nil {
		return l
	}
	return slog.Default()
}
