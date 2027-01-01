package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// pkgKind 表示 internal 下的分层包类型。
type pkgKind string

const (
	kindUnknown pkgKind = ""
	kindHandler pkgKind = "handler"
	kindService pkgKind = "service"
	kindStore   pkgKind = "store"
	kindModel   pkgKind = "model"
	kindOther   pkgKind = "other"
)

// violation 表示一条架构或编码约束违规。
type violation struct {
	pos     token.Position
	rule    string
	message string
}

// runCheck 扫描指定目录（默认当前目录）的 internal 分层包，校验 AGENTS.md 中的可自动检查规则。
func runCheck(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("usage: goluu check [dir]")
	}
	root := "."
	if len(args) == 1 {
		root = args[0]
	}
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", root)
	}

	var violations []violation
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "vendor", "testdata", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		kind := classifyDir(filepath.ToSlash(filepath.Dir(p)))
		if kind == kindUnknown {
			return nil
		}
		vs, err := checkFile(p, kind)
		if err != nil {
			return err
		}
		violations = append(violations, vs...)
		return nil
	})
	if err != nil {
		return err
	}

	for _, v := range violations {
		fmt.Fprintf(os.Stderr, "%s:%d:%d: [%s] %s\n", v.pos.Filename, v.pos.Line, v.pos.Column, v.rule, v.message)
	}
	if len(violations) > 0 {
		return fmt.Errorf("发现 %d 处架构/编码约束违规", len(violations))
	}
	fmt.Println("goluu check: ok")
	return nil
}

// classifyDir 根据目录路径判断其所属分层包类型。
// 认不出具体分层但位于 internal 下的包归为 kindOther，仍会应用通用编码规则。
func classifyDir(dir string) pkgKind {
	for _, kind := range []pkgKind{kindHandler, kindService, kindStore, kindModel} {
		suffix := "/internal/" + string(kind)
		if strings.HasSuffix(dir, suffix) || dir == strings.TrimPrefix(suffix, "/") {
			return kind
		}
	}
	if dir == "internal" || strings.HasPrefix(dir, "internal/") ||
		strings.Contains(dir, "/internal/") || strings.HasSuffix(dir, "/internal") {
		return kindOther
	}
	return kindUnknown
}

// isInternalPkg 判断 import 路径是否指向某个 internal 子包。
func isInternalPkg(importPath, pkg string) bool {
	return strings.HasSuffix(importPath, "/internal/"+pkg)
}

// checkFile 解析单个 Go 文件并收集全部违规项。
func checkFile(filename string, kind pkgKind) ([]violation, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, nil, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", filename, err)
	}

	var vs []violation
	add := func(node ast.Node, rule, msg string) {
		vs = append(vs, violation{pos: fset.Position(node.Pos()), rule: rule, message: msg})
	}
	currentApp := appNameFromFile(filename)

	// 规则一：分层依赖方向与跨应用 internal import。
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if strings.Contains(importPath, "/internal/") && currentApp != "" {
			if targetApp := appNameFromImport(importPath); targetApp != "" && targetApp != currentApp {
				add(imp, "layer", "禁止跨应用 import 对方的 internal 包，请通过 HTTP/NATS 或 pkg/contracts 共享契约")
			}
		}
		switch kind {
		case kindHandler:
			if isInternalPkg(importPath, "store") {
				add(imp, "layer", "handler 禁止直接 import store，请通过 service 访问数据")
			}
		case kindService:
			if isInternalPkg(importPath, "handler") {
				add(imp, "layer", "service 禁止 import handler")
			}
			if importPath == "github.com/jackc/pgx/v5/pgxpool" {
				add(imp, "layer", "service 禁止直接使用 *pgxpool.Pool，请通过 store 与 goluu/postgres 事务管理")
			}
		case kindStore:
			if isInternalPkg(importPath, "handler") || isInternalPkg(importPath, "service") {
				add(imp, "layer", "store 禁止 import handler/service")
			}
		case kindModel:
			if strings.Contains(importPath, "/internal/") {
				add(imp, "layer", "internal/model 必须保持为叶子包，不能 import 其他内部包")
			}
		}
	}

	// 规则二：禁止 os.Getenv、禁止不带 ctx 的日志调用、handler 禁止 AppError 字面量与匿名 struct。
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if ident, ok := sel.X.(*ast.Ident); ok {
				if ident.Name == "os" && (sel.Sel.Name == "Getenv" || sel.Sel.Name == "LookupEnv") {
					add(node, "config", "禁止直接读取环境变量，请通过 app.Config() 读取配置")
				}
			}
			switch sel.Sel.Name {
			case "Info", "Warn", "Error", "Debug":
				if isLoggerValue(sel.X) {
					add(node, "log", "日志调用必须带 ctx（如 InfoContext/LogAttrs）")
				}
			}
		case *ast.ValueSpec:
			if kind != kindHandler {
				return true
			}
			if _, ok := node.Type.(*ast.StructType); ok {
				add(node, "dto", "handler 中禁止使用内联匿名 struct，请在 internal/model 中定义具名 DTO")
			}
		case *ast.CompositeLit:
			if kind != kindHandler {
				return true
			}
			if _, ok := node.Type.(*ast.StructType); ok {
				add(node, "dto", "handler 中禁止使用内联匿名 struct，请在 internal/model 中定义具名 DTO")
				return true
			}
			sel, ok := node.Type.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if ok && ident.Name == "goluu" && sel.Sel.Name == "AppError" {
				add(node, "error", "handler 中禁止直接构造 goluu.AppError 字面量，请使用 internal/apperrors 构造器")
			}
		}
		return true
	})

	return vs, nil
}

// appNameFromFile 从文件绝对路径中提取 apps/<name> 的应用名；不在 apps 目录下时返回空串。
func appNameFromFile(filename string) string {
	abs, err := filepath.Abs(filename)
	if err != nil {
		return ""
	}
	return appNameFromSlashPath(filepath.ToSlash(abs))
}

// appNameFromImport 从 import 路径中提取 apps/<name> 的应用名。
func appNameFromImport(importPath string) string {
	return appNameFromSlashPath(importPath)
}

// appNameFromSlashPath 从包含 /apps/<name>/ 的路径中提取应用名。
func appNameFromSlashPath(path string) string {
	const marker = "/apps/"
	idx := strings.Index(path, marker)
	if idx < 0 {
		return ""
	}
	rest := path[idx+len(marker):]
	name, _, _ := strings.Cut(rest, "/")
	return name
}

// isLoggerValue 判断表达式是否为日志器或其链式调用（如 app.Logger()、app.Logger().With(...)）。
func isLoggerValue(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name == "logger" || e.Name == "log" || e.Name == "slog"
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if sel.Sel.Name == "Logger" {
			return true
		}
		return isLoggerValue(sel.X)
	default:
		return false
	}
}
