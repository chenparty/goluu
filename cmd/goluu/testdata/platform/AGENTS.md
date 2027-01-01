# AGENTS.md

## 项目定位
本平台是一个单一 Go module（根目录唯一 `go.mod`），包含多个相互独立的应用服务。

## 平台约定
- 应用服务统一放在 `apps/<name>-server/` 下，每个应用 = 一个 `main.go` = 一个进程 = 一个 `goluu.App`，应用目录内不再单独创建 `go.mod`。
- 新增应用服务必须使用 `goluu add <name>`（生成到 `apps/<name>-server/`），不要手动复制目录；`goluu add` 会自动补齐 `-server` 后缀。
- 应用服务命名统一以 `-server` 结尾（如 `user-server`、`order-server`）。
- 应用服务之间只通过 HTTP / NATS 通信；禁止跨应用 import 对方的 `internal` 包。
- 跨应用共享的 DTO / 接口契约统一放在根目录 `pkg/contracts/<domain>/`（如 `pkg/contracts/device/device.go`），各应用通过 `<module>/pkg/contracts/<domain>` 引入；共享契约只依赖标准库或其他共享契约包，不得 import 任何应用的 `internal`。
- 应用私有模型放各自 `apps/<name>-server/internal/model/`；不要把应用内部实现细节提升为共享契约。修改共享契约后由 `go build ./...` / `make check` 统一校验所有引用方。
- 其他公共工具代码可放根目录 `pkg/` 或 `internal/shared/`，同样不得 import 任何应用的 `internal` 包。
- 依赖统一在平台根目录执行 `go mod tidy` 管理；不要在应用目录执行独立模块初始化。
- 每个应用内部的编码、配置、日志、数据库与分层规则见 `apps/<name>-server/AGENTS.md`。

## 常用命令
```bash
goluu add user-server        # 在 apps/user-server 生成应用服务
go mod tidy                  # 在平台根目录整理依赖
make check                   # 编译、vet、测试并检查全平台分层约束
go run ./apps/user-server    # 启动指定应用服务
```

## 完成标准
平台级修改后必须通过：

```bash
make check
```
