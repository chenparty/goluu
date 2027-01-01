package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCheckFileLoggerChains 验证检查器能识别直接与链式无 ctx 日志调用，并放行带 ctx 的调用。
func TestCheckFileLoggerChains(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		wantLog bool
	}{
		{
			name: "direct logger",
			src: `package handler

func handle(app any) {
	app.Logger().Info("hello")
}
`,
			wantLog: true,
		},
		{
			name: "logger with chain",
			src: `package handler

func handle(app any) {
	app.Logger().With("component", "x").Info("hello")
}
`,
			wantLog: true,
		},
		{
			name: "logger with multiple chains",
			src: `package handler

func handle(app any) {
	app.Logger().WithGroup("g").With("component", "x").Warn("hello")
}
`,
			wantLog: true,
		},
		{
			name: "logger with context",
			src: `package handler

func handle(app any) {
	app.Logger().With("component", "x").InfoContext(context.Background(), "hello")
}
`,
			wantLog: false,
		},
		{
			name: "unrelated info method",
			src: `package handler

func handle(metrics any) {
	metrics.With("component", "x").Info("hello")
}
`,
			wantLog: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "handler.go")
			if err := os.WriteFile(file, []byte(tc.src), 0o644); err != nil {
				t.Fatalf("write temp file: %v", err)
			}
			violations, err := checkFile(file, kindHandler)
			if err != nil {
				t.Fatalf("checkFile: %v", err)
			}
			got := false
			for _, v := range violations {
				if v.rule == "log" {
					got = true
					break
				}
			}
			if got != tc.wantLog {
				t.Fatalf("log violation = %v, want %v; violations = %+v", got, tc.wantLog, violations)
			}
		})
	}
}

// TestCheckFileCrossAppInternalImport 验证检查器拦截跨应用 internal import，并放行本应用与共享契约。
func TestCheckFileCrossAppInternalImport(t *testing.T) {
	cases := []struct {
		name       string
		importPath string
		wantLayer  bool
	}{
		{
			name:       "cross app internal",
			importPath: "github.com/you/demo/apps/user-server/internal/model",
			wantLayer:  true,
		},
		{
			name:       "same app internal",
			importPath: "github.com/you/demo/apps/stats-server/internal/model",
			wantLayer:  false,
		},
		{
			name:       "shared contract",
			importPath: "github.com/you/demo/pkg/contracts/device",
			wantLayer:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "apps", "stats-server", "internal", "handler")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			file := filepath.Join(dir, "handler.go")
			src := "package handler\n\nimport _ \"" + tc.importPath + "\"\n"
			if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
				t.Fatalf("write temp file: %v", err)
			}
			violations, err := checkFile(file, kindHandler)
			if err != nil {
				t.Fatalf("checkFile: %v", err)
			}
			got := false
			for _, v := range violations {
				if v.rule == "layer" {
					got = true
					break
				}
			}
			if got != tc.wantLayer {
				t.Fatalf("layer violation = %v, want %v; violations = %+v", got, tc.wantLayer, violations)
			}
		})
	}
}
