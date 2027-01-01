// Package postgres 提供可选的 PostgreSQL 能力（pgxpool + 事务管理）。
// 核心 goluu 包不依赖该子包，业务按需 import。
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Config 是 PostgreSQL 连接与事务配置。
type Config struct {
	DSN               string        `yaml:"dsn"`
	MaxConns          int32         `yaml:"max_conns"`
	MinConns          int32         `yaml:"min_conns"`
	MaxConnLifetime   time.Duration `yaml:"max_conn_lifetime"`
	MaxConnIdleTime   time.Duration `yaml:"max_conn_idle_time"`
	HealthCheckPeriod time.Duration `yaml:"health_check_period"`
	QueryTimeout      time.Duration `yaml:"query_timeout"`
	TxTimeout         time.Duration `yaml:"tx_timeout"`
}

// DefaultConfig 返回带默认超时的配置。
func DefaultConfig() Config {
	return Config{
		MaxConns:          25,
		MinConns:          2,
		MaxConnLifetime:   30 * time.Minute,
		MaxConnIdleTime:   5 * time.Minute,
		HealthCheckPeriod: time.Minute,
		QueryTimeout:      5 * time.Second,
		TxTimeout:         10 * time.Second,
	}
}

// DB 封装 pgxpool 与事务管理器。
type DB struct {
	pool *pgxpool.Pool
	tx   *TxManager
}

// Open 创建连接池并执行 Ping 校验连接。
func Open(ctx context.Context, cfg Config) (*DB, error) {
	if cfg.DSN == "" {
		return nil, errors.New("postgres: dsn is required")
	}
	pc, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse dsn: %w", err)
	}
	if cfg.MaxConns > 0 {
		pc.MaxConns = cfg.MaxConns
	}
	if cfg.MinConns > 0 {
		pc.MinConns = cfg.MinConns
	}
	if cfg.MaxConnLifetime > 0 {
		pc.MaxConnLifetime = cfg.MaxConnLifetime
	}
	if cfg.MaxConnIdleTime > 0 {
		pc.MaxConnIdleTime = cfg.MaxConnIdleTime
	}
	if cfg.HealthCheckPeriod > 0 {
		pc.HealthCheckPeriod = cfg.HealthCheckPeriod
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("postgres: open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}
	queryTimeout := cfg.QueryTimeout
	if queryTimeout <= 0 {
		queryTimeout = 5 * time.Second
	}
	txTimeout := cfg.TxTimeout
	if txTimeout <= 0 {
		txTimeout = queryTimeout
	}
	return &DB{pool: pool, tx: NewTxManager(pool, txTimeout)}, nil
}

// Pool 返回底层 pgxpool.Pool。
func (d *DB) Pool() *pgxpool.Pool { return d.pool }

// Tx 返回事务管理器。
func (d *DB) Tx() *TxManager { return d.tx }

// Ping 检查数据库连接可用性。
func (d *DB) Ping(ctx context.Context) error {
	if d == nil || d.pool == nil {
		return errors.New("postgres: not connected")
	}
	return d.pool.Ping(ctx)
}

// Close 关闭连接池。
func (d *DB) Close() {
	if d != nil && d.pool != nil {
		d.pool.Close()
	}
}

// TxManager 是事务唯一入口。
// sqlc 用户可在 WithinTx 内使用 sqlc.New(tx)。
type TxManager struct {
	pool      *pgxpool.Pool
	txTimeout time.Duration
}

// NewTxManager 创建事务管理器；txTimeout > 0 时约束整个事务生命周期。
func NewTxManager(pool *pgxpool.Pool, txTimeout time.Duration) *TxManager {
	return &TxManager{pool: pool, txTimeout: txTimeout}
}

// Pool 返回底层连接池。
func (m *TxManager) Pool() *pgxpool.Pool { return m.pool }

// WithinTx 在事务内执行 fn；失败时脱离已取消 ctx 执行回滚。
func (m *TxManager) WithinTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	if m == nil || m.pool == nil {
		return errors.New("postgres: pool is nil")
	}
	if m.txTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, m.txTimeout)
		defer cancel()
	}
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin tx: %w", err)
	}
	if err := fn(ctx, tx); err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		_ = tx.Rollback(rollbackCtx)
		cancel()
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit tx: %w", err)
	}
	return nil
}
