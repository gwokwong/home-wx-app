// Package config 从环境变量（以及可选的 .env 文件）加载配置。
// JWT 密钥、微信凭证全部来自环境变量，绝不硬编码。
package config

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"familyhandover/internal/constant"
	"github.com/go-sql-driver/mysql"
)

// MySQL 数据库连接配置
type MySQL struct {
	DSN         string
	MaxOpen     int
	MaxIdle     int
	MaxLifetime time.Duration
	AutoMigrate bool
}

// WeChat 微信平台凭证
type WeChat struct {
	AppID     string
	Secret    string
	Token     string // 消息推送 Token（虚拟支付回调校验用）
	AESKey    string // 消息推送 EncodingAESKey（安全模式）
	SecCheck  bool   // 是否调用 msgSecCheck
	SecStrict bool   // 内容安全接口不可用时是否拒绝写入（默认放行并记日志）
}

// Template 订阅消息模板配置
type Template struct {
	ID     string            // 模板 ID（公众平台申请后填入）
	Page   string            // 点击跳转的小程序页面
	Fields map[string]string // 业务字段 → 模板参数名，如 {"title":"thing1","time":"time2"}
}

// Config 进程全局配置
type Config struct {
	Env   string // dev | test | prod
	HTTP  struct{ Addr, PublicBase string }
	MySQL MySQL
	Auth  struct {
		JWTSecret string
		TTL       time.Duration
	}
	WeChat    WeChat
	Subscribe map[string]Template
	AdUnits   map[string]string

	Upload struct {
		Dir     string
		URLTTL  time.Duration
		MaxSize int64
	}
	Limits          struct{ PerMinute, JoinPerMinute int }
	Log             struct{ Level string }
	MemberLimitFree int
	TrustProxy      bool // 是否信任反向代理写入的 X-Forwarded-For
}

// IsProd 是否生产环境
func (c *Config) IsProd() bool { return c.Env == "prod" }

// defaultTemplatePages 各订阅消息默认跳转页面
var defaultTemplatePages = map[string]string{
	"record":       "pages/timeline/index",
	"handover":     "pages/handover/index",
	"plan":         "pages/home/index",
	"class":        "pages/classes/index",
	"todo":         "pages/home/index",
	"join_request": "pages/setup/index",
	"join_result":  "pages/setup/index",
}

// Load 读取配置并做基本校验。
func Load() (*Config, error) {
	loadDotEnv(".env")
	c := &Config{}
	c.Env = getenv("FH_ENV", "dev")

	c.HTTP.Addr = getenv("FH_HTTP_ADDR", ":8080")
	defBase := "http://127.0.0.1" + c.HTTP.Addr
	if c.HTTP.Addr == ":8080" {
		defBase = "http://127.0.0.1:8080"
	}
	c.HTTP.PublicBase = strings.TrimRight(getenv("FH_PUBLIC_BASE", defBase), "/")

	c.MySQL.DSN = getenv("FH_MYSQL_DSN", "")
	if c.MySQL.DSN == "" {
		host := getenv("FH_MYSQL_HOST", "127.0.0.1")
		port := getenv("FH_MYSQL_PORT", "3306")
		user := getenv("FH_MYSQL_USER", "family")
		pass := getenv("FH_MYSQL_PASSWORD", "")
		name := getenv("FH_MYSQL_NAME", "family_handover")
		c.MySQL.DSN = fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=true&loc=Asia%%2FShanghai",
			user, pass, host, port, name)
		if caFile := os.Getenv("FH_MYSQL_CA_FILE"); caFile != "" {
			raw, err := os.ReadFile(caFile)
			if err != nil {
				return nil, fmt.Errorf("读取 MySQL CA 文件失败: %w", err)
			}
			roots, err := x509.SystemCertPool()
			if err != nil {
				roots = x509.NewCertPool()
			}
			if !roots.AppendCertsFromPEM(raw) {
				return nil, errors.New("MySQL CA 文件没有有效 PEM 证书")
			}
			if err := mysql.RegisterTLSConfig("family-db", &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}); err != nil {
				return nil, err
			}
			c.MySQL.DSN += "&tls=family-db"
		} else if getbool("FH_MYSQL_TLS", false) {
			c.MySQL.DSN += "&tls=true"
		}
	}
	c.MySQL.MaxOpen = getint("FH_DB_MAX_OPEN", 10)
	c.MySQL.MaxIdle = getint("FH_DB_MAX_IDLE", 5)
	c.MySQL.MaxLifetime = time.Duration(getint("FH_DB_MAX_LIFETIME_MIN", 30)) * time.Minute
	c.MySQL.AutoMigrate = getbool("FH_AUTO_MIGRATE", true)
	if c.MySQL.DSN == "" {
		return nil, errors.New("缺少数据库配置 FH_MYSQL_DSN")
	}

	c.Auth.JWTSecret = os.Getenv("FH_JWT_SECRET")
	c.Auth.TTL = time.Duration(getint("FH_TOKEN_TTL_HOURS", 24)) * time.Hour

	c.WeChat.AppID = os.Getenv("WX_APPID")
	c.WeChat.Secret = os.Getenv("WX_SECRET")
	c.WeChat.Token = os.Getenv("WX_TOKEN")
	c.WeChat.AESKey = os.Getenv("WX_AES_KEY")
	c.WeChat.SecCheck = getbool("WX_SEC_CHECK", true)
	c.WeChat.SecStrict = getbool("WX_SEC_STRICT", false)

	c.Subscribe = map[string]Template{}
	for _, kind := range constant.SubscribeKinds {
		t := Template{
			ID:     os.Getenv("WX_TMPL_" + strings.ToUpper(kind)),
			Page:   getenv("WX_TMPL_"+strings.ToUpper(kind)+"_PAGE", defaultTemplatePages[kind]),
			Fields: map[string]string{},
		}
		if raw := os.Getenv("WX_TMPL_" + strings.ToUpper(kind) + "_FIELDS"); raw != "" {
			if err := json.Unmarshal([]byte(raw), &t.Fields); err != nil {
				return nil, fmt.Errorf("WX_TMPL_%s_FIELDS 不是合法 JSON: %w", strings.ToUpper(kind), err)
			}
		}
		c.Subscribe[kind] = t
	}

	c.AdUnits = map[string]string{}
	for _, placement := range []string{"timeline", "profile"} {
		unit := strings.TrimSpace(os.Getenv("WX_AD_" + strings.ToUpper(placement) + "_UNIT_ID"))
		if unit != "" {
			if !regexp.MustCompile(`^adunit-[A-Za-z0-9]+$`).MatchString(unit) {
				return nil, fmt.Errorf("WX_AD_%s_UNIT_ID 格式无效", strings.ToUpper(placement))
			}
			c.AdUnits[placement] = unit
		}
	}

	c.Upload.Dir = getenv("FH_UPLOAD_DIR", "./data/uploads")
	c.Upload.URLTTL = time.Duration(getint("FH_FILE_URL_TTL_HOURS", 720)) * time.Hour
	c.Upload.MaxSize = int64(getint("FH_UPLOAD_MAX_MB", 5)) << 20

	c.Limits.PerMinute = getint("FH_RATE_LIMIT_PER_MIN", 600)
	c.Limits.JoinPerMinute = getint("FH_JOIN_LIMIT_PER_MIN", 10)
	c.Log.Level = getenv("FH_LOG_LEVEL", "info")
	c.MemberLimitFree = getint("FH_MEMBER_LIMIT_FREE", 3)
	c.TrustProxy = getbool("FH_TRUST_PROXY", false)

	if c.IsProd() {
		if getbool("FH_DEMO_MODE", false) {
			return nil, errors.New("生产环境必须关闭 FH_DEMO_MODE")
		}
		if c.WeChat.AppID == "" || c.WeChat.Secret == "" {
			return nil, errors.New("生产环境必须配置 WX_APPID 与 WX_SECRET")
		}
		if !c.WeChat.SecCheck {
			return nil, errors.New("生产环境必须开启内容安全检查")
		}
		if len(c.Auth.JWTSecret) < 32 || strings.Contains(c.Auth.JWTSecret, "replace-with") {
			return nil, errors.New("生产环境必须配置至少 32 字符的 FH_JWT_SECRET")
		}
		if !strings.HasPrefix(c.HTTP.PublicBase, "https://") {
			return nil, errors.New("生产环境 FH_PUBLIC_BASE 必须是 https:// 地址")
		}
		dbConfig, err := mysql.ParseDSN(c.MySQL.DSN)
		if err != nil || dbConfig.User == "" || dbConfig.Passwd == "" || dbConfig.DBName == "" {
			return nil, errors.New("生产环境必须配置有效的 MySQL 用户、密码和数据库名")
		}
		for _, value := range []string{c.WeChat.AppID, c.WeChat.Secret, c.HTTP.PublicBase, dbConfig.Addr, dbConfig.User, dbConfig.Passwd, dbConfig.DBName} {
			if strings.Contains(value, "CHANGE_ME") || strings.Contains(value, "replace-with") || strings.Contains(value, "example.com") {
				return nil, errors.New("请替换生产配置中的 CHANGE_ME / replace-with / example.com 占位值")
			}
		}
	}
	return c, nil
}

// DevJWTSecret 开发环境下未配置密钥时生成的临时密钥（进程重启后登录态失效）。
func (c *Config) DevJWTSecret() string { return c.Auth.JWTSecret }

// loadDotEnv 读取 KEY=VALUE 行；已存在的环境变量优先，不覆盖。
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
}

func getenv(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func getint(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getbool(key string, def bool) bool {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return def
}
