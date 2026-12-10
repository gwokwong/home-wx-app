package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/config"
	"familyhandover/internal/constant"
	"familyhandover/internal/jwt"
	"familyhandover/internal/model"
	"familyhandover/internal/render"
	"familyhandover/internal/service"
	"familyhandover/internal/store"
	"familyhandover/web"
)

type Server struct {
	svc   *service.Service
	cfg   *config.Config
	db    *sql.DB
	log   *slog.Logger
	mux   *http.ServeMux
	mu    sync.Mutex
	rates map[string]*counter
}
type counter struct {
	minute int64
	n      int
}
type request struct {
	ctx                            context.Context
	r                              *http.Request
	w                              http.ResponseWriter
	actor, family, baby, requestID string
	body                           []byte
	key                            store.IdemKey
}
type endpoint func(*request) (any, error)

func New(svc *service.Service, cfg *config.Config, db *sql.DB, log *slog.Logger) *Server {
	s := &Server{svc: svc, cfg: cfg, db: db, log: log, mux: http.NewServeMux(), rates: map[string]*counter{}}
	s.routes()
	return s
}
func (s *Server) Demo() bool {
	return !s.cfg.IsProd() && s.cfg.WeChat.AppID == "" && os.Getenv("FH_DEMO_MODE") == "true"
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "same-origin")
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Cache-Control", "no-store")
		if !s.allow(r) {
			render.Fail(w, apperr.Limit("操作频繁，请稍后重试"), s.log)
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}
func (s *Server) allow(r *http.Request) bool {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if s.cfg.TrustProxy {
		if forwarded := net.ParseIP(r.Header.Get("X-Real-IP")); forwarded != nil {
			ip = forwarded.String()
		}
	}
	sensitive := strings.Contains(r.URL.Path, "/auth/") || strings.Contains(r.URL.Path, "/join") || strings.Contains(r.URL.Path, "/preview")
	key := fmt.Sprint(ip, sensitive)
	limit := s.cfg.Limits.PerMinute
	if sensitive {
		limit = s.cfg.Limits.JoinPerMinute
	}
	now := time.Now().Unix() / 60
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.rates {
		if v.minute < now-1 {
			delete(s.rates, k)
		}
	}
	b := s.rates[key]
	if b == nil || b.minute != now {
		b = &counter{minute: now}
		s.rates[key] = b
	}
	b.n++
	return b.n <= limit
}
func (s *Server) route(pattern string, auth, write bool, fn endpoint) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				e, ok := p.(error)
				if !ok {
					e = fmt.Errorf("handler panic: %v", p)
				}
				render.Fail(w, e, s.log)
			}
		}()
		c := &request{ctx: r.Context(), r: r, w: w, body: []byte(`{}`)}
		if auth {
			claims, e := jwt.Parse(s.cfg.Auth.JWTSecret, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), time.Now())
			if e != nil {
				render.Fail(w, apperr.Unauthorized("请先登录"), s.log)
				return
			}
			c.actor = claims.OpenID
		}
		if r.Body != nil && r.Method != "GET" {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			b, e := io.ReadAll(r.Body)
			if e != nil {
				render.Fail(w, apperr.Invalid("请求过大"), s.log)
				return
			}
			if len(b) > 0 {
				c.body = b
			}
		}
		common := bind[struct {
			FamilyID  string `json:"familyId"`
			BabyID    string `json:"babyId"`
			RequestID string `json:"requestId"`
		}](c)
		c.family = common.FamilyID
		if c.family == "" {
			c.family = q(c, "familyId")
		}
		c.baby = common.BabyID
		if c.baby == "" {
			c.baby = q(c, "babyId")
		}
		c.requestID = common.RequestID
		if c.requestID == "" {
			c.requestID = r.Header.Get("X-Request-ID")
		}
		if write {
			var e error
			c.key, e = s.svc.IdemKey(c.requestID, c.family, c.actor, pattern)
			if e != nil {
				render.Fail(w, e, s.log)
				return
			}
			hash := sha256.Sum256(append([]byte(r.Method+" "+r.URL.RequestURI()+"\n"), c.body...))
			c.key.Fingerprint = hex.EncodeToString(hash[:])
		}
		out, e := fn(c)
		if e != nil {
			render.Fail(w, e, s.log)
			return
		}
		render.OK(w, out)
	})
}
func bind[T any](c *request) T {
	var v T
	if json.Unmarshal(c.body, &v) != nil {
		panic(apperr.Invalid("请求内容格式无效"))
	}
	return v
}
func q(c *request, k string) string { return c.r.URL.Query().Get(k) }
func id(c *request) string          { return c.r.PathValue("id") }
func date(c *request) string {
	d := q(c, "date")
	if d == "" {
		d = clock.Today()
	}
	return d
}
func num(c *request, k string, def int) int {
	n, e := strconv.Atoi(q(c, k))
	if e != nil || n <= 0 {
		return def
	}
	return n
}
func list[T any](v []T, e error) (any, error) {
	if v == nil {
		v = []T{}
	}
	return map[string]any{"items": v}, e
}
func ack(e error) (any, error) { return &model.Ack{OK: true}, e }
func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if e := s.db.PingContext(r.Context()); e != nil {
			http.Error(w, "database unavailable", 503)
			return
		}
		render.JSON(w, 200, map[string]string{"status": "ok"})
	})
	s.route("GET /api/config", false, false, func(c *request) (any, error) {
		return map[string]any{"demo": s.Demo(), "monetization": "wechat_ads", "adUnits": s.cfg.AdUnits, "subscribeTemplates": s.svc.Templates(), "timezone": "Asia/Shanghai"}, nil
	})
	s.route("POST /api/auth/login", false, false, func(c *request) (any, error) {
		p := bind[struct{ Code, Nickname string }](c)
		return s.svc.Login(c.ctx, p.Code, p.Nickname)
	})
	s.route("POST /api/auth/web-code", true, false, func(c *request) (any, error) {
		v, e := s.svc.WebCode(c.ctx, c.actor)
		return map[string]any{"code": v, "expiresIn": 300}, e
	})
	s.route("POST /api/auth/web-exchange", false, false, func(c *request) (any, error) {
		p := bind[struct{ Code string }](c)
		return s.svc.ExchangeCode(c.ctx, p.Code)
	})
	s.route("GET /api/me", true, false, func(c *request) (any, error) {
		a, p, e := s.svc.MyFamilies(c.ctx, c.actor)
		return map[string]any{"families": a, "pending": p, "openid": c.actor}, e
	})
	s.route("GET /api/bootstrap", true, false, func(c *request) (any, error) { return s.svc.Bootstrap(c.ctx, c.actor, c.family) })
	s.route("POST /api/families", true, true, func(c *request) (any, error) {
		p := bind[model.FamilyInput](c)
		if p.Baby != nil && !bind[struct{ Consent bool }](c).Consent {
			return nil, apperr.Invalid("请确认宝宝信息授权")
		}
		return s.svc.CreateFamily(c.ctx, c.actor, c.key, p)
	})
	s.route("PUT /api/families/{id}", true, true, func(c *request) (any, error) {
		return s.svc.UpdateFamily(c.ctx, c.actor, c.key, id(c), bind[struct{ Name string }](c).Name)
	})
	s.route("POST /api/families/{id}/invite", true, true, func(c *request) (any, error) {
		return s.svc.CreateInvite(c.ctx, c.actor, c.key, id(c), bind[struct{ Role string }](c).Role)
	})
	s.route("GET /api/invites/preview", true, false, func(c *request) (any, error) { return s.svc.PreviewInvite(c.ctx, c.actor, q(c, "code")) })
	s.mux.HandleFunc("GET /api/invites/qrcode", s.inviteQRCode)
	s.route("GET /api/families/join-status", true, false, func(c *request) (any, error) {
		status, err := s.svc.JoinStatus(c.ctx, c.actor, c.family)
		return map[string]string{"status": status}, err
	})
	s.route("POST /api/families/join", true, true, func(c *request) (any, error) {
		p := bind[struct{ Code, Nickname string }](c)
		c.key.FamilyID = ""
		return s.svc.Join(c.ctx, c.actor, c.key, c.family, p.Code, p.Nickname)
	})
	s.route("POST /api/members/{id}/approve", true, true, func(c *request) (any, error) {
		p := bind[struct {
			Approve bool
			Role    string
		}](c)
		return s.svc.Approve(c.ctx, c.actor, c.key, c.family, id(c), p.Approve, p.Role)
	})
	s.route("PUT /api/members/{id}/role", true, true, func(c *request) (any, error) {
		p := bind[struct {
			Role   string
			Remove bool
		}](c)
		return s.svc.ChangeMemberRole(c.ctx, c.actor, c.key, id(c), p.Role, p.Remove)
	})
	s.route("POST /api/families/{id}/transfer", true, true, func(c *request) (any, error) {
		p := bind[struct {
			MemberID string `json:"memberId"`
		}](c)
		return s.svc.Transfer(c.ctx, c.actor, c.key, id(c), p.MemberID)
	})
	s.route("POST /api/families/{id}/leave", true, true, func(c *request) (any, error) { return s.svc.Leave(c.ctx, c.actor, c.key, id(c)) })
	s.route("DELETE /api/families/{id}", true, true, func(c *request) (any, error) { return s.svc.Dissolve(c.ctx, c.actor, c.key, id(c)) })
	s.route("POST /api/families/{id}/restore", true, true, func(c *request) (any, error) { c.key.FamilyID = ""; return s.svc.Restore(c.ctx, c.actor, c.key, id(c)) })
	s.route("POST /api/families/{id}/purge", true, true, func(c *request) (any, error) {
		c.key.FamilyID = ""
		return s.svc.PurgeFamily(c.ctx, c.actor, c.key, id(c))
	})
	s.route("GET /api/op-logs", true, false, func(c *request) (any, error) { return list(s.svc.FamilyLogs(c.ctx, c.actor, c.family, 0, 100)) })
	s.route("POST /api/babies", true, true, func(c *request) (any, error) {
		p := bind[struct{ Consent bool }](c)
		if !p.Consent {
			return nil, apperr.Invalid("请确认宝宝信息授权")
		}
		return s.svc.CreateBaby(c.ctx, c.actor, c.key, c.family, bind[model.BabyInput](c))
	})
	s.route("PUT /api/babies/{id}", true, true, func(c *request) (any, error) {
		return s.svc.UpdateBaby(c.ctx, c.actor, c.key, c.family, id(c), bind[model.BabyInput](c))
	})
	s.route("DELETE /api/babies/{id}", true, true, func(c *request) (any, error) { return s.svc.DeleteBaby(c.ctx, c.actor, c.key, c.family, id(c)) })
	s.route("POST /api/babies/{id}/restore", true, true, func(c *request) (any, error) { return s.svc.RestoreBaby(c.ctx, c.actor, c.key, c.family, id(c)) })
	s.route("PUT /api/me/nickname", true, false, func(c *request) (any, error) {
		return ack(s.svc.SetNickname(c.ctx, c.actor, c.family, bind[struct{ Nickname string }](c).Nickname))
	})
	s.route("POST /api/records/batch", true, true, func(c *request) (any, error) {
		p := bind[struct{ Records []model.Record }](c)
		return s.svc.RecordsBatch(c.ctx, c.actor, c.family, c.baby, p.Records, c.key)
	})
	s.route("PUT /api/records/{id}", true, true, func(c *request) (any, error) {
		return s.svc.UpdateRecord(c.ctx, c.actor, c.key, c.family, id(c), bind[service.RecordUpdate](c))
	})
	s.route("GET /api/records/pull", true, false, func(c *request) (any, error) {
		return s.svc.PullRecords(c.ctx, c.actor, c.family, q(c, "cursor"), 0, num(c, "limit", 100))
	})
	s.route("GET /api/records", true, false, func(c *request) (any, error) {
		return list(s.svc.Records(c.ctx, c.actor, c.family, c.baby, date(c), num(c, "page", 1), num(c, "limit", 30)))
	})
	s.route("GET /api/records/{id}/revisions", true, false, func(c *request) (any, error) { return list(s.svc.RecordRevisions(c.ctx, c.actor, c.family, id(c))) })
	s.route("GET /api/summary", true, false, func(c *request) (any, error) { return s.svc.DaySummary(c.ctx, c.actor, c.family, c.baby, date(c)) })
	s.route("GET /api/care-plans", true, false, func(c *request) (any, error) { return list(s.svc.ListPlans(c.ctx, c.actor, c.family, c.baby)) })
	s.route("POST /api/care-plans", true, true, func(c *request) (any, error) {
		return s.svc.CreatePlan(c.ctx, c.actor, c.key, c.family, bind[service.PlanInput](c))
	})
	s.route("PUT /api/care-plans/{id}", true, true, func(c *request) (any, error) {
		return s.svc.UpdatePlan(c.ctx, c.actor, c.key, c.family, id(c), bind[service.PlanInput](c))
	})
	s.route("DELETE /api/care-plans/{id}", true, true, func(c *request) (any, error) { return s.svc.DeletePlan(c.ctx, c.actor, c.key, c.family, id(c)) })
	s.route("GET /api/care-plan-logs/today", true, false, func(c *request) (any, error) { return s.svc.DayLogs(c.ctx, c.actor, c.family, c.baby, date(c)) })
	for _, action := range []string{"complete", "skip", "reopen"} {
		a := action
		s.route("POST /api/care-plan-logs/{id}/"+a, true, true, func(c *request) (any, error) {
			note := bind[struct{ Note string }](c).Note
			switch a {
			case "complete":
				return s.svc.CompleteLog(c.ctx, c.actor, c.key, c.family, id(c), note)
			case "skip":
				return s.svc.SkipLog(c.ctx, c.actor, c.key, c.family, id(c), note)
			default:
				return s.svc.ReopenLog(c.ctx, c.actor, c.key, c.family, id(c))
			}
		})
	}
	s.route("GET /api/interest-classes", true, false, func(c *request) (any, error) { return list(s.svc.ListClasses(c.ctx, c.actor, c.family, c.baby)) })
	s.route("POST /api/interest-classes", true, true, func(c *request) (any, error) {
		return s.svc.CreateClass(c.ctx, c.actor, c.key, c.family, bind[service.ClassInput](c))
	})
	s.route("PUT /api/interest-classes/{id}", true, true, func(c *request) (any, error) {
		return s.svc.UpdateClass(c.ctx, c.actor, c.key, c.family, id(c), bind[service.ClassInput](c))
	})
	s.route("DELETE /api/interest-classes/{id}", true, true, func(c *request) (any, error) { return s.svc.DeleteClass(c.ctx, c.actor, c.key, c.family, id(c)) })
	s.route("GET /api/class-sessions/today", true, false, func(c *request) (any, error) { return s.svc.DaySessions(c.ctx, c.actor, c.family, c.baby, date(c)) })
	s.route("GET /api/class-sessions", true, false, func(c *request) (any, error) {
		return list(s.svc.ListSessions(c.ctx, c.actor, c.family, c.baby, q(c, "classId"), q(c, "from"), q(c, "to"), 100))
	})
	s.route("POST /api/class-sessions/{id}/pickup", true, true, func(c *request) (any, error) {
		p := bind[struct {
			Type   string
			Cancel bool
		}](c)
		return s.svc.Pickup(c.ctx, c.actor, c.key, c.family, id(c), p.Type, p.Cancel)
	})
	s.route("POST /api/class-sessions/{id}/record", true, true, func(c *request) (any, error) {
		p := bind[struct {
			Status, Note string
			Images       []string `json:"workImageUrls"`
		}](c)
		return s.svc.RecordSession(c.ctx, c.actor, c.key, c.family, id(c), p.Status, p.Note, p.Images)
	})
	s.route("GET /api/handovers", true, false, func(c *request) (any, error) { return list(s.svc.ListHandovers(c.ctx, c.actor, c.family, c.baby, 30)) })
	s.route("GET /api/handovers/{id}", true, false, func(c *request) (any, error) { return s.svc.GetHandover(c.ctx, c.actor, c.family, id(c)) })
	s.route("POST /api/handovers/generate", true, true, func(c *request) (any, error) {
		return s.svc.GenerateHandover(c.ctx, c.actor, c.family, c.baby, bind[service.HandoverInput](c), c.key)
	})
	s.route("GET /api/todos", true, false, func(c *request) (any, error) {
		return list(s.svc.ListTodos(c.ctx, c.actor, c.family, c.baby, q(c, "openOnly") == "true", 100))
	})
	s.route("POST /api/todos/assign", true, true, func(c *request) (any, error) {
		return s.svc.AssignTodo(c.ctx, c.actor, c.key, c.family, bind[service.TodoInput](c))
	})
	s.route("POST /api/todos/{id}/claim", true, true, func(c *request) (any, error) { return s.svc.StartTodo(c.ctx, c.actor, c.key, c.family, id(c)) })
	s.route("POST /api/todos/{id}/complete", true, true, func(c *request) (any, error) { return s.svc.CompleteTodo(c.ctx, c.actor, c.key, c.family, id(c)) })
	s.route("POST /api/subscribe/grant", true, true, func(c *request) (any, error) {
		p := bind[struct {
			TmplID string `json:"tmplId"`
			Result string
		}](c)
		return s.svc.Grant(c.ctx, c.actor, c.key, p.TmplID, p.Result)
	})
	s.route("GET /api/subscribe", true, false, func(c *request) (any, error) { return list(s.svc.Quotas(c.ctx, c.actor)) })
	s.route("POST /api/export/build", true, false, func(c *request) (any, error) {
		return s.svc.Export(c.ctx, c.actor, c.family, c.baby, bind[struct{ Type string }](c).Type)
	})
	s.route("GET /api/report/weekly", true, false, func(c *request) (any, error) { return s.svc.Weekly(c.ctx, c.actor, c.family, c.baby) })
	s.route("GET /api/privacy/trash", true, false, func(c *request) (any, error) { return s.svc.Trash(c.ctx, c.actor) })
	s.route("GET /api/privacy/receipts", true, false, func(c *request) (any, error) { return list(s.svc.ListReceipts(c.ctx, c.actor)) })
	s.route("POST /api/events", true, false, func(c *request) (any, error) {
		p := bind[struct {
			Event  string
			Params json.RawMessage
		}](c)
		if !constant.EventNames[p.Event] {
			return nil, apperr.Invalid("事件名无效")
		}
		return ack(s.svc.Track(c.ctx, c.actor, c.family, p.Event, p.Params))
	})
	s.route("POST /api/demo/setup", true, true, func(c *request) (any, error) {
		if !s.Demo() {
			return nil, apperr.NotFound("接口不存在")
		}
		c.key.FamilyID = ""
		return s.svc.SeedDemo(c.ctx, c.actor, c.key)
	})
	s.mux.HandleFunc("POST /api/uploads", s.upload)
	s.mux.HandleFunc("GET /files/{family}/{name}", s.file)
	s.mux.Handle("/", http.FileServer(http.FS(web.Files())))
}
