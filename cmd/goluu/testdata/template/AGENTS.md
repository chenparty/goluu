# AGENTS.md

## 项目定位
本应用服务基于 `goluu` 构建，一个应用 = 一个 `main.go` = 一个进程 = 一个 `goluu.App`。

## 分层与依赖
默认最小分层：
- `main.go`：只做装配（加载配置、注册路由、Run），不写业务逻辑
- `internal/handler`：HTTP handler 与路由注册，使用标准 `func(http.ResponseWriter, *http.Request)`
- `internal/model`：具名 DTO 与领域模型，保持叶子包

按需增加层时遵守：
- `handler → service → store`，`handler` 禁止直接 import `store`
- `service` 禁止 import `handler`，禁止直接使用 `*pgxpool.Pool`
- `store` 禁止 import `handler` / `service`
- `internal/model` 禁止 import 任何内部包

## HTTP 规则
- 使用标准库 `net/http.ServeMux`（Go 1.22+ 方法路由，如 `POST /greet`），不使用第三方路由框架
- handler 中禁止内联匿名 struct，统一使用 `internal/model` 中的具名 DTO
- 请求体必须使用 `goluu.DecodeJSON[T](w, r)`，自动带大小限制与统一错误映射
- 错误响应统一使用 `goluu.ErrorFrom(w, r, err)`；禁止在 handler 中直接构造 `goluu.AppError` 字面量，业务错误放到 `internal/apperrors`
- HTTP 仅在配置了 `http` 段或调用 `WithHTTP` 时启动；纯 NATS/TCP 服务可以没有 HTTP

## 日志规则
- 必须使用带 ctx 的日志方法：`app.Logger().InfoContext(ctx, ...)` / `LogAttrs(ctx, ...)`
- 禁止不带 ctx 的 `Info` / `Warn` / `Error` / `Debug`，否则会丢失 trace_id / span_id
- 日志会自动附带 `service`、`trace_id`、`span_id` 字段

## 配置规则
- 禁止在业务代码中使用 `os.Getenv` / `os.LookupEnv`
- 框架配置由 `configs/app.yaml` 加载，严格解码；环境变量使用 `APP_` 前缀与 `__` 分隔层级
- 业务配置使用独立文件（如 `configs/biz.yaml`）并通过 `WithBizConfigFile` 加载
- 字符串配置支持 `{service}` 占位符

## 可选能力
- PostgreSQL：`github.com/chenparty/goluu/postgres`（pgxpool + `TxManager`，不内置迁移）
- Redis：`github.com/chenparty/goluu/redis`
- NATS：核心可选能力，配置 `nats` 段后通过 `app.NATS()` 使用
- 自定义资源（TCP、gRPC、定时任务等）统一通过 `app.OnStart` / `app.OnClose` 接入

## 完成标准
任何修改后必须通过：

```bash
make check
```
