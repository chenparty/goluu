# AGENTS.md

## 项目定位
本应用服务基于 `goluu` 构建，一个应用 = 一个 `main.go` = 一个进程 = 一个 `goluu.App`。
`goluu` 是外部依赖，禁止在应用目录复制或修改其源码；需要新能力时在平台根目录升级 `goluu` 版本。

## 架构约束（不可协商）

### HTTP 层
- 路由使用标准库 `net/http.ServeMux`（Go 1.22+ 方法路由，如 `POST /greet`、`GET /users/{id}`），禁止引入 Chi / Gin / Echo / Fiber。
- handler 必须是标准 `func(http.ResponseWriter, *http.Request)`；中间件必须是标准 `func(http.Handler) http.Handler`。
- 路由统一由 handler 的 `Register(mux *http.ServeMux)` 方法注册，禁止在 `main.go` 中散落业务路由。
- 路径参数使用 `r.PathValue("id")`。
- handler 中禁止定义内联匿名 struct，输入 / 输出 DTO 统一放在 `internal/model` 并使用具名类型。
- 请求体统一用 `goluu.DecodeJSON[T](w, r)` 解码（默认 1 MiB 上限，超限映射 413）；错误直接 `goluu.ErrorFrom(w, r, err)`。
- 响应统一用 `goluu.JSON` / `goluu.NoContent`；404 / 405 由框架统一返回 JSON 错误体。
- 仅在配置 `http` 段或调用 `WithHTTP` 时启动 HTTP；纯 NATS/TCP 服务可以没有 HTTP。
- 启用 HTTP 时框架自动注册 `GET /healthz`、`GET /readyz`；请求超时与并发限流由框架配置控制。

### 数据库层
- 驱动使用 **pgx/v5 原生**，禁止 ORM；通过独立子包 `github.com/chenparty/goluu/postgres` 接入。
- 事务唯一入口是 `db.Tx().WithinTx(ctx, fn)`，禁止在业务代码中直接 `pool.Begin`。
- 迁移不内置于框架，由业务自行管理（`migrations/` + 手动执行）；迁移 SQL 与数据库结构需保持一致。
- 非事务查询必须透传请求 `ctx`；需要更短超时时，在 handler 中基于 `r.Context()` 创建 `context.WithTimeout` 并传入 service，禁止用 `context.Background()` 替代请求上下文。
- 可选使用 `sqlc` 生成类型安全查询代码：生成目录放在 `internal/store/sqlcgen/`，store 中通过 `sqlcgen.New(db.Pool())` 查询、事务内通过 `sqlcgen.New(tx)` 复用；不要手改生成文件。

### 缓存层
- Redis 通过独立子包 `github.com/chenparty/goluu/redis` 接入，按需注入 service。
- 缓存读写失败视为降级，不影响主流程；缓存 key 使用 `业务域:标识` 前缀，并设置合理 TTL。

### 追踪与下游调用
- 仅使用 W3C `traceparent` / `tracestate`，不引入 OpenTelemetry SDK；追踪信息通过 context 传递。
- 下游 HTTP 调用必须使用 `goluu.NewHTTPClient(nil)` 创建的 client，自动透传 traceparent。
- 下游请求必须携带 ctx：`http.NewRequestWithContext(ctx, ...)`。
- NATS 发布/订阅自动透传 trace；订阅 handler 必须使用回调传入的 ctx。

### 错误模型与错误码
- 框架构造器 `goluu.BadRequest` / `goluu.NotFound` / `goluu.Internal` 只接受 message，code 由框架固定。
- 业务构造器放在 `internal/apperrors/`，返回 `*goluu.AppError`，code 使用 `UPPER_SNAKE_CASE` 并带业务域前缀（如 `USER_NOT_FOUND`）。
- handler 中禁止 `&goluu.AppError{...}` 字面量；字段级校验错误通过 `AppError.Details` 返回。
- 5xx 原始 err 只进日志，不返回给客户端；超时映射为 504。

### 日志
- 必须使用带 ctx 的日志方法：`app.Logger().InfoContext(ctx, ...)`、`LogAttrs(ctx, ...)` 等。
- 禁止不带 ctx 的 `Info` / `Warn` / `Error` / `Debug`，包括 `app.Logger().With(...).Info(...)` 这类链式调用，否则会丢失 `trace_id` / `span_id`。
- 日志会自动附带 `service`、`trace_id`、`span_id` 字段；多路输出与等级由 `configs/app.yaml` 配置。

## 分层与依赖
默认最小分层：
- `main.go`：只做装配（加载配置、注册路由、Run）与 `OnStart` / `OnClose` 资源生命周期，不写业务逻辑
- `internal/handler`：HTTP handler 与路由注册
- `internal/model`：具名 DTO 与领域模型，保持叶子包

按需增加层时遵守：
- 依赖方向：`handler → service → store`，禁止反向 import
- `handler` 禁止直接 import `store`
- `service` 禁止 import `handler`，禁止直接使用 `*pgxpool.Pool`；只允许 store、model、apperrors、goluu 与 pgx 事务/错误类型
- `store` 禁止 import `handler` / `service`；只允许 model 以及 pgx / pgxpool（或 sqlc 生成代码）
- `internal/model` 必须是叶子包，不能 import 任何内部包
- `internal/apperrors` 只依赖 goluu 与标准库
- 跨应用共享的 DTO / 接口契约从平台根 `pkg/contracts/<domain>/` 引入（`<module>/pkg/contracts/<domain>`）；本应用私有 DTO / 领域模型保留在 `internal/model`
- 禁止 import 其他应用的 `internal` 包；跨应用调用只通过 HTTP / NATS 并使用共享契约

## 配置规则
- 禁止在业务代码中使用 `os.Getenv` / `os.LookupEnv`。
- 框架配置由 `configs/app.yaml` 通过 `goluu.WithConfigPath` 加载，严格解码未知字段。
- 环境变量使用 `APP_` 前缀与 `__` 分隔层级（仅支持标量字段），如 `APP_HTTP__ADDR=:9090`。
- 业务配置使用独立文件（如 `configs/biz.yaml`）并通过 `WithBizConfigFile` 加载，同样严格解码。
- 字符串配置支持 `{service}` 占位符（替换为 `app.name`）。

## 新增接口的标准流程
1. 本应用私有 DTO 在 `internal/model/` 定义；跨应用共享契约在平台根 `pkg/contracts/<domain>/` 定义。
2. 在 `internal/store/` 增加数据访问方法（需要事务时接收 `pgx.Tx` 或使用 `db.Tx().WithinTx`）。
3. 在 `internal/service/` 增加业务方法并做校验，错误使用 `internal/apperrors/` 构造器或 `goluu.Internal(err)`。
4. 在 `internal/handler/` 增加 handler，使用 `goluu.DecodeJSON` / `goluu.ErrorFrom` / `goluu.JSON`，并在 `Register` 中注册路由。
5. 在 `internal/handler/*_test.go` 增加或更新测试。
6. 运行 `make check` 验证编译、vet、测试与架构约束。

## 可选能力
- PostgreSQL：`github.com/chenparty/goluu/postgres`（pgxpool + `TxManager`，不内置迁移；可选配合 sqlc）
- Redis：`github.com/chenparty/goluu/redis`
- NATS：核心可选能力，配置 `nats` 段后通过 `app.NATS()` 使用
- 自定义资源（TCP、gRPC、定时任务等）统一通过 `app.OnStart` / `app.OnClose` 接入

## 完成标准
任何修改后必须通过：

```bash
make check
```

等价于：

```bash
go build ./...
go vet ./...
go test ./...
go run github.com/chenparty/goluu/cmd/goluu check
```
