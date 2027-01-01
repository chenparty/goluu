package goluu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestAppLifecycleHooks 验证 OnStart 顺序、OnClose 逆序以及 Run/Shutdown。
func TestAppLifecycleHooks(t *testing.T) {
	app, err := New(WithoutHTTP())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	started := make(chan struct{})
	var events []string
	if err := app.OnStart(func(ctx context.Context) error {
		events = append(events, "start")
		close(started)
		return nil
	}); err != nil {
		t.Fatalf("OnStart: %v", err)
	}
	if err := app.OnClose(func() error {
		events = append(events, "close-1")
		return nil
	}); err != nil {
		t.Fatalf("OnClose: %v", err)
	}
	if err := app.OnClose(func() error {
		events = append(events, "close-2")
		return nil
	}); err != nil {
		t.Fatalf("OnClose: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- app.Run(context.Background()) }()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("OnStart hook was not called")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := app.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := "start,close-2,close-1"
	if got := strings.Join(events, ","); got != want {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

// TestNewHasNoNetworkSideEffects 验证 New 不会尝试连接 NATS。
func TestNewHasNoNetworkSideEffects(t *testing.T) {
	cfg := &Config{
		App:  AppConfig{Name: "demo"},
		NATS: &NATSConfig{URL: "nats://127.0.0.1:1"},
	}
	app, err := New(WithConfig(cfg))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer app.logging.close()
	if app.NATS() != nil {
		t.Fatal("NATS should not be connected in New")
	}
}

// TestShutdownBeforeRun 验证未启动时 Shutdown 直接返回 nil。
func TestShutdownBeforeRun(t *testing.T) {
	app, err := New(WithoutHTTP())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer app.logging.close()
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

// TestHTTPHandlerJSONErrors 验证路由、404/405 JSON 错误体、panic 恢复与 request_id。
func TestHTTPHandlerJSONErrors(t *testing.T) {
	app, err := New(WithHTTP(":0"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer app.logging.close()
	app.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"pong": "1"})
	})
	app.HandleFunc("GET /panic", func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})
	h := app.httpHandler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("ping status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("missing X-Request-ID header")
	}

	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("404 status = %d", rec404.Code)
	}
	var errBody ErrorResponse
	if err := json.Unmarshal(rec404.Body.Bytes(), &errBody); err != nil || errBody.Code != CodeNotFound {
		t.Fatalf("404 body = %s err=%v", rec404.Body.String(), err)
	}

	rec405 := httptest.NewRecorder()
	h.ServeHTTP(rec405, httptest.NewRequest(http.MethodPost, "/ping", nil))
	if rec405.Code != http.StatusMethodNotAllowed {
		t.Fatalf("405 status = %d body=%s", rec405.Code, rec405.Body.String())
	}
	if err := json.Unmarshal(rec405.Body.Bytes(), &errBody); err != nil || errBody.Code != CodeMethodNotAllowed {
		t.Fatalf("405 body = %s err=%v", rec405.Body.String(), err)
	}

	rec500 := httptest.NewRecorder()
	h.ServeHTTP(rec500, httptest.NewRequest(http.MethodGet, "/panic", nil))
	if rec500.Code != http.StatusInternalServerError {
		t.Fatalf("panic status = %d", rec500.Code)
	}
	if !strings.Contains(rec500.Body.String(), CodeInternal) {
		t.Fatalf("panic body = %s", rec500.Body.String())
	}
}

// TestReadyWithoutNATS 验证未配置 NATS 时 Ready 返回 nil。
func TestReadyWithoutNATS(t *testing.T) {
	app, err := New(WithoutHTTP())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer app.logging.close()
	if err := app.Ready(context.Background()); err != nil {
		t.Fatalf("Ready: %v", err)
	}
}
