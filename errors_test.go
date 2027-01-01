package goluu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestErrorFromAppError 验证 AppError 输出统一 JSON 错误体并附带 request_id。
func TestErrorFromAppError(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(context.WithValue(req.Context(), requestIDKey{}, "req-123"))
	rec := httptest.NewRecorder()

	err := &AppError{
		Status:  http.StatusUnprocessableEntity,
		Code:    "ORDER_INVALID",
		Message: "invalid order",
		Details: map[string]string{"field": "amount"},
	}
	ErrorFrom(rec, req, err)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", rec.Code)
	}
	var body ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Code != "ORDER_INVALID" || body.Message != "invalid order" || body.RequestID != "req-123" {
		t.Fatalf("unexpected body: %+v", body)
	}
}

// TestErrorFromTimeout 验证超时映射为 504 REQUEST_TIMEOUT。
func TestErrorFromTimeout(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	ErrorFrom(rec, req, context.DeadlineExceeded)
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), CodeRequestTimeout) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

// TestErrorFromInternal 验证未知错误返回 500 且不暴露原始信息。
func TestErrorFromInternal(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	ErrorFrom(rec, req, Internal(context.DeadlineExceeded))
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504 for internal deadline exceeded", rec.Code)
	}
	rec2 := httptest.NewRecorder()
	ErrorFrom(rec2, req, Internal(context.Canceled))
	if rec2.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec2.Code)
	}
	if strings.Contains(rec2.Body.String(), "context canceled") {
		t.Fatalf("internal error leaked: %s", rec2.Body.String())
	}
}
