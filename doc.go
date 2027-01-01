// Package goluu 是一个面向 AI Coding Agent 与人类开发者的开放式 Go 后端基础库。
//
// goluu 结合了清晰的应用生命周期与实用的 HTTP 工程化能力：
//   - App 以进程为单位，New 只加载配置与初始化日志，Run 负责连接依赖、执行启动钩子并启动服务；
//   - 支持 OnStart / OnClose 生命周期钩子，便于接入 gRPC、TCP、定时任务等自定义资源；
//   - HTTP 基于标准库 net/http.ServeMux，提供统一错误模型、DecodeJSON、默认中间件与健康检查；
//   - 配置使用 YAML + 环境变量覆盖，支持严格解码与独立业务配置；
//   - 日志支持 stdout / file / NATS 多路输出，每路独立等级，并自动关联 trace_id / span_id；
//   - 追踪采用 W3C Trace Context，不依赖 OpenTelemetry SDK；
//   - NATS 作为核心可选能力，自动处理 trace 传播、handler 超时与优雅关闭；
//   - PostgreSQL 与 Redis 作为独立子包（goluu/postgres、goluu/redis），核心包不强制依赖。
//
// 一个平台可以包含多个应用服务（如 apps/user-server、apps/order-server），每个应用服务对应
// 独立进程、独立 main.go 与独立 App，服务之间通过 HTTP / NATS 通信。
// 可使用 goluu init 初始化平台、goluu add 添加应用服务（平台根共享单一 go.mod），
// goluu check 校验分层与编码约束。
package goluu
