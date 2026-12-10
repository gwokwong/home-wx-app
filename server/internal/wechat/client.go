// Package wechat 封装微信平台接口：登录凭据、access_token 缓存、内容安全、订阅消息、小程序码，
// 以及消息推送（虚拟支付发货通知）的签名校验与解密。
package wechat

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"familyhandover/internal/config"
	"familyhandover/internal/repository"
)

const apiBase = "https://api.weixin.qq.com"

// ErrRefused 用户拒收订阅消息（43101）或 openid 不可用（40003），应清零该模板额度。
var ErrRefused = errors.New("subscribe message refused by user")

// APIError 微信接口返回的业务错误。
type APIError struct {
	Code int
	Msg  string
}

func (e *APIError) Error() string { return fmt.Sprintf("wechat api error %d: %s", e.Code, e.Msg) }

// IsTokenInvalid 是否为 access_token 失效类错误（刷新后可重试）。
func IsTokenInvalid(err error) bool {
	var e *APIError
	return errors.As(err, &e) && (e.Code == 40001 || e.Code == 40014 || e.Code == 42001)
}

// Client 微信接口客户端。未配置 AppID/Secret 时 Enabled() 为 false，调用方应跳过依赖微信的逻辑。
type Client struct {
	cfg  *config.Config
	db   *sql.DB
	log  *slog.Logger
	http *http.Client

	mu  sync.Mutex
	tok string
	exp time.Time
}

// New 创建客户端；db 用于把 access_token 持久化到 app_config（进程重启后可复用未过期的 token）。
func New(cfg *config.Config, db *sql.DB, log *slog.Logger) *Client {
	return &Client{cfg: cfg, db: db, log: log, http: &http.Client{Timeout: 12 * time.Second}}
}

// Enabled 是否已配置微信凭证。
func (c *Client) Enabled() bool { return c.cfg.WeChat.AppID != "" && c.cfg.WeChat.Secret != "" }

// envVersion 订阅消息跳转的小程序版本。
func (c *Client) state() string {
	if c.cfg.IsProd() {
		return "formal"
	}
	return "developer"
}

// ---------- access_token ----------

type tokenResp struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
	ErrCode     int    `json:"errcode"`
	ErrMsg      string `json:"errmsg"`
}

const tokenKey = "wx_access_token"

// Token 返回可用的 access_token；内存缓存 → app_config → 重新获取。
func (c *Client) Token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tok != "" && time.Now().Before(c.exp) {
		return c.tok, nil
	}
	if c.loadSaved() {
		return c.tok, nil
	}
	if err := c.fetchToken(ctx); err != nil {
		return "", err
	}
	return c.tok, nil
}

// RefreshToken 强制刷新 access_token（cron 每 7000s 调用），并持久化。
func (c *Client) RefreshToken(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fetchToken(ctx)
}

// Invalidate 清空内存中的 token（收到失效错误码时调用）。
func (c *Client) Invalidate() {
	c.mu.Lock()
	c.tok, c.exp = "", time.Time{}
	c.mu.Unlock()
}

func (c *Client) loadSaved() bool {
	if c.db == nil {
		return false
	}
	raw, ok, err := repository.GetConfig(context.Background(), c.db, tokenKey)
	if err != nil || !ok {
		return false
	}
	var saved struct {
		Token    string `json:"token"`
		ExpireAt int64  `json:"expireAt"`
	}
	if json.Unmarshal([]byte(raw), &saved) != nil || saved.Token == "" || saved.ExpireAt <= time.Now().Add(time.Minute).UnixMilli() {
		return false
	}
	c.tok, c.exp = saved.Token, time.UnixMilli(saved.ExpireAt)
	return true
}

func (c *Client) fetchToken(ctx context.Context) error {
	var out tokenResp
	q := url.Values{"grant_type": {"client_credential"}, "appid": {c.cfg.WeChat.AppID}, "secret": {c.cfg.WeChat.Secret}}
	if err := c.httpJSON(ctx, http.MethodGet, apiBase+"/cgi-bin/token?"+q.Encode(), nil, &out); err != nil {
		return err
	}
	if out.AccessToken == "" {
		return &APIError{Code: out.ErrCode, Msg: out.ErrMsg}
	}
	c.tok = out.AccessToken
	c.exp = time.Now().Add(time.Duration(out.ExpiresIn-300) * time.Second)
	if c.db != nil {
		raw, _ := json.Marshal(map[string]any{"token": c.tok, "expireAt": c.exp.UnixMilli()})
		if err := repository.SetConfig(ctx, c.db, tokenKey, string(raw), time.Now().UnixMilli()); err != nil && c.log != nil {
			c.log.Warn("save access_token failed", "err", err.Error())
		}
	}
	return nil
}

// ---------- 登录 ----------

// Code2Session 用 wx.login 的 code 换取 openid 与 session_key。session_key 只留在服务端。
func (c *Client) Code2Session(ctx context.Context, code string) (openid, sessionKey string, err error) {
	var out struct {
		OpenID     string `json:"openid"`
		SessionKey string `json:"session_key"`
		ErrCode    int    `json:"errcode"`
		ErrMsg     string `json:"errmsg"`
	}
	q := url.Values{"appid": {c.cfg.WeChat.AppID}, "secret": {c.cfg.WeChat.Secret},
		"js_code": {code}, "grant_type": {"authorization_code"}}
	if err := c.httpJSON(ctx, http.MethodGet, apiBase+"/sns/jscode2session?"+q.Encode(), nil, &out); err != nil {
		return "", "", err
	}
	if out.OpenID == "" {
		return "", "", &APIError{Code: out.ErrCode, Msg: out.ErrMsg}
	}
	return out.OpenID, out.SessionKey, nil
}

// ---------- 内容安全 ----------

// MsgSecCheck 文本内容安全检测；pass=false 表示命中风险内容。
func (c *Client) MsgSecCheck(ctx context.Context, openid, content string) (pass bool, err error) {
	var out struct {
		Result struct {
			Suggest string `json:"suggest"`
			Label   int    `json:"label"`
		} `json:"result"`
	}
	body := map[string]any{"content": content, "version": 2, "scene": 2, "openid": openid}
	if err := c.call(ctx, http.MethodPost, "/wxa/msg_sec_check", body, &out); err != nil {
		var e *APIError
		if errors.As(err, &e) && e.Code == 87014 {
			return false, nil
		}
		return false, err
	}
	return out.Result.Suggest == "pass", nil
}

// ---------- 订阅消息 ----------

// SubscribeSend 发送一次性订阅消息。用户拒收时返回 ErrRefused。
func (c *Client) SubscribeSend(ctx context.Context, openid, tmplID, page string, data map[string]any) error {
	body := map[string]any{
		"touser": openid, "template_id": tmplID, "page": page, "data": data,
		"miniprogram_state": c.state(), "lang": "zh_CN",
	}
	err := c.call(ctx, http.MethodPost, "/cgi-bin/message/subscribe/send", body, nil)
	var e *APIError
	if errors.As(err, &e) && (e.Code == 43101 || e.Code == 40003) {
		return ErrRefused
	}
	return err
}

// ---------- 小程序码 ----------

// QRCode 生成不限数量的小程序码（wxacode.getUnlimited），返回 PNG 字节。
// scene 仅允许 0-9a-zA-Z!#$&'()*+,/:;=?@-._~，且不超过 32 个字符。
func (c *Client) QRCode(ctx context.Context, scene, page string) ([]byte, error) {
	version := "develop"
	if c.cfg.IsProd() {
		version = "release"
	}
	body := map[string]any{"scene": scene, "page": page, "check_path": false, "env_version": version, "width": 430}
	raw, err := c.callRaw(ctx, http.MethodPost, "/wxa/getwxacodeunlimit", body)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		var e APIError
		if json.Unmarshal(raw, &e) == nil && e.Code != 0 {
			return nil, &e
		}
		return nil, fmt.Errorf("生成小程序码失败")
	}
	return raw, nil
}

// ---------- 消息推送（安全模式） ----------

// VerifySignature 校验消息推送签名：sha1(sort(token, timestamp, nonce, encrypt))。
func VerifySignature(token, timestamp, nonce, encrypt, signature string) bool {
	parts := []string{token, timestamp, nonce, encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:]) == strings.ToLower(signature)
}

// DecryptMsg 解密安全模式推送内容，返回明文 XML。
func DecryptMsg(aesKey, cipherText string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(aesKey + "=")
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("EncodingAESKey 无效")
	}
	data, err := base64.StdEncoding.DecodeString(cipherText)
	if err != nil {
		return nil, fmt.Errorf("密文无效")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data)%block.BlockSize() != 0 {
		return nil, fmt.Errorf("密文长度无效")
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, key[:16]).CryptBlocks(out, data)
	// 明文 = random(16B) + msgLen(4B, 网络字节序) + msg + appId
	if len(out) < 20 {
		return nil, fmt.Errorf("明文格式无效")
	}
	n := int(out[16])<<24 | int(out[17])<<16 | int(out[18])<<8 | int(out[19])
	if n < 0 || 20+n > len(out) {
		return nil, fmt.Errorf("明文长度无效")
	}
	return out[20 : 20+n], nil
}

// ---------- HTTP ----------

// call 带 access_token 调用接口并解码 JSON；token 失效时刷新后重试一次。
func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	raw, err := c.callRaw(ctx, method, path, in)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) callRaw(ctx context.Context, method, path string, in any) ([]byte, error) {
	tok, err := c.Token(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := c.request(ctx, method, path, tok, in)
	if err == nil || !IsTokenInvalid(err) {
		return raw, err
	}
	if err = c.RefreshToken(ctx); err != nil {
		return nil, err
	}
	if tok, err = c.Token(ctx); err != nil {
		return nil, err
	}
	return c.request(ctx, method, path, tok, in)
}

func (c *Client) request(ctx context.Context, method, path, tok string, in any) ([]byte, error) {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, apiBase+path+"?access_token="+url.QueryEscape(tok), body)
	if err != nil {
		return nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req)
}

func (c *Client) httpJSON(ctx context.Context, method, rawURL string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	data, err := c.do(req)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// do 执行请求：非 200 或 errcode≠0 统一返回 *APIError。
func (c *Client) do(req *http.Request) ([]byte, error) {
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求微信接口失败: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, &APIError{Code: res.StatusCode, Msg: strings.TrimSpace(string(data))}
	}
	var probe struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if json.Unmarshal(data, &probe) == nil && probe.ErrCode != 0 {
		return nil, &APIError{Code: probe.ErrCode, Msg: probe.ErrMsg}
	}
	return data, nil
}

// ImageCheck 在存储前同步检查上传图片，检查失败不会写入家庭目录。
func (c *Client) ImageCheck(ctx context.Context, raw []byte) error {
	tok, e := c.Token(ctx)
	if e != nil {
		return e
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	part, e := w.CreateFormFile("media", "image.jpg")
	if e != nil {
		return e
	}
	if _, e = part.Write(raw); e != nil {
		return e
	}
	if e = w.Close(); e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", apiBase+"/wxa/img_sec_check?access_token="+url.QueryEscape(tok), &b)
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, e := c.http.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	var out struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); e != nil {
		return e
	}
	if out.ErrCode != 0 || res.StatusCode != 200 {
		return &APIError{Code: out.ErrCode, Msg: out.ErrMsg}
	}
	return nil
}
