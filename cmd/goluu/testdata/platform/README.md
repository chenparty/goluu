# {{name}}

基于 [goluu](https://github.com/chenparty/goluu) 的平台骨架，根目录使用单一 Go module：`{{module}}`。

## 添加应用服务

```bash
goluu add user-server   # 自动补齐 -server，生成到 apps/user-server
go mod tidy
go run ./apps/user-server
```

`goluu add user` 同样生成 `apps/user-server/`；应用共享根 `go.mod`，不创建独立 `go.mod`。也可进入应用目录执行 `go run .`（Go 会向上找到根 `go.mod`）。

## 目录结构

```text
.
├── go.mod                    平台唯一 Go module
├── Makefile                  平台级 build / vet / test / check
├── AGENTS.md                 平台级 Agent 约定
└── apps/
    └── <name>-server/        独立 main.go、配置、internal 与进程
```

## 共享模型

跨应用共享的 DTO / 接口契约放在根目录 `pkg/contracts/<domain>/`，例如 `pkg/contracts/device/device.go`，各应用通过 `<module>/pkg/contracts/device` 引入；应用私有模型保留在各自 `internal/model/`，禁止跨应用 import `internal`。修改共享契约后由 `go build ./...` / `make check` 统一校验所有引用方。

## 常用命令

```bash
make check                  # 编译、vet、测试并检查分层约束
go build ./...              # 检查全平台编译
go run ./apps/user-server   # 启动指定应用
```
