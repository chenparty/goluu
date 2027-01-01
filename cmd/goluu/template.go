package main

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed all:testdata/template
var templateFS embed.FS

const templateRoot = "testdata/template"

// renderTemplate 将内嵌模板目录渲染到 target，替换 {{module}} 与 {{name}}。
// 模板文件名以 .tmpl 结尾时去掉该后缀（避免 Go 工具链把模板识别为子模块）。
func renderTemplate(template fs.FS, root, target, module, name string) error {
	return fs.WalkDir(template, root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel := strings.TrimPrefix(p, root)
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" {
			return nil
		}
		if d.IsDir() {
			dst := filepath.Join(target, filepath.FromSlash(rel))
			return os.MkdirAll(dst, 0o755)
		}
		dst := filepath.Join(target, filepath.FromSlash(strings.TrimSuffix(rel, ".tmpl")))
		data, err := fs.ReadFile(template, p)
		if err != nil {
			return err
		}
		content := strings.ReplaceAll(string(data), "{{module}}", module)
		content = strings.ReplaceAll(content, "{{name}}", name)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, []byte(content), 0o644)
	})
}
