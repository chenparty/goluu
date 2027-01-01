# {{name}}

基于 [goluu](https://github.com/chenparty/goluu) 的平台骨架，包含多个相互独立的应用服务。

平台根目录使用单一 Go module：`{{module}}`

## 添加应用服务

```bash
goluu add user-server
```

也可以省略 `-server` 后缀，`goluu add user` 会自动规范为 `user-server`，并生成到 `apps/user-server/`（应用代码在根 module 下的导入路径为 `{{module}}/apps/user-server/...`，不使用独立 `go.mod`）。

```bash
go mod tidy
go run ./apps/user-server
```

进入应用目录运行也可以（Go 会向上找到平台根 `go.mod`）：

```bash
cd apps/user-server
go run .
```

## 目录结构

```text
.
├── go.mod                    平台唯一 Go module
├── Makefile                  平台级 build / vet / test / check
├── AGENTS.md                 平台级 Agent 约定
└── apps/
    └── <name>-server/        每个应用服务独立 main.go、配置、internal 与进程
```

## 常用命令

```bash
make check                  # 编译、vet、测试并检查全平台分层约束
go run ./apps/user-server   # 启动指定应用服务
go build ./...              # 检查全平台编译
```
