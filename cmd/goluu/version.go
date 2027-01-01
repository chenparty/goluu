package main

import (
	"runtime/debug"
	"strings"
	"time"
)

// version 可由构建时通过 -ldflags "-X main.version=v1.0.0" 覆盖；
// 默认不注入，优先读取 go install 安装的模块版本，否则按日期生成 vYYYY.MM.DD。
var version = ""

// dateVersion 将时间格式化为日期版本号 vYYYY.MM.DD。
func dateVersion(t time.Time) string {
	return "v" + t.UTC().Format("2006.01.02")
}

// resolveVersion 返回 CLI 版本号：
// 1. 构建时 -ldflags 注入的 version；
// 2. go install 模块版本（如 v1.0.0）；
// 3. 构建信息中的 git 提交时间（vcs.time）；
// 4. 当前 UTC 日期。
func resolveVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := strings.TrimSpace(info.Main.Version); v != "" && v != "(devel)" {
			return v
		}
		for _, setting := range info.Settings {
			if setting.Key == "vcs.time" {
				if t, err := time.Parse(time.RFC3339, setting.Value); err == nil {
					return dateVersion(t)
				}
			}
		}
	}
	return dateVersion(time.Now())
}
