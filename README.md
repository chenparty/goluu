# goluu

[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![License](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

面向 AI Coding Agent 与人类开发者的开放式、Agent-first Go 后端基础库：清晰的生命周期、标准库 HTTP、严格配置、多路日志、W3C 追踪与可选 NATS；PostgreSQL / Redis 作为独立子包按需引入。

## 特性

- **生命周期**：`New` 只加载配置与日志，`Run(ctx)` 才连接依赖并启动服务；`OnStart` / `OnClose` 管理自定义资源
- **HTTP**：标准库 `ServeMux`，显式启用；统一 JSON 404/405、`AppError` / `ErrorFrom` / `DecodeJSON[T]`，内置超时、限流、panic 恢复与健康检查
- **配置**：YAML + `APP_` 环境变量覆盖 + 默认值；框架配置与业务配置分离并严格解码，支持 `{service}` 占位符
- **日志与追踪**：stdout / file / NATS 多路日志，每路独立等级；W3C `traceparent` / `tracestate` 贯穿 HTTP 与 NATS
- **可选子包**：`goluu/postgres`（pgxpool + 事务，无迁移）、`goluu/redis`
- **工具链**：`goluu init` / `add` / `check`；平台共享单一 `go.mod`，每个应用独立进程与 `goluu.App`

## 快速开始

要求 **Go 1.27+**。

```bash
go install github.com/chenparty/goluu/cmd/goluu@latest

goluu init -module github.com/you/platform platform
cd platform
goluu add user-server
go mod tidy
go run ./apps/user-server
```

默认监听 `:8080`，提供 `GET /healthz`、`GET /readyz` 与示例接口 `POST /greet`：

```bash
curl -X POST http://localhost:8080/greet -H "Content-Type: application/json" -d "{\"name\":\"Ada\"}"
```

## 平台结构

每个应用服务 = 独立进程 = 一个 `main.go` = 一个 `goluu.App`，平台根目录共享单一 `go.mod`。

```text
platform/
├── go.mod                  平台唯一 Go module
├── Makefile                平台级 build / vet / test / check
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

- `goluu add <name>` 自动规范为 `<name>-server`，可在平台根目录或子目录执行
- 应用目录不创建 `go.mod`；应用之间只通过 HTTP / NATS 通信
- 跨应用共享 DTO / 接口契约放平台根 `pkg/contracts/<domain>/`；应用私有模型留在各自 `internal/model/`
- 模板为最小分层 HTTP 服务；PostgreSQL / Redis / sqlc / NATS 示例见模板 README

## 文档

| 文档 | 内容 |
| --- | --- |
| [开发指南（HTML）](docs/development.html) | 架构、配置、HTTP、日志、追踪、NATS、子包与 CLI 完整参考 |
| [模板 README](cmd/goluu/testdata/template/README.md) | 脚手架目录与可选能力示例 |
| [AGENTS.md](AGENTS.md) | 框架维护约定与可执行约束 |
| [doc.go](doc.go) | Go 包级文档 |

## 质量保障

```bash
make check
```

[MIT](LICENSE) © chenparty
