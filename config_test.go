package goluu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeTempFile 在测试临时目录写入文件并返回路径。
func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// TestZeroConfigDefaults 验证无参数时可零配置启动，且不启用 HTTP/NATS。
func TestZeroConfigDefaults(t *testing.T) {
	cfg, err := resolveConfig(defaultOptions())
	if err != nil {
		t.Fatalf("resolveConfig: %v", err)
	}
	if cfg.App.Name != "goluu-app" {
		t.Fatalf("App.Name = %q, want goluu-app", cfg.App.Name)
	}
	if cfg.HTTP != nil {
		t.Fatal("HTTP should be disabled by default")
	}
	if cfg.NATS != nil {
		t.Fatal("NATS should be disabled by default")
	}
	if len(cfg.Log.Outputs) != 1 || cfg.Log.Outputs[0].Type != "stdout" {
		t.Fatalf("unexpected default log outputs: %+v", cfg.Log.Outputs)
	}
}

// TestConfigStrictUnknownField 验证未知配置字段会严格报错。
func TestConfigStrictUnknownField(t *testing.T) {
	path := writeTempFile(t, "app.yaml", "app:\n  name: demo\n  unknown_field: 1\n")
	o := defaultOptions()
	o.configPath = path
	if _, err := resolveConfig(o); err == nil {
		t.Fatal("expected strict decode error for unknown field")
	}
}

// TestConfigEnvOverride 验证环境变量覆盖及 HTTP 段按需创建。
func TestConfigEnvOverride(t *testing.T) {
	t.Setenv("APP_APP__NAME", "env-service")
	t.Setenv("APP_APP__SHUTDOWN_TIMEOUT", "20s")
	t.Setenv("APP_HTTP__ADDR", ":9090")
	t.Setenv("APP_LOG__OUTPUTS", "ignored-non-scalar")

	cfg, err := resolveConfig(defaultOptions())
	if err != nil {
		t.Fatalf("resolveConfig: %v", err)
	}
	if cfg.App.Name != "env-service" {
		t.Fatalf("App.Name = %q", cfg.App.Name)
	}
	if cfg.App.ShutdownTimeout != 20*time.Second {
		t.Fatalf("ShutdownTimeout = %v", cfg.App.ShutdownTimeout)
	}
	if cfg.HTTP == nil || cfg.HTTP.Addr != ":9090" {
		t.Fatalf("HTTP = %+v", cfg.HTTP)
	}
}

// TestConfigPlaceholderAndBiz 验证 {service} 占位符与业务配置严格解码。
func TestConfigPlaceholderAndBiz(t *testing.T) {
	appPath := writeTempFile(t, "app.yaml", `
app:
  name: order-server
log:
  outputs:
    - type: file
      file: "logs/{service}.log"
      level: debug
`)
	o := defaultOptions()
	o.configPath = appPath
	cfg, err := resolveConfig(o)
	if err != nil {
		t.Fatalf("resolveConfig: %v", err)
	}
	if cfg.Log.Outputs[0].File != "logs/order-server.log" {
		t.Fatalf("file = %q", cfg.Log.Outputs[0].File)
	}

	bizPath := writeTempFile(t, "biz.yaml", "greeting_prefix: \"{service}: \"\n")
	var biz struct {
		GreetingPrefix string `yaml:"greeting_prefix"`
	}
	if err := loadBizConfig(bizPath, cfg.App.Name, &biz); err != nil {
		t.Fatalf("loadBizConfig: %v", err)
	}
	if biz.GreetingPrefix != "order-server: " {
		t.Fatalf("GreetingPrefix = %q", biz.GreetingPrefix)
	}
}

// TestConfigNATSLogRequiresNATS 验证 nats 日志输出缺少 nats 配置时报错。
func TestConfigNATSLogRequiresNATS(t *testing.T) {
	path := writeTempFile(t, "app.yaml", `
app:
  name: demo
log:
  outputs:
    - type: nats
      subject: "logs.demo"
`)
	o := defaultOptions()
	o.configPath = path
	if _, err := resolveConfig(o); err == nil || !strings.Contains(err.Error(), "no nats section") {
		t.Fatalf("err = %v, want no nats section error", err)
	}
}
