package goluu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
)

// NATSClient 是 goluu 对 NATS 的薄封装。
// Publish/Request 自动从 ctx 注入 W3C trace；Subscribe 系列自动还原 trace、
// 创建新 span，并按 handler_timeout 附加执行超时。
type NATSClient struct {
	conn           *nats.Conn
	logger         *slog.Logger
	handlerTimeout time.Duration
}

// newNATSClient 按配置连接 NATS。
func newNATSClient(ctx context.Context, cfg *NATSConfig, appName string, logger *slog.Logger) (*NATSClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := cfg.Name
	if name == "" {
		name = appName
	}
	opts := []nats.Option{
		nats.Name(name),
		nats.Timeout(cfg.Timeout),
		nats.ReconnectWait(cfg.ReconnectWait),
		nats.MaxReconnects(cfg.MaxReconnects),
		nats.DisconnectErrHandler(func(_ *nats.Conn, err error) {
			if err != nil {
				logger.WarnContext(context.Background(), "nats disconnected", "err", err)
			}
		}),
		nats.ReconnectHandler(func(nc *nats.Conn) {
			logger.InfoContext(context.Background(), "nats reconnected", "url", nc.ConnectedUrl())
		}),
		nats.ErrorHandler(func(_ *nats.Conn, sub *nats.Subscription, err error) {
			subject := ""
			if sub != nil {
				subject = sub.Subject
			}
			if err != nil {
				logger.ErrorContext(context.Background(), "nats async error", "subject", subject, "err", err)
			}
		}),
	}
	switch {
	case cfg.CredsFile != "":
		opts = append(opts, nats.UserCredentials(cfg.CredsFile))
	case cfg.Token != "":
		opts = append(opts, nats.Token(cfg.Token))
	case cfg.User != "":
		opts = append(opts, nats.UserInfo(cfg.User, cfg.Password))
	}

	conn, err := nats.Connect(cfg.URL, opts...)
	if err != nil {
		return nil, fmt.Errorf("goluu: connect nats: %w", err)
	}
	if cfg.JetStream {
		if _, err := conn.JetStream(); err != nil {
			conn.Close()
			return nil, fmt.Errorf("goluu: init jetstream: %w", err)
		}
	}
	return &NATSClient{conn: conn, logger: logger, handlerTimeout: cfg.HandlerTimeout}, nil
}

// Publish 发布原始字节消息，自动注入 trace 头。
func (c *NATSClient) Publish(ctx context.Context, subject string, data []byte) error {
	if c == nil || c.conn == nil {
		return errors.New("goluu: NATS is not connected")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	msg := nats.NewMsg(subject)
	if msg.Header == nil {
		msg.Header = nats.Header{}
	}
	msg.Data = data
	InjectTrace(ctx, msg.Header)
	if err := c.conn.PublishMsg(msg); err != nil {
		return fmt.Errorf("goluu: publish NATS subject %q: %w", subject, err)
	}
	return nil
}

// PublishJSON 将 payload 序列化为 JSON 后发布，自动注入 trace 头。
func (c *NATSClient) PublishJSON(ctx context.Context, subject string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("goluu: marshal NATS payload: %w", err)
	}
	return c.Publish(ctx, subject, data)
}

// Request 发出请求并等待应答，自动注入 trace 头，并同时遵守 ctx 取消与 timeout。
func (c *NATSClient) Request(ctx context.Context, subject string, data []byte, timeout time.Duration) ([]byte, error) {
	if c == nil || c.conn == nil {
		return nil, errors.New("goluu: NATS is not connected")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	msg := nats.NewMsg(subject)
	if msg.Header == nil {
		msg.Header = nats.Header{}
	}
	msg.Data = data
	InjectTrace(ctx, msg.Header)
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := c.conn.RequestMsgWithContext(reqCtx, msg)
	if err != nil {
		return nil, fmt.Errorf("goluu: request NATS subject %q: %w", subject, err)
	}
	return resp.Data, nil
}

// handlerContext 从消息头还原 trace 并创建新 span，同时附加 handler 超时。
func (c *NATSClient) handlerContext(msg *nats.Msg) (context.Context, context.CancelFunc) {
	ctx, _ := ExtractTrace(context.Background(), msg.Header)
	ctx, _ = StartSpan(ctx)
	if c.handlerTimeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.handlerTimeout)
}

// Subscribe 订阅 NATS 主题；handler ctx 带 trace 与超时，panic 会被捕获并记录。
func (c *NATSClient) Subscribe(subject string, handler func(ctx context.Context, data []byte) error) (*nats.Subscription, error) {
	if c == nil || c.conn == nil {
		return nil, errors.New("goluu: NATS is not connected")
	}
	if subject == "" || handler == nil {
		return nil, errors.New("goluu: NATS subject and handler are required")
	}
	return c.conn.Subscribe(subject, func(msg *nats.Msg) {
		ctx, cancel := c.handlerContext(msg)
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				c.logger.ErrorContext(ctx, "nats handler panicked", "subject", msg.Subject, "panic", fmt.Sprint(r))
			}
		}()
		if err := handler(ctx, msg.Data); err != nil {
			c.logger.ErrorContext(ctx, "nats handler failed", "subject", msg.Subject, "err", err)
		}
	})
}

// QueueSubscribe 与 Subscribe 相同，但加入队列组。
func (c *NATSClient) QueueSubscribe(subject, queue string, handler func(ctx context.Context, data []byte) error) (*nats.Subscription, error) {
	if c == nil || c.conn == nil {
		return nil, errors.New("goluu: NATS is not connected")
	}
	if subject == "" || queue == "" || handler == nil {
		return nil, errors.New("goluu: NATS subject, queue and handler are required")
	}
	return c.conn.QueueSubscribe(subject, queue, func(msg *nats.Msg) {
		ctx, cancel := c.handlerContext(msg)
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				c.logger.ErrorContext(ctx, "nats queue handler panicked", "subject", msg.Subject, "queue", queue, "panic", fmt.Sprint(r))
			}
		}()
		if err := handler(ctx, msg.Data); err != nil {
			c.logger.ErrorContext(ctx, "nats queue handler failed", "subject", msg.Subject, "queue", queue, "err", err)
		}
	})
}

// SubscribeWithReply 订阅并自动回复，应答同样注入 trace 头。
func (c *NATSClient) SubscribeWithReply(subject string, handler func(ctx context.Context, data []byte) ([]byte, error)) (*nats.Subscription, error) {
	if c == nil || c.conn == nil {
		return nil, errors.New("goluu: NATS is not connected")
	}
	if subject == "" || handler == nil {
		return nil, errors.New("goluu: NATS subject and handler are required")
	}
	return c.conn.Subscribe(subject, func(msg *nats.Msg) {
		ctx, cancel := c.handlerContext(msg)
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				c.logger.ErrorContext(ctx, "nats reply handler panicked", "subject", msg.Subject, "panic", fmt.Sprint(r))
			}
		}()
		reply, err := handler(ctx, msg.Data)
		if err != nil {
			c.logger.ErrorContext(ctx, "nats reply handler failed", "subject", msg.Subject, "err", err)
			return
		}
		if msg.Reply == "" {
			return
		}
		out := nats.NewMsg(msg.Reply)
		if out.Header == nil {
			out.Header = nats.Header{}
		}
		out.Data = reply
		InjectTrace(ctx, out.Header)
		if err := c.conn.PublishMsg(out); err != nil {
			c.logger.ErrorContext(ctx, "nats reply publish failed", "subject", msg.Reply, "err", err)
		}
	})
}

// IsConnected 返回当前 NATS 是否处于已连接状态。
func (c *NATSClient) IsConnected() bool {
	return c != nil && c.conn != nil && c.conn.IsConnected()
}

// JetStream 返回原生 JetStreamContext。
func (c *NATSClient) JetStream() (nats.JetStreamContext, error) {
	if c == nil || c.conn == nil {
		return nil, errors.New("goluu: NATS is not connected")
	}
	return c.conn.JetStream()
}

// Drain 优雅关闭：处理完在途消息后关闭连接。
func (c *NATSClient) Drain() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Drain()
}

// Close 立即关闭连接。
func (c *NATSClient) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	c.conn.Close()
	return nil
}

// Conn 暴露原生 *nats.Conn，供必须直接使用的场景。
func (c *NATSClient) Conn() *nats.Conn {
	if c == nil {
		return nil
	}
	return c.conn
}
