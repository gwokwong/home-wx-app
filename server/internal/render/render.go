// Package render 负责统一的响应信封：{"code":0,"data":{...},"serverTime":<ms>}。
package render

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/constant"
)

// Envelope 是所有接口的响应结构（TDD 3.1）。
type Envelope struct {
	Code       int    `json:"code"`
	Message    string `json:"message,omitempty"`
	Data       any    `json:"data,omitempty"`
	ServerTime int64  `json:"serverTime"`
}

// JSON 写出任意 JSON 响应。
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// OK 写出成功响应。
func OK(w http.ResponseWriter, data any) {
	JSON(w, http.StatusOK, Envelope{Code: constant.CodeOK, Data: data, ServerTime: clock.NowMS()})
}

// Fail 把错误转换为失败响应；非业务错误只写日志，不向客户端泄露细节。
func Fail(w http.ResponseWriter, err error, log *slog.Logger) {
	var e *apperr.E
	if !errors.As(err, &e) {
		if log != nil {
			log.Error("internal error", "err", err.Error())
		}
		e = &apperr.E{Code: constant.CodeInternal, Status: http.StatusInternalServerError, Message: "服务暂时不可用，请稍后重试"}
	} else if log != nil && e.Status >= http.StatusInternalServerError {
		log.Error("upstream error", "code", e.Code, "err", err.Error())
	}
	JSON(w, e.Status, Envelope{Code: e.Code, Message: e.Message, ServerTime: clock.NowMS()})
}
