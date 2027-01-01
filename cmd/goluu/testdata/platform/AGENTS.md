# AGENTS.md

## 平台约定
- 本平台是一个单一 Go module（根目录唯一 `go.mod`），包含多个应用服务。
- 应用服务统一放在 `apps/<name>-server/` 下，每个应用 = 一个 `main.go` = 一个进程 = 一个 `goluu.App`，目录内不再单独创建 `go.mod`。
- 新增应用服务必须使用 `goluu add <name>`（生成到 `apps/<name>-server/`），不要手动复制目录。
- 应用服务之间只通过 HTTP / NATS 通信；禁止跨应用 import 对方的 `internal` 包。
- 公共代码放在根目录 `pkg/` 或 `internal/shared/` 等共享位置；升级依赖在平台根目录统一执行 `go mod tidy`。
- 应用服务命名统一以 `-server` 结尾（如 `user-server`、`order-server`）。
- 每个应用内部的编码与分层规则见 `apps/<name>-server/AGENTS.md`。

## 完成标准
平台级修改后必须通过：

```bash
make check
```
