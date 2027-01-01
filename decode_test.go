package goluu

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// decodeTestPayload 是解码测试载荷。
type decodeTestPayload struct {
	Name string `json:"name"`
}

// TestDecodeJSON 验证正常解码与错误映射。
func TestDecodeJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"Ada"}`))
	rec := httptest.NewRecorder()
	got, err := DecodeJSON[decodeTestPayload](rec, req)
	if err != nil {
		t.Fatalf("DecodeJSON: %v", err)
	}
	if got.Name != "Ada" {
		t.Fatalf("name = %q", got.Name)
	}

	badReq := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":`))
	_, err = DecodeJSON[decodeTestPayload](httptest.NewRecorder(), badReq)
	appErr, ok := err.(*AppError)
	if !ok || appErr.Status != http.StatusBadRequest || appErr.Code != CodeBadRequest {
		t.Fatalf("err = %#v", err)
	}
}

// TestDecodeJSONTrailing 验证拒绝 JSON 值后的额外内容。
func TestDecodeJSONTrailing(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"Ada"}{"x":1}`))
	_, err := DecodeJSON[decodeTestPayload](httptest.NewRecorder(), req)
	if err == nil {
		t.Fatal("expected error for trailing content")
	}
}

// TestDecodeJSONTooLarge 验证超过上限返回 413。
func TestDecodeJSONTooLarge(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"`+strings.Repeat("a", 100)+`"}`))
	rec := httptest.NewRecorder()
	_, err := DecodeJSONWithLimit[decodeTestPayload](rec, req, 16)
	appErr, ok := err.(*AppError)
	if !ok || appErr.Status != http.StatusRequestEntityTooLarge || appErr.Code != CodePayloadTooLarge {
		t.Fatalf("err = %#v", err)
	}
}
