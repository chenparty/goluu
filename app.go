package goluu

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

var (
	// ErrAlreadyRunning 表示 Run 被重复调用。
	ErrAlreadyRunning = errors.New("goluu: application is already running")
)

// StartHook 在 NATS 连接完成、HTTP 启动之前执行，用于订阅消息或初始化自定义资源。
type StartHook func(context.Context) error

// CloseHook 在优雅关闭期间执行；多个 hook 按注册逆序（LIFO）调用。
type CloseHook func() error

// App 是一个应用服务进程的运行时容器。
//
// 使用 New 创建 App，注册路由与 hooks 后调用 Run。一个 App 可以只启用 HTTP、
// 只启用 NATS、或两者同时启用；TCP、gRPC、定时任务等通过 OnStart/OnClose 接入。
type App struct {
	cfg         *Config
	biz         any
	logger      *slog.Logger
	logging     *loggingSetup
	mux         *http.ServeMux
	middlewares []func(http.Handler) http.Handler

	mu         sync.Mutex
	started    bool
	closing    bool
	runCtx     context.Context
	cancel     context.CancelFunc
	runErr     error
	fatalErr   error
	done       chan struct{}
	startHooks []StartHook
	closeHooks []CloseHook

	nats *NATSClient
	srv  *http.Server
}

// New 创建 App：加载并校验配置、初始化日志与业务配置，不访问任何网络。
// 网络连接、HTTP 监听、OnStart 钩子都在 Run 中执行。
func New(opts ...Option) (*App, error) {
	o := defaultOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(o)
		}
	}

	cfg, err := resolveConfig(o)
	if err != nil {
		return nil, err
	}

	var biz any
	if o.bizConfigPath != "" {
		if o.bizTarget == nil {
			return nil, errors.New("goluu: biz config target is required")
		}
		if err := loadBizConfig(o.bizConfigPath, cfg.App.Name, o.bizTarget); err != nil {
			return nil, err
		}
		biz = o.bizTarget
	} else if o.bizTarget != nil {
		return nil, errors.New("goluu: biz config target was provided without a biz config file")
	}

	logging, err := initLogging(cfg, o.logger)
	if err != nil {
		return nil, err
	}

	app := &App{
		cfg:     cfg,
		biz:     biz,
		logger:  logging.logger,
		logging: logging,
		mux:     http.NewServeMux(),
		done:    make(chan struct{}),
	}
	app.middlewares = append([]func(http.Handler) http.Handler(nil), o.middlewares...)
	if cfg.HTTP != nil {
		app.registerHealthRoutes()
	}
	return app, nil
}

// MustNew 是 New 的 panic 版本，适合在 main 中启动即失败即退出。
func MustNew(opts ...Option) *App {
	app, err := New(opts...)
	if err != nil {
		panic(err)
	}
	return app
}

// Config 返回当前配置。
func (a *App) Config() *Config { return a.cfg }

// Name 返回应用服务名称。
func (a *App) Name() string { return a.cfg.App.Name }

// Logger 返回应用日志器；带 ctx 的日志方法会自动附加 trace_id / span_id。
func (a *App) Logger() *slog.Logger { return a.logger }

// BizConfig 返回 WithBizConfigFile 传入的业务配置目标，未配置时为 nil。
func (a *App) BizConfig() any { return a.biz }

// NATS 返回 NATS 客户端；未配置或尚未连接时为 nil。
func (a *App) NATS() *NATSClient {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.nats
}

// HTTP 返回 HTTP 路由复用器。即使未启用 HTTP server 也可以提前注册路由。
func (a *App) HTTP() *http.ServeMux { return a.mux }

// Handle 在 HTTP mux 上注册路由。
func (a *App) Handle(pattern string, handler http.Handler) {
	a.mux.Handle(pattern, handler)
}

// HandleFunc 在 HTTP mux 上注册处理函数。
func (a *App) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	a.mux.HandleFunc(pattern, handler)
}

// Ready 检查应用当前是否就绪（目前检查已配置的 NATS 是否处于连接状态）。
func (a *App) Ready(ctx context.Context) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if a.cfg.NATS == nil {
		return nil
	}
	n := a.NATS()
	if n == nil || !n.IsConnected() {
		return errors.New("goluu: nats not ready")
	}
	return nil
}

// OnStart 注册启动钩子；必须在 Run 之前调用，按注册顺序执行。
func (a *App) OnStart(fn StartHook) error {
	if fn == nil {
		return errors.New("goluu: start hook must not be nil")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.started {
		return errors.New("goluu: start hooks must be registered before Run")
	}
	a.startHooks = append(a.startHooks, fn)
	return nil
}

// OnClose 注册关闭钩子；按注册逆序执行，可在 Run 前或 OnStart 中调用。
func (a *App) OnClose(fn CloseHook) error {
	if fn == nil {
		return errors.New("goluu: close hook must not be nil")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return errors.New("goluu: application is shutting down")
	}
	a.closeHooks = append(a.closeHooks, fn)
	return nil
}

// Run 启动应用并阻塞，直到收到 SIGINT/SIGTERM、ctx 取消或调用 Shutdown。
// 启动阶段会连接 NATS、执行 OnStart、按需启动 HTTP server。
func (a *App) Run(ctx context.Context) (runErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sigCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	runCtx, cancel := context.WithCancel(sigCtx)
	defer cancel()

	a.mu.Lock()
	if a.started {
		a.mu.Unlock()
		return ErrAlreadyRunning
	}
	a.started = true
	a.runCtx = runCtx
	a.cancel = cancel
	a.mu.Unlock()

	defer func() {
		a.mu.Lock()
		a.runErr = runErr
		a.mu.Unlock()
		close(a.done)
	}()

	if err := runCtx.Err(); err != nil {
		return a.shutdown()
	}

	if err := a.setup(runCtx); err != nil {
		shutdownErr := a.shutdown()
		if fatal := a.getFatalErr(); fatal != nil {
			return errors.Join(fatal, shutdownErr)
		}
		if runCtx.Err() != nil &&
			(errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return shutdownErr
		}
		return errors.Join(err, shutdownErr)
	}

	<-runCtx.Done()
	fatal := a.getFatalErr()
	return errors.Join(fatal, a.shutdown())
}

// Shutdown 请求优雅关闭并等待 Run 结束；可重复调用，也可与其他 goroutine 并发调用。
func (a *App) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	a.mu.Lock()
	started := a.started
	cancel := a.cancel
	done := a.done
	a.mu.Unlock()
	if !started {
		return nil
	}
	if cancel != nil {
		cancel()
	}
	select {
	case <-done:
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.runErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// setup 执行启动阶段：连接 NATS、执行启动 hooks、按需启动 HTTP。
func (a *App) setup(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	a.logger.InfoContext(ctx, "application starting")

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.connectNATS(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.runStartHooks(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.startHTTP(ctx); err != nil {
		return err
	}
	return nil
}

// connectNATS 在配置了 nats 时连接 NATS，并挂载日志发布器。
func (a *App) connectNATS(ctx context.Context) error {
	if a.cfg.NATS == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := newNATSClient(ctx, a.cfg.NATS, a.cfg.App.Name, a.logger)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.nats = client
	a.mu.Unlock()
	if a.logging != nil && a.logging.publisherRef != nil {
		a.logging.publisherRef.SetPublisher(client)
	}
	a.logger.InfoContext(ctx, "nats connected")
	return nil
}

// runStartHooks 顺序执行启动钩子，并捕获 panic。
func (a *App) runStartHooks(ctx context.Context) error {
	a.mu.Lock()
	hooks := append([]StartHook(nil), a.startHooks...)
	a.mu.Unlock()
	for i, hook := range hooks {
		if err := callStartHook(ctx, hook); err != nil {
			return fmt.Errorf("goluu: start hook %d: %w", i, err)
		}
	}
	return nil
}

// runCloseHooks 逆序执行关闭钩子，并捕获 panic。
func (a *App) runCloseHooks() error {
	a.mu.Lock()
	hooks := append([]CloseHook(nil), a.closeHooks...)
	a.mu.Unlock()
	var errs []error
	for i := len(hooks) - 1; i >= 0; i-- {
		if err := callCloseHook(hooks[i]); err != nil {
			errs = append(errs, fmt.Errorf("goluu: close hook %d: %w", i, err))
		}
	}
	return errors.Join(errs...)
}

// callStartHook 执行启动钩子并捕获 panic。
func callStartHook(ctx context.Context, fn StartHook) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return fn(ctx)
}

// callCloseHook 执行关闭钩子并捕获 panic。
func callCloseHook(fn CloseHook) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return fn()
}

// fail 记录致命错误并触发关闭。
func (a *App) fail(err error) {
	if err == nil {
		return
	}
	a.mu.Lock()
	if a.fatalErr == nil {
		a.fatalErr = err
	}
	cancel := a.cancel
	a.mu.Unlock()
	a.logger.ErrorContext(context.Background(), "fatal application error", "err", err)
	if cancel != nil {
		cancel()
	}
}

// getFatalErr 返回记录的致命错误。
func (a *App) getFatalErr() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fatalErr
}

// shutdown 执行优雅关闭：取消运行上下文、关闭 HTTP、drain NATS、逆序执行 hooks、关闭日志。
func (a *App) shutdown() error {
	a.mu.Lock()
	cancel := a.cancel
	a.closing = true
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}

	a.logger.InfoContext(context.Background(), "application stopping")
	ctx, cancelTimeout := context.WithTimeout(context.Background(), a.cfg.App.ShutdownTimeout)
	defer cancelTimeout()

	var errs []error
	if err := a.shutdownHTTP(ctx); err != nil {
		errs = append(errs, err)
	}
	if err := a.drainNATS(ctx); err != nil {
		errs = append(errs, err)
	}
	if err := a.runCloseHooks(); err != nil {
		errs = append(errs, err)
	}
	if err := a.closeNATS(); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		a.logger.ErrorContext(context.Background(), "application stopped with errors", "err", errors.Join(errs...))
	} else {
		a.logger.InfoContext(context.Background(), "application stopped")
	}
	if err := a.logging.close(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// startHTTP 在启用 HTTP 时监听端口并启动服务。
func (a *App) startHTTP(ctx context.Context) error {
	cfg := a.cfg.HTTP
	if cfg == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("goluu: listen HTTP on %q: %w", cfg.Addr, err)
	}
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           a.httpHandler(),
		ReadHeaderTimeout: cfg.ReadTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(a.logger.Handler(), slog.LevelError),
	}
	a.mu.Lock()
	a.srv = server
	a.mu.Unlock()
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.fail(fmt.Errorf("goluu: HTTP server failed: %w", err))
		}
	}()
	a.logger.InfoContext(ctx, "HTTP server listening", "addr", listener.Addr().String())
	return nil
}

// shutdownHTTP 优雅关闭 HTTP server，超时后强制 Close。
func (a *App) shutdownHTTP(ctx context.Context) error {
	a.mu.Lock()
	server := a.srv
	a.mu.Unlock()
	if server == nil {
		return nil
	}
	if err := server.Shutdown(ctx); err != nil {
		_ = server.Close()
		return fmt.Errorf("goluu: shutdown HTTP: %w", err)
	}
	return nil
}

// drainNATS 在超时时间内 Drain NATS。
func (a *App) drainNATS(ctx context.Context) error {
	a.mu.Lock()
	client := a.nats
	a.mu.Unlock()
	if client == nil {
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- client.Drain() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("goluu: drain NATS: %w", err)
		}
		return nil
	case <-ctx.Done():
		_ = client.Close()
		return fmt.Errorf("goluu: drain NATS: %w", ctx.Err())
	}
}

// closeNATS 关闭 NATS 并解除日志发布器。
func (a *App) closeNATS() error {
	if a.logging != nil && a.logging.publisherRef != nil {
		a.logging.publisherRef.SetPublisher(nil)
	}
	a.mu.Lock()
	client := a.nats
	a.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	return nil
}
