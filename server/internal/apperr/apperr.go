// Package apperr 定义带业务码的应用错误；handler 层统一转换为响应信封。
package apperr

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	"familyhandover/internal/constant"
)

// E 是可以直接返回给客户端的业务错误。
type E struct {
	Code    int    // 业务码（响应 code 字段）
	Status  int    // HTTP 状态码
	Message string // 面向用户的提示
	Err     error  // 内部原因，只写日志不下发
}

func (e *E) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

// Unwrap 支持 errors.Is / errors.As 向下查找原因。
func (e *E) Unwrap() error { return e.Err }

// New 构造业务错误。
func New(code, status int, format string, a ...any) *E {
	return &E{Code: code, Status: status, Message: fmt.Sprintf(format, a...)}
}

// Invalid 参数错误（400）。
func Invalid(format string, a ...any) *E {
	return New(constant.CodeInvalid, http.StatusBadRequest, format, a...)
}

// Unauthorized 未登录 / 凭证无效（401）。
func Unauthorized(format string, a ...any) *E {
	return New(constant.CodeUnauthorized, http.StatusUnauthorized, format, a...)
}

// TokenExpired 登录态过期（401），前端收到后重新 wx.login。
func TokenExpired() *E {
	return New(constant.CodeTokenExpired, http.StatusUnauthorized, "登录已过期，请重新登录")
}

// PayRequired 需要购买后才能使用（402）。
func PayRequired(format string, a ...any) *E {
	return New(constant.CodePayRequired, http.StatusPaymentRequired, format, a...)
}

// Forbidden 无权限（403）。
func Forbidden(format string, a ...any) *E {
	return New(constant.CodeForbidden, http.StatusForbidden, format, a...)
}

// NotFound 资源不存在（404）。
func NotFound(format string, a ...any) *E {
	return New(constant.CodeNotFound, http.StatusNotFound, format, a...)
}

// Conflict 状态冲突，例如 LWW 落败、墓碑不可复活（409）。
func Conflict(format string, a ...any) *E {
	return New(constant.CodeConflict, http.StatusConflict, format, a...)
}

// Limit 触发限额或限流（429）。
func Limit(format string, a ...any) *E {
	return New(constant.CodeLimit, http.StatusTooManyRequests, format, a...)
}

// Sec 内容安全拦截（422）。
func Sec(format string, a ...any) *E {
	return New(constant.CodeSecCheck, http.StatusUnprocessableEntity, format, a...)
}

// Unavailable 依赖的第三方暂不可用（503）。
func Unavailable(format string, a ...any) *E {
	return New(constant.CodeUnavailable, http.StatusServiceUnavailable, format, a...)
}

// Wrap 把任意错误归一化：已是 *E 原样返回；sql.ErrNoRows 转 404；其余转 500 并隐藏内部细节。
func Wrap(err error, format string, a ...any) error {
	if err == nil {
		return nil
	}
	var e *E
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, sql.ErrNoRows) {
		return NotFound("数据不存在")
	}
	return &E{Code: constant.CodeInternal, Status: http.StatusInternalServerError,
		Message: "服务暂时不可用，请稍后重试", Err: fmt.Errorf(format+": %w", append(a, err)...)}
}
