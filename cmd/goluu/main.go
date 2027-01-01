package main

import (
	"fmt"
	"os"
)

// main 是 goluu CLI 入口，提供 init（平台）、add（应用服务）、check（架构约束检查）与 version 子命令。
func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "init":
		err = runInit(os.Args[2:])
	case "add":
		err = runAdd(os.Args[2:])
	case "check":
		err = runCheck(os.Args[2:])
	case "version", "-v", "--version":
		fmt.Printf("goluu version %s\n", resolveVersion())
		return
	case "-h", "--help", "help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "goluu:", err)
		os.Exit(1)
	}
}

// usage 打印命令行帮助。
func usage() {
	fmt.Fprintf(os.Stderr, `goluu - agent-first Go 后端基础库脚手架与约束检查 (%s)

用法:
  goluu init [-module <module>] <dir>  初始化平台骨架（含根 go.mod）
  goluu add <name>                     在平台中新增应用服务（生成到 apps/<name>-server）
  goluu check [dir]                    检查 internal 分层与编码约束（默认当前目录）
  goluu version                        显示版本号（也可用 -v / --version）
  goluu help                           显示帮助
`, resolveVersion())
}
