# AGENTS.md

## 项目定位
`goluu` 是一个开放的、Agent-first 的 Go 后端基础库：提供清晰的应用生命周期、标准库 HTTP 工程化、YAML + 环境变量配置、多路日志、W3C 追踪与可选 NATS，并通过脚手架与可执行约束帮助 Agent 与人类协作。

**零配置可启动**是首要原则——`goluu.New()` 不访问网络，未配置 `http` / `nats` 时自动跳过对应组件。

> 本文件用于维护 `goluu` 框架本身。业务应用服务的规则模板位于
> `cmd/goluu/testdata/template/AGENTS.md`，由 `goluu add` 生成到平台的新应用服务中。

## 仓库结构
| 路径 | 说明 |
| --- | --- |
| 根目录 `*.go` | goluu 核心包（不 import postgres / redis 子包） |
| `postgres/` | 可选 PostgreSQL 子包：pgxpool + TxManager，不包含迁移 |
| `redis/` | 可选 Redis 子包：go-redis 封装 |
| `cmd/goluu/` | CLI：`goluu init` 平台骨架、`goluu add` 应用服务脚手架、`goluu check` 架构约束检查 |
| `cmd/goluu/testdata/platform/` | 平台骨架模板（根 `go.mod.tmpl`、Makefile、README、AGENTS.md） |
| `cmd/goluu/testdata/template/` | 最小分层 HTTP 应用模板（`testdata` 不会被 Go 工具链编译） |
| `docs/development.html` | 完整开发参考 |
| `README.md` | 项目门面与快速开始 |

## 架构约束（不可协商）

### 生命周期
- `New` 只加载配置、初始化日志与业务配置，**禁止访问网络或启动后台任务**。
- `Run(ctx)` 负责连接 NATS、执行 `OnStart`、按需启动 HTTP，并阻塞到退出。
- 扩展资源（gRPC、TCP、定时任务等）统一通过 `OnStart` / `OnClose` 接入；`OnClose` 逆序执行并带 panic 保护。
- HTTP 采用显式启用：配置 `http` 段或调用 `WithHTTP(addr)` 才启动；纯 NATS/TCP 服务不应初始化 HTTP。

### HTTP 层
- 使用标准库 `net/http.ServeMux`（Go 1.22+ 方法路由），**禁止引入 Chi / Gin / Echo / Fiber 等路由或上下文框架**。
- handler 必须是标准 `func(http.ResponseWriter, *http.Request)`；中间件必须是标准 `func(http.Handler) http.Handler`。
- 404 / 405 必须返回统一 JSON 错误体（`jsonErrorFallback`）。
- 请求体解码统一使用 `DecodeJSON[T]`；错误响应统一使用 `ErrorFrom`。

### 配置
- 框架配置：YAML（`WithConfigPath` / `WithEmbeddedConfig` / `WithConfig`）+ `APP_` 环境变量覆盖（`__` 分隔层级）+ 默认值；框架配置与业务配置都**严格解码未知字段**。
- 业务配置独立加载：`WithBizConfigFile(path, &target)`；支持 `{service}` 占位符。
- 新增字段必须同步更新：1) `Config` 对应 struct；2) `applyDefaults()`；3) `validate()`；4) 示例/模板 YAML；5) 文档与测试。
- **禁止**在业务代码中直接 `os.Getenv`。

### 日志与追踪
- 必须使用带 ctx 的日志方法：`InfoContext`、`LogAttrs` 等；禁止不带 ctx 的日志方法。
- 日志输出模型为多路数组（stdout / file / nats），每路独立等级；日志必须带 `service`，带 ctx 时自动附加 `trace_id` / `span_id`。
- 追踪仅使用 W3C `traceparent` / `tracestate`，不引入 OpenTelemetry SDK；追踪信息通过 context 传递。

### 错误模型
- 框架构造器 `goluu.BadRequest` / `goluu.NotFound` / `goluu.Internal` 只接受 message，code 由框架固定。
- 业务错误放在 `internal/apperrors/`，code 使用 `UPPER_SNAKE_CASE` 并带业务域前缀。
- 错误响应包含 `code` / `message` / 可选 `details` / `request_id`；5xx 原始 err 只进日志；超时映射为 504。

### 子包边界
- 核心包不得 import `goluu/postgres` 或 `goluu/redis`。
- `postgres` 子包使用 pgx/v5 原生，禁止 ORM，事务唯一入口是 `TxManager.WithinTx`；不包含 goose 或自动迁移。
- `redis` 子包只做连接封装，核心不依赖 go-redis。

## Agent-first 维护约定
修改框架能力时按顺序同步以下位置，保证 Agent 可获得完整、一致的上下文：

1. **核心代码**（根目录 `*.go`）：保持 API 面小而明确，导出符号必须有 godoc 注释。
2. **脚手架模板**（`cmd/goluu/testdata/template/`）：新增最佳实践必须先在模板中体现。
3. **架构检查器**（`cmd/goluu/check.go`）：能自动判定的 AGENTS 规则必须加入检查器。
4. **模板 README / AGENTS**：保持与实现一致。
5. **文档**（`README.md`、`docs/development.html`、`doc.go`）：保持同步。
6. **测试**（根目录 `*_test.go`、模板测试）：覆盖新增行为与回归场景。

## 常用命令
```bash
go mod tidy   # 依赖变更后执行
make check    # go build + go vet + go test + go run ./cmd/goluu check
```

## 完成标准
任何修改后必须通过：

```bash
go build ./...
go vet ./...
go test ./...
go run ./cmd/goluu check
```
