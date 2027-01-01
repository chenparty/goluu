# goluu

[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![License](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

> 面向 AI Coding Agent 与人类开发者的开放式 Go 后端基础库：以清晰的生命周期、标准库 HTTP 和可执行约束，让服务从脚手架到上线始终保持一致。

`goluu` 不局限于 API：它提供清晰的应用生命周期（`New` 无副作用、`Run` 启动、`OnStart` / `OnClose` hooks）、标准库 HTTP 工程化、严格配置、多路日志与 W3C 追踪；PostgreSQL 与 Redis 作为独立子包按需引入，NATS 作为核心可选能力。

## 特性

- **清晰的应用生命周期**：`New(opts...)` 只加载配置与日志，`Run(ctx)` 才连接依赖并启动服务；`OnStart` / `OnClose` 支持任意自定义资源
- **HTTP 显式启用**：默认不启动 HTTP；配置 `http` 段或 `WithHTTP(addr)` 才启动，纯 NATS/TCP 服务天然无需 HTTP
- **标准库路由**：基于 `net/http.ServeMux`，无第三方路由框架；统一 JSON 404/405
- **统一错误与解码**：`AppError` / `ErrorFrom` / `DecodeJSON[T]` / `JSON`
- **严格配置**：YAML + `APP_` 环境变量覆盖 + 默认值；框架配置与业务配置分离且严格解码；支持 `{service}` 占位符
- **多路日志**：stdout / file / NATS 多路输出，每路独立等级，自动附带 `service`、`trace_id`、`span_id`
- **W3C 追踪**：仅使用 `traceparent` / `tracestate`，覆盖 HTTP 入站、NATS 与下游 HTTP
- **可选能力子包**：`goluu/postgres`（pgxpool + 事务，无迁移）、`goluu/redis`；核心包不依赖数据库与 Redis
- **Agent-first 工具链**：`goluu init` / `goluu add` 两步初始化平台与应用服务，`goluu check` 自动校验分层与编码约束

## 快速开始

环境要求：**Go 1.27+**。

```bash
# 安装 CLI（在 goluu 仓库内本地开发可用：go install ./cmd/goluu）
go install github.com/chenparty/goluu/cmd/goluu@latest

# 1. 初始化平台（平台根目录共享单一 go.mod）
goluu init -module github.com/you/platform platform
cd platform

# 2. 添加应用服务（自动生成到 apps/user-server）
goluu add user-server

# 3. 整理依赖并运行
go mod tidy
go run ./apps/user-server
```

默认监听 `:8080`：

```bash
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz
curl -X POST http://localhost:8080/greet -H "Content-Type: application/json" -d "{\"name\":\"Ada\"}"
```

## 平台与应用服务

一个平台包含多个应用服务，**每个应用服务 = 独立进程 = 一个 `main.go` = 一个 `goluu.App`**，平台根目录共享单一 `go.mod`。

```text
platform/
├── go.mod                  平台唯一 Go module
├── Makefile                平台级 build/vet/test/check
├── AGENTS.md               平台级 Agent 约定
├── README.md
└── apps/
    └── user-server/
        ├── main.go
        ├── configs/{app.yaml,biz.yaml}
        ├── internal/{model,handler}
        ├── AGENTS.md
        └── Makefile
```

- `goluu add <name>` 可在平台根目录或子目录执行，自动规范为 `<name>-server`
- 应用目录不单独创建 `go.mod`；依赖由平台根 `go.mod` 统一管理
- 模板为最小分层 HTTP 服务；PostgreSQL、Redis、NATS 示例见模板 README
- 应用服务之间只通过 HTTP / NATS 通信

## 文档导航

| 文档 | 职责 |
| --- | --- |
| [开发指南（HTML）](docs/development.html) | 完整开发参考：架构、生命周期、配置、HTTP、日志、追踪、NATS、子包、CLI |
| [模板 README](cmd/goluu/testdata/template/README.md) | 脚手架生成的目录说明与可选能力示例 |
| [模板 AGENTS.md](cmd/goluu/testdata/template/AGENTS.md) | 业务应用服务编码规范 |
| [AGENTS.md](AGENTS.md) | goluu 框架自身维护约定 |
| [doc.go](doc.go) | Go 包级文档 |
| [LICENSE](LICENSE) | MIT 许可证 |

## 质量保障

```bash
make check
# go build ./... && go vet ./... && go test ./... && go run ./cmd/goluu check
```

## License

[MIT](LICENSE) © chenparty
