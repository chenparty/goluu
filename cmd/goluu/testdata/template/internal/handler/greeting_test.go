package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chenparty/goluu"
)

// TestGreet 验证正常请求返回问候语。
func TestGreet(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, "Hello, ")

	req := httptest.NewRequest(http.MethodPost, "/greet", strings.NewReader(`{"name":"Ada"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Hello, Ada") {
		t.Fatalf("body = %s, want contains Hello, Ada", rec.Body.String())
	}
}

// TestGreetInvalidJSON 验证非法 JSON 返回统一 400 错误体。
func TestGreetInvalidJSON(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, "Hello, ")

	req := httptest.NewRequest(http.MethodPost, "/greet", strings.NewReader(`{"name":`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if !strings.Contains(rec.Body.String(), goluu.CodeBadRequest) {
		t.Fatalf("body = %s, want contains %s", rec.Body.String(), goluu.CodeBadRequest)
	}
}
