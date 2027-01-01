package goluu

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// DefaultMaxBodyBytes 是 DecodeJSON 默认允许的最大请求体字节数（1 MiB）。
const DefaultMaxBodyBytes int64 = 1 << 20

// DecodeJSON 使用默认 1 MiB 上限解码 JSON 请求体。
// 失败时返回 *AppError（400 BAD_REQUEST 或 413 PAYLOAD_TOO_LARGE）。
func DecodeJSON[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	return DecodeJSONWithLimit[T](w, r, DefaultMaxBodyBytes)
}

// DecodeJSONWithLimit 按指定字节上限解码 JSON 请求体，maxBytes <= 0 表示不限制。
// 请求体必须是完整 JSON 值，且不允许在首个值之后附带额外内容。
func DecodeJSONWithLimit[T any](w http.ResponseWriter, r *http.Request, maxBytes int64) (T, error) {
	var v T
	if r.Body == nil {
		return v, BadRequest("request body is required")
	}
	body := r.Body
	if maxBytes > 0 {
		body = http.MaxBytesReader(w, r.Body, maxBytes)
	}
	dec := json.NewDecoder(body)
	if err := dec.Decode(&v); err != nil {
		return v, decodeError(err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return v, decodeError(err)
	}
	return v, nil
}

// decodeError 将 JSON 解码错误映射为框架 AppError。
func decodeError(err error) *AppError {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return &AppError{
			Status:  http.StatusRequestEntityTooLarge,
			Code:    CodePayloadTooLarge,
			Message: "request body too large",
		}
	}
	return BadRequest("invalid request body")
}
