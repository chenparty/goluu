package main

import (
	"bufio"
	"embed"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var appNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

//go:embed all:testdata/platform
var platformTemplateFS embed.FS

const platformTemplateRoot = "testdata/platform"

// confirmInitOverwrite 在平台目录已存在时提示用户确认是否继续初始化。
// 读取 stdin 的一行输入，仅 y / yes 视为同意；EOF 或其他输入视为取消。
func confirmInitOverwrite(target string) (bool, error) {
	fmt.Fprintf(os.Stderr, "警告: 目标目录 %q 已存在，继续初始化会写入并覆盖同名模板文件。\n是否继续？[y/N]: ", target)
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// runInit 初始化平台骨架：创建根 go.mod、apps/ 目录、平台 Makefile、README、AGENTS.md。
// 若目标目录已存在，会先提醒用户；用户确认后继续并覆盖同名模板文件。
func runInit(args []string) error {
	flagSet := flag.NewFlagSet("init", flag.ContinueOnError)
	flagSet.SetOutput(os.Stderr)
	module := flagSet.String("module", "", "平台 Go module 路径（默认使用目录名）")
	if err := flagSet.Parse(args); err != nil {
		return err
	}
	if flagSet.NArg() != 1 {
		return fmt.Errorf("usage: goluu init [-module <module>] <dir>")
	}

	target := flagSet.Arg(0)
	if info, err := os.Stat(target); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("target %q exists and is not a directory", target)
		}
		ok, err := confirmInitOverwrite(target)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("init cancelled: directory %q already exists", target)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	name := filepath.Base(abs)
	mod := strings.TrimSpace(*module)
	if mod == "" {
		mod = filepath.ToSlash(name)
	}
	mod = strings.TrimRight(mod, "/")

	if err := renderTemplate(platformTemplateFS, platformTemplateRoot, target, mod, name); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(target, "apps"), 0o755); err != nil {
		return err
	}

	fmt.Printf("已创建平台 %s (module: %s)\n\n下一步：\n  cd %s\n  goluu add user-server\n  go mod tidy\n  go run ./apps/user-server\n", name, mod, target)
	return nil
}

// runAdd 在平台内新增应用服务，自动生成到 apps/<name>-server（共享平台根 go.mod）。
func runAdd(args []string) error {
	flagSet := flag.NewFlagSet("add", flag.ContinueOnError)
	flagSet.SetOutput(os.Stderr)
	if err := flagSet.Parse(args); err != nil {
		return err
	}
	if flagSet.NArg() != 1 {
		return fmt.Errorf("usage: goluu add <name>（在平台根目录或任意子目录执行，自动生成到 apps/<name>-server）")
	}

	name := normalizeAppName(flagSet.Arg(0))
	if name == "" {
		return fmt.Errorf("invalid app name %q", flagSet.Arg(0))
	}

	root, mod, err := findPlatformRoot()
	if err != nil {
		return err
	}
	target := filepath.Join(root, "apps", name)
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("app directory %q already exists", target)
	} else if !os.IsNotExist(err) {
		return err
	}

	appMod := strings.TrimRight(mod, "/") + "/apps/" + name
	if err := renderTemplate(templateFS, templateRoot, target, appMod, name); err != nil {
		return err
	}

	fmt.Printf("已创建应用服务 %s (module: %s)\n\n下一步（在平台根目录执行）：\n  go mod tidy\n  go run ./apps/%s\n", name, appMod, name)
	return nil
}

// normalizeAppName 规范化应用服务名：非法字符返回空串，未带 -server 后缀时自动补齐。
func normalizeAppName(raw string) string {
	name := strings.TrimSpace(raw)
	if name == "" || name == "." || name == ".." {
		return ""
	}
	if strings.ContainsAny(name, "/\\ \t\r\n") {
		return ""
	}
	if !strings.HasSuffix(name, "-server") {
		name += "-server"
	}
	if !appNamePattern.MatchString(name) {
		return ""
	}
	return name
}

// findPlatformRoot 从当前工作目录向上查找平台根目录（包含 go.mod 与 apps/ 目录）。
func findPlatformRoot() (root, module string, err error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	for {
		modPath := filepath.Join(dir, "go.mod")
		data, readErr := os.ReadFile(modPath)
		if readErr == nil {
			mod := parseModulePath(string(data))
			if mod == "" {
				return "", "", fmt.Errorf("module directive not found in %s", modPath)
			}
			if info, statErr := os.Stat(filepath.Join(dir, "apps")); statErr == nil && info.IsDir() {
				return dir, mod, nil
			}
		} else if !os.IsNotExist(readErr) {
			return "", "", readErr
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", "", fmt.Errorf("not inside a goluu platform (run 'goluu init' first)")
}

// parseModulePath 从 go.mod 内容中解析 module 路径。
func parseModulePath(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "module ") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "module "))
		if idx := strings.Index(rest, "//"); idx >= 0 {
			rest = strings.TrimSpace(rest[:idx])
		}
		return strings.Trim(rest, `"`)
	}
	return ""
}
