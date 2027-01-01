package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	"github.com/chenparty/goluu"

	"{{module}}/internal/handler"
)

// bizConfig 是业务配置，独立于 goluu 框架配置。
type bizConfig struct {
	GreetingPrefix string `yaml:"greeting_prefix"`
}

// resolveConfigPath 兼容从平台根目录或应用目录启动：依次查找 configs/ 与 apps/{{name}}/configs/。
func resolveConfigPath(file string) string {
	candidates := []string{
		filepath.Join("configs", file),
		filepath.Join("apps", "{{name}}", "configs", file),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return candidates[0]
}

// main 装配并运行应用服务：加载配置、注册路由、启动 HTTP。
func main() {
	var biz bizConfig
	app, err := goluu.New(
		goluu.WithConfigPath(resolveConfigPath("app.yaml")),
		goluu.WithBizConfigFile(resolveConfigPath("biz.yaml"), &biz),
	)
	if err != nil {
		log.Fatal(err)
	}

	handler.Register(app.HTTP(), biz.GreetingPrefix)

	if err := app.Run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
