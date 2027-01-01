# {{name}}

基于 [goluu](https://github.com/chenparty/goluu) 生成的应用服务骨架，默认是最小分层 HTTP 服务。

> 平台多应用约定：本应用服务位于 `apps/<name>-server/`，拥有独立 `main.go`、独立进程与独立 `goluu.App`；与平台内其他应用共享根目录唯一的 `go.mod`，通过 HTTP / NATS 通信。

## 启动

首次使用请在**平台根目录**执行 `go mod tidy`，然后：

```bash
# 在平台根目录
go run ./apps/{{name}}

# 或进入应用目录（Go 会向上找到平台根 go.mod）
cd apps/{{name}}
go run .
```

默认监听 `:8080`，健康检查：`GET /healthz`、`GET /readyz`；示例接口：`POST /greet`。

```bash
curl -X POST http://localhost:8080/greet -H "Content-Type: application/json" -d "{\"name\":\"Ada\"}"
```

## 目录结构

```text
.
├── main.go                     装配 App、加载配置、注册路由
├── configs/
│   ├── app.yaml                框架配置（app / http / log / 可选 nats）
│   └── biz.yaml                独立业务配置（严格解码）
├── internal/
│   ├── model/greeting.go       具名 DTO（叶子包）
│   └── handler/greeting.go     HTTP handler 与路由注册
├── internal/handler/greeting_test.go
├── Makefile                    build / vet / test / check / run
└── AGENTS.md                   Agent 编码规范
```

## 配置

- 框架配置由 `goluu.WithConfigPath("configs/app.yaml")` 加载，严格解码未知字段
- 环境变量覆盖使用 `APP_` 前缀与 `__` 分隔层级，例如 `APP_HTTP__ADDR=:9090`、`APP_APP__ENV=prod`、`APP_HTTP__REQUEST_TIMEOUT=10s`（仅支持标量字段）
- 业务配置由 `goluu.WithBizConfigFile("configs/biz.yaml", &biz)` 独立加载
- 字符串支持 `{service}` 占位符（替换为 `app.name`）

## 可选能力（按需引入）

### PostgreSQL（独立子包）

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

事务入口：`db.Tx().WithinTx(ctx, func(ctx context.Context, tx pgx.Tx) error { ... })`。迁移由业务自行管理。

### Redis（独立子包）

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

### NATS（核心可选能力）

在 `configs/app.yaml` 增加 `nats` 段后，`Run` 会自动连接；通过 `app.NATS()` 使用：

```go
app.OnStart(func(ctx context.Context) error {
	_, err := app.NATS().Subscribe("orders.created", func(ctx context.Context, data []byte) error {
		app.Logger().InfoContext(ctx, "received", "bytes", len(data))
		return nil
	})
	return err
})
```

### 纯 NATS/TCP 服务（不启动 HTTP）

删除 `configs/app.yaml` 中的 `http` 段，或使用 `goluu.WithoutHTTP()`；TCP、gRPC、定时任务等通过 `app.OnStart` / `app.OnClose` 接入。

## 检查

```bash
make check
```
