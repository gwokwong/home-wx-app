// Package jwt 用标准库实现 HS256 JWT 的签发与校验（不引入第三方依赖）。
// claims 只含 openid / iat / exp；session_key 绝不进入 token。
package jwt

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Claims token 载荷。
type Claims struct {
	OpenID string `json:"openid"`
	IAT    int64  `json:"iat"`
	EXP    int64  `json:"exp"`
}

// 业务错误
var (
	ErrMalformed = errors.New("token 格式不正确")
	ErrSignature = errors.New("token 签名不匹配")
	ErrExpired   = errors.New("token 已过期")
)

var b64 = base64.RawURLEncoding

// Sign 签发 token，返回 token 与过期毫秒时间戳。
func Sign(secret, openid string, now time.Time, ttl time.Duration) (string, int64, error) {
	exp := now.Add(ttl)
	header := b64.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, err := json.Marshal(Claims{OpenID: openid, IAT: now.Unix(), EXP: exp.Unix()})
	if err != nil {
		return "", 0, err
	}
	signing := header + "." + b64.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signing))
	return signing + "." + b64.EncodeToString(mac.Sum(nil)), exp.UnixMilli(), nil
}

// Parse 校验 token 并返回 claims。
func Parse(secret, token string, now time.Time) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrMalformed
	}
	sig, err := b64.DecodeString(parts[2])
	if err != nil {
		return nil, ErrMalformed
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(mac.Sum(nil), sig) {
		return nil, ErrSignature
	}
	var head struct {
		Alg string `json:"alg"`
	}
	hb, err := b64.DecodeString(parts[0])
	if err != nil || json.Unmarshal(hb, &head) != nil || head.Alg != "HS256" {
		return nil, ErrMalformed
	}
	pb, err := b64.DecodeString(parts[1])
	if err != nil {
		return nil, ErrMalformed
	}
	var c Claims
	if err := json.Unmarshal(pb, &c); err != nil || c.OpenID == "" {
		return nil, ErrMalformed
	}
	if now.Unix() >= c.EXP {
		return nil, ErrExpired
	}
	return &c, nil
}
