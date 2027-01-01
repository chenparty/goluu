# AGENTS.md

## 项目定位
`goluu` 是一个开放的、Agent-first 的 Go 后端基础库：提供清晰的应用生命周期、标准库 HTTP 工程化、YAML + 环境变量配置、多路日志、W3C 追踪与可选 NATS，并通过脚手架与可执行约束帮助 Agent 与人类协作。

**零配置可启动**是首要原则——`goluu.New()` 不访问网络，未配置 `http` / `nats` 时自动跳过对应组件。当前模块要求 **Go 1.27+**。

> 本文件用于维护 `goluu` 框架本身。
> 平台规则模板位于 `cmd/goluu/testdata/platform/AGENTS.md`，由 `goluu init` 生成；
> 应用服务规则模板位于 `cmd/goluu/testdata/template/AGENTS.md`，由 `goluu add` 生成。

## 仓库结构
| 路径 | 说明 |
| --- | --- |
| 根目录 `*.go` | goluu 核心包（不 import `postgres` / `redis` 子包） |
| `postgres/` | 可选 PostgreSQL 子包：pgxpool + `TxManager`，不包含迁移 |
| `redis/` | 可选 Redis 子包：go-redis 封装 |
| `cmd/goluu/` | CLI：`init` 平台骨架、`add` 应用服务脚手架、`check` 架构约束检查、`version` 版本号 |
| `cmd/goluu/testdata/platform/` | 平台骨架模板（`go.mod.tmpl`、Makefile、README、AGENTS.md、`.gitignore`） |
| `cmd/goluu/testdata/template/` | 最小分层 HTTP 应用模板（`testdata` 不会被 Go 工具链编译） |
| `docs/development.html` | 完整开发参考（浅色单文件） |
| `README.md` / `doc.go` | 项目门面与包级文档 |
| `Makefile` / `.github/workflows/ci.yml` | 本地与 CI 的 build / vet / test / check 入口 |

## 架构约束（不可协商）

### 生命周期与运行时
- `New` 只加载配置、初始化日志与业务配置，**禁止访问网络或启动后台任务**。
- `Run(ctx)` 负责连接 NATS、执行 `OnStart`、按需启动 HTTP，并阻塞到退出；启动失败会执行关闭流程。
- 扩展资源（gRPC、TCP、定时任务等）统一通过 `OnStart` / `OnClose` 接入；`OnStart` 按注册顺序执行，`OnClose` 逆序执行并带 panic 保护。
- 关闭顺序：HTTP 优雅关闭 → NATS drain → `OnClose` 逆序 → 关闭 NATS → 关闭日志文件。
- `Shutdown(ctx)` 可重复调用、可并发调用；关闭超时由 `app.shutdown_timeout` 控制。
- `Ready(ctx)` 当前检查已配置的 NATS 是否连接；未配置 NATS 时返回 `nil`。
- HTTP 采用显式启用：配置 `http` 段或调用 `WithHTTP(addr)` 才启动；纯 NATS/TCP 服务不应初始化 HTTP。

### HTTP 层
- 使用标准库 `net/http.ServeMux`（Go 1.22+ 方法路由），**禁止引入 Chi / Gin / Echo / Fiber 等路由或上下文框架**。
- handler 必须是标准 `func(http.ResponseWriter, *http.Request)`；中间件必须是标准 `func(http.Handler) http.Handler`。
- 默认中间件顺序：`trace → withLogger → requestID → accessLog → recover → timeout → throttle → 自定义中间件 → jsonErrorFallback → mux`。
- 404 / 405 必须返回统一 JSON 错误体（`jsonErrorFallback`）；panic 由 recoverer 转为统一 JSON 500。
- 请求体解码统一使用 `DecodeJSON[T]`（默认上限 1 MiB，超限映射 413）；错误响应统一使用 `ErrorFrom`；响应输出使用 `JSON` / `NoContent`。
- 启用 HTTP 时自动注册 `GET /healthz`、`GET /readyz`；`/readyz` 调用 `Ready(ctx)`，失败返回 503 `NOT_READY`。
- 默认 HTTP 配置：`:8080`、`read_timeout=10s`、`write_timeout=15s`、`idle_timeout=60s`、`request_timeout=10s`、`max_header_bytes=1MiB`、`max_concurrent_requests=0`（不限流）。
- 并发限流为非阻塞信号量，无空闲槽位立即返回 429 `TOO_MANY_REQUESTS`；请求超时依赖业务尊重 `ctx`，由 `ErrorFrom` 将 `context.DeadlineExceeded` 映射为 504。

### 配置
- 零配置默认：`app.name=goluu-app`、`app.env=dev`、`app.shutdown_timeout=15s`、stdout `info` 日志、不启用 HTTP/NATS。
- 框架配置：YAML（`WithConfigPath` / `WithEmbeddedConfig` / `WithConfig`）+ `APP_` 环境变量覆盖（`__` 分隔层级，仅支持标量字段，未知 `APP_*` 忽略）+ 默认值。
- `WithConfig` 直接传入配置对象，跳过 YAML 加载与环境变量覆盖，但仍应用默认值与校验。
- 框架配置与业务配置都**严格解码未知字段**，且只接受单个 YAML 文档。
- 业务配置独立加载：`WithBizConfigFile(path, &target)`；框架配置与业务配置的字符串值都支持 `{service}` 占位符。
- 新增字段必须同步更新：1) `Config` 对应 struct；2) `applyDefaults()`；3) `validate()`；4) 示例/模板 YAML；5) 文档与测试。
- **禁止**在业务代码中直接 `os.Getenv` / `os.LookupEnv`。

### 日志与追踪
- 必须使用带 ctx 的日志方法：`InfoContext`、`LogAttrs` 等；禁止不带 ctx 的日志方法（包括 `app.Logger().With(...).Info(...)` 这类链式调用）。
- 日志输出模型为多路数组（`stdout` / `file` / `nats`），每路独立等级；默认 stdout `info`。
- 日志必须带 `service`，带 ctx 时自动附加 `trace_id` / `span_id`；`nats` 日志输出要求同时配置 `nats` 段，subject 默认 `logs.<service>`。
- 追踪仅使用 W3C `traceparent` / `tracestate`，不引入 OpenTelemetry SDK；追踪信息通过 context 传递。
- HTTP 入站、下游 HTTP（`NewHTTPClient`）与 NATS 发布/订阅均需透传 W3C trace；NATS handler 自动还原 trace 并创建新 span。

### 错误模型
- `AppError` 包含 `Status` / `Code` / `Message` / 可选 `Details` / 内部 `Err`；`ErrorResponse` 返回 `code` / `message` / 可选 `details` / `request_id`。
- 框架构造器 `goluu.BadRequest` / `goluu.NotFound` / `goluu.Internal` 只接受 message，code 由框架固定。
- 业务错误放在 `internal/apperrors/`，code 使用 `UPPER_SNAKE_CASE` 并带业务域前缀。
- `ErrorFrom` 对 5xx 记录原始 err 日志，响应不暴露原始 err；超时映射为 504 `REQUEST_TIMEOUT`；`ErrorFrom(nil)` 与零值 `AppError` 必须安全归一化为 500 `INTERNAL_ERROR`。

### 子包边界
- 核心包不得 import `goluu/postgres` 或 `goluu/redis`。
- `postgres` 子包使用 pgx/v5 原生，禁止 ORM，事务唯一入口是 `TxManager.WithinTx`；不包含 goose 或自动迁移；回滚使用脱离已取消 ctx 的短超时上下文。
- `postgres` 可选择配合 sqlc 使用，但 sqlc 仅是业务侧开发工具，不加入 `goluu` 依赖，也不强制所有业务使用。
- `redis` 子包只做连接封装（`Open` 执行 Ping、嵌入 `*go-redis.Client`、提供 `Ready`），核心不依赖 go-redis。

### CLI 与模板
- `goluu init [-module <module>] <dir>`：初始化平台骨架；目标目录已存在时提示 `y/N` 确认；平台根目录使用单一 `go.mod`。
- `goluu add <name>`：自动补齐 `-server` 后缀，向上查找平台根目录（含 `go.mod` 与 `apps/`），生成到 `apps/<name>-server/`，不创建应用级 `go.mod`。
- `goluu check [dir]`：检查 `internal` 分层依赖、跨应用 `internal` import、`os.Getenv`/`os.LookupEnv`、无 ctx 日志（含链式调用）、handler 内联匿名 struct、handler `goluu.AppError` 字面量等可自动判定规则。
- `goluu version` / `-v` / `--version`：优先显示 `go install` 的模块版本（如 `v1.0.0`），否则使用 git 提交时间或当前 UTC 日期 `vYYYY.MM.DD`。
- 模板文件以 `.tmpl` 结尾，由 `cmd/goluu/template.go` 的 `renderTemplate` 去掉后缀并替换 `{{module}}` / `{{name}}`；平台模板的 `go.mod.tmpl` 渲染为根 `go.mod`。
- 修改模板时必须同时检查生成后的应用能否通过 `go mod tidy`、`make check` 并正常运行。

## Agent-first 维护约定
修改框架能力时按顺序同步以下位置，保证 Agent 可获得完整、一致的上下文：

1. **核心代码**（根目录 `*.go`）：保持 API 面小而明确，导出符号必须有 godoc 注释。
2. **脚手架模板**（`cmd/goluu/testdata/template/`、`cmd/goluu/testdata/platform/`）：新增最佳实践必须先在模板中体现。
3. **架构检查器**（`cmd/goluu/check.go`）：能自动判定的 AGENTS 规则必须加入检查器，并补充对应测试。
4. **模板 README / AGENTS**：保持与实现、模板目录结构一致。
5. **文档**（`README.md`、`docs/development.html`、`doc.go`）：保持同步，文档示例必须可执行且与默认值一致。
6. **测试**（根目录 `*_test.go`、`cmd/goluu/*_test.go`、模板测试）：覆盖新增行为与回归场景。
7. **端到端验证**：修改公共 API、配置、模板或 CLI 后，用 `goluu init` / `goluu add` 生成临时平台并验证生成结果。

## 常用命令
```bash
gofmt -l .                    # 检查格式（Windows PowerShell 同样可用）
go mod tidy                   # 依赖变更后执行
go test ./cmd/goluu           # CLI 与模板相关测试
make check                    # go build + go vet + go test + go run ./cmd/goluu check
go run ./cmd/goluu check      # 仅运行架构约束检查
```

## 完成标准
任何修改后必须通过：

```bash
go build ./...
go vet ./...
go test ./...
go run ./cmd/goluu check
```
