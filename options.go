package goluu

import (
	"embed"
	"log/slog"
	"net/http"
)

// Option 自定义 App 的构造行为。
type Option func(*options)

type options struct {
	configPath    string
	config        *Config
	envPrefix     string
	logger        *slog.Logger
	middlewares   []func(http.Handler) http.Handler
	bizConfigPath string
	bizTarget     any
	serviceName   string

	httpEnabled *bool
	httpAddr    string

	embedConfigFS   *embed.FS
	embedConfigPath string
}

// defaultOptions 返回默认选项：环境变量前缀 APP_。
func defaultOptions() *options {
	return &options{envPrefix: "APP_"}
}

// WithConfigPath 从磁盘 YAML 文件加载框架配置；不提供时使用默认值与环境变量覆盖。
func WithConfigPath(path string) Option {
	return func(o *options) { o.configPath = path }
}

// WithConfig 直接传入配置对象，跳过 YAML 加载与环境变量覆盖（仍会应用默认值与校验）。
func WithConfig(cfg *Config) Option {
	return func(o *options) { o.config = cfg }
}

// WithEnvPrefix 设置环境变量前缀，默认 "APP_"。
// 环境变量使用 "__" 表示配置层级，例如 APP_HTTP__ADDR=:9090。
func WithEnvPrefix(prefix string) Option {
	return func(o *options) { o.envPrefix = prefix }
}

// WithServiceName 覆盖配置中的 app.name。
func WithServiceName(name string) Option {
	return func(o *options) { o.serviceName = name }
}

// WithBizConfigFile 加载独立的业务配置 YAML 到 target（必须是非 nil 指针）。
// 业务配置使用严格解码，并支持 {service} 占位符；不混入框架 Config。
func WithBizConfigFile(path string, target any) Option {
	return func(o *options) {
		o.bizConfigPath = path
		o.bizTarget = target
	}
}

// WithLogger 使用自定义 slog.Logger。此时不会创建内置的多路输出。
func WithLogger(l *slog.Logger) Option {
	return func(o *options) { o.logger = l }
}

// WithMiddleware 在默认中间件链末尾追加自定义中间件（仅在启用 HTTP 时生效）。
func WithMiddleware(mw ...func(http.Handler) http.Handler) Option {
	return func(o *options) { o.middlewares = append(o.middlewares, mw...) }
}

// WithHTTP 显式启用 HTTP server 并设置监听地址；addr 为空时使用默认 ":8080"。
func WithHTTP(addr string) Option {
	return func(o *options) {
		enabled := true
		o.httpEnabled = &enabled
		o.httpAddr = addr
	}
}

// WithoutHTTP 禁用 HTTP server（例如纯 NATS + TCP 服务）。
func WithoutHTTP() Option {
	return func(o *options) {
		enabled := false
		o.httpEnabled = &enabled
	}
}

// WithEmbeddedConfig 从 embed.FS 加载 YAML 配置。
func WithEmbeddedConfig(fs embed.FS, path string) Option {
	return func(o *options) {
		o.embedConfigFS = &fs
		o.embedConfigPath = path
	}
}
