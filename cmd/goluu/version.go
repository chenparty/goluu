package main

import (
	"runtime/debug"
	"time"
)

// version 可由构建时通过 -ldflags "-X main.version=v2026.12.18" 覆盖；
// 默认不注入，自动按日期生成版本号（格式 vYYYY.MM.DD）。
var version = ""

// dateVersion 将时间格式化为日期版本号 vYYYY.MM.DD。
func dateVersion(t time.Time) string {
	return "v" + t.UTC().Format("2006.01.02")
}

// resolveVersion 返回 CLI 版本号：
// 1. 构建时 -ldflags 注入的 version；
// 2. 构建信息中的 git 提交时间（vcs.time）；
// 3. 当前 UTC 日期。
func resolveVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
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
