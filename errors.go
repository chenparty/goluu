package goluu

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
)

// 框架内置错误码。业务错误码由业务层自行定义。
const (
	CodeInternal         = "INTERNAL_ERROR"
	CodeBadRequest       = "BAD_REQUEST"
	CodeNotFound         = "NOT_FOUND"
	CodeMethodNotAllowed = "METHOD_NOT_ALLOWED"
	CodeNotReady         = "NOT_READY"
	CodePayloadTooLarge  = "PAYLOAD_TOO_LARGE"
	CodeRequestTimeout   = "REQUEST_TIMEOUT"
	CodeTooManyRequests  = "TOO_MANY_REQUESTS"
)

// AppError 是统一业务错误模型。
// Status 为 HTTP 状态码，Code 为机器可读错误码，Message 为面向调用方的提示，
// Details 可选（如字段级校验错误），Err 仅用于内部日志，不会返回给客户端。
type AppError struct {
	Status  int
	Code    string
	Message string
	Details any
	Err     error
}

// ErrorResponse 是统一 JSON 错误响应结构。
type ErrorResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Details   any    `json:"details,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

// Error 实现 error 接口。
func (e *AppError) Error() string { return e.Message }

// Unwrap 返回内部错误，便于 errors.Is/As 判断。
func (e *AppError) Unwrap() error { return e.Err }

// BadRequest 构造 400 错误，code 固定为 BAD_REQUEST。
func BadRequest(msg string) *AppError {
	return &AppError{Status: http.StatusBadRequest, Code: CodeBadRequest, Message: msg}
}

// NotFound 构造 404 错误，code 固定为 NOT_FOUND。
func NotFound(msg string) *AppError {
	return &AppError{Status: http.StatusNotFound, Code: CodeNotFound, Message: msg}
}

// Internal 构造 500 错误；原始 err 只进日志，不暴露给客户端。
func Internal(err error) *AppError {
	return &AppError{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "internal error", Err: err}
}

// writeError 输出统一错误响应并附带当前请求 request_id。
func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, details any) {
	JSON(w, status, ErrorResponse{
		Code:      code,
		Message:   message,
		Details:   details,
		RequestID: RequestIDFromContext(r.Context()),
	})
}

// ErrorFrom 将错误统一转换为 JSON 错误响应。
// 5xx 会记录原始 err 日志；context 超时映射为 504 REQUEST_TIMEOUT。
func ErrorFrom(w http.ResponseWriter, r *http.Request, err error) {
	logger := loggerFromContext(r.Context())
	var appErr *AppError
	if errors.As(err, &appErr) {
		if appErr.Status == http.StatusInternalServerError && errors.Is(appErr.Err, context.DeadlineExceeded) {
			logger.LogAttrs(r.Context(), slog.LevelWarn, "request timeout",
				slog.String("code", appErr.Code),
				slog.String("err", appErr.Err.Error()),
			)
			writeError(w, r, http.StatusGatewayTimeout, CodeRequestTimeout, "request timeout", nil)
			return
		}
		if appErr.Status >= http.StatusInternalServerError {
			attrs := []slog.Attr{
				slog.Int("status", appErr.Status),
				slog.String("code", appErr.Code),
			}
			if appErr.Err != nil {
				attrs = append(attrs, slog.String("err", appErr.Err.Error()))
			}
			logger.LogAttrs(r.Context(), slog.LevelError, "request failed", attrs...)
		}
		writeError(w, r, appErr.Status, appErr.Code, appErr.Message, appErr.Details)
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		logger.LogAttrs(r.Context(), slog.LevelWarn, "request timeout",
			slog.String("err", err.Error()),
		)
		writeError(w, r, http.StatusGatewayTimeout, CodeRequestTimeout, "request timeout", nil)
		return
	}
	logger.LogAttrs(r.Context(), slog.LevelError, "unhandled error",
		slog.String("err", err.Error()),
	)
	writeError(w, r, http.StatusInternalServerError, CodeInternal, "internal error", nil)
}
