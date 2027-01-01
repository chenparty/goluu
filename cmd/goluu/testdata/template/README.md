# {{name}}

基于 [goluu](https://github.com/chenparty/goluu) 生成的应用服务骨架，默认最小分层 HTTP 服务。应用位于 `apps/<name>-server/`，共享平台根 `go.mod`，与其他应用通过 HTTP / NATS 通信。

## 启动

在平台根目录执行 `go mod tidy`，然后 `go run ./apps/{{name}}`（也可进入应用目录 `go run .`）。

默认监听 `:8080`，健康检查 `GET /healthz`、`GET /readyz`，示例接口 `POST /greet`：

```bash
curl -X POST http://localhost:8080/greet -H "Content-Type: application/json" -d "{\"name\":\"Ada\"}"
```

## 目录结构

```text
.
├── main.go                     装配 App、加载配置、注册路由
├── configs/
│   ├── app.yaml                框架配置（app / http / log / 可选 nats）
│   └── biz.yaml                业务配置（严格解码）
├── internal/
│   ├── model/greeting.go       具名 DTO（叶子包）
│   └── handler/greeting.go     HTTP handler 与路由注册
├── internal/handler/greeting_test.go
├── Makefile                    build / vet / test / check / run
└── AGENTS.md                   编码与分层规范
```

## 配置

- 框架配置：`configs/app.yaml`，`goluu.WithConfigPath` 加载，严格解码未知字段
- 环境变量：`APP_` 前缀 + `__` 层级，仅支持标量字段，如 `APP_HTTP__ADDR=:9090`、`APP_HTTP__REQUEST_TIMEOUT=10s`
- 业务配置：`configs/biz.yaml`，`goluu.WithBizConfigFile` 独立加载
- 字符串支持 `{service}` 占位符（替换为 `app.name`）

## 可选能力

### PostgreSQL

```go
import "github.com/chenparty/goluu/postgres"

var db *postgres.DB
app.OnStart(func(ctx context.Context) error {
	var err error
	db, err = postgres.Open(ctx, postgres.Config{DSN: "postgres://..."})
	return err
})
app.OnClose(func() error {
	db.Close()
	return nil
})
```

事务入口：`db.Tx().WithinTx(ctx, func(ctx context.Context, tx pgx.Tx) error { ... })`；迁移由业务管理。

### PostgreSQL + sqlc（可选）

`sqlc` 是开发期工具，适合固定查询与 CRUD；复杂动态 SQL 仍手写并使用 `$1` 参数化。目录约定：`sqlc.yaml`、`migrations/`、`queries/`、生成到 `internal/store/sqlcgen/`。

```yaml
# sqlc.yaml（sqlc v2 + pgx/v5）
version: "2"
sql:
  - engine: "postgresql"
    queries: "queries"
    schema: "migrations"
    gen:
      go:
        package: "sqlcgen"
        out: "internal/store/sqlcgen"
        sql_package: "pgx/v5"
        emit_empty_slices: true
```

```sql
-- queries/user.sql
-- name: GetUser :one
SELECT id, name, email FROM users WHERE id = $1;

-- name: ListUsers :many
SELECT id, name, email FROM users ORDER BY created_at DESC LIMIT $1;
```

执行 `sqlc generate` 后，在 store 中使用：

```go
import (
	"context"

	"github.com/chenparty/goluu/postgres"
	"{{module}}/internal/store/sqlcgen"
)

type UserStore struct{ q *sqlcgen.Queries }

// NewUserStore 创建使用 sqlc 生成查询的 store。
func NewUserStore(db *postgres.DB) *UserStore {
	return &UserStore{q: sqlcgen.New(db.Pool())}
}

// Get 按 id 查询用户。
func (s *UserStore) Get(ctx context.Context, id string) (sqlcgen.User, error) {
	return s.q.GetUser(ctx, id)
}
```

事务内用 `sqlcgen.New(tx)` 复用生成代码。

说明：`schema` 指向 `migrations/`，sqlc 不替代迁移；生成目录属于 store 层，`goluu check` 允许引用，不要手改生成文件；`sqlc` 不加入 `go.mod` 运行时依赖。

### Redis

```go
import "github.com/chenparty/goluu/redis"

var rdb *redis.Client
app.OnStart(func(ctx context.Context) error {
	var err error
	rdb, err = redis.Open(ctx, redis.Config{Addr: "127.0.0.1:6379"})
	return err
})
app.OnClose(func() error { return rdb.Close() })
```

### NATS

在 `configs/app.yaml` 增加 `nats` 段后，`Run` 自动连接，通过 `app.NATS()` 使用：

```go
app.OnStart(func(ctx context.Context) error {
	_, err := app.NATS().Subscribe("orders.created", func(ctx context.Context, data []byte) error {
		app.Logger().InfoContext(ctx, "received", "bytes", len(data))
		return nil
	})
	return err
})
```

### 纯 NATS/TCP 服务

删除 `configs/app.yaml` 的 `http` 段或使用 `goluu.WithoutHTTP()`；TCP、gRPC、定时任务通过 `app.OnStart` / `app.OnClose` 接入。

## 检查

```bash
make check
```
