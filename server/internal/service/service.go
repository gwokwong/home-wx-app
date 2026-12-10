// Package service 承载业务规则：权限校验、聚合、幂等写入、通知与导出。
//
// 约定：
//   - handler 只做参数解析与响应写出；成员角色、数据归属一律在 service 内校验。
//   - 所有写操作经由 store.Idem 在事务内执行：先占用 requestId，业务失败整体回滚。
//   - 查询始终带 family_id 条件，不做全表扫描式接口。
package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/config"
	"familyhandover/internal/constant"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
	"familyhandover/internal/wechat"
)

var (
	requestIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	recordIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,36}$`)
	fileNameRe  = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}\.(jpg|png|webp)$`)
	devCodeRe   = regexp.MustCompile(`^dev:([A-Za-z0-9_-]{1,32})$`)
)

// Service 业务服务。
type Service struct {
	cfg  *config.Config
	db   *sql.DB
	wx   *wechat.Client
	idem *store.Idem
	log  *slog.Logger
}

// New 创建业务服务。
func New(cfg *config.Config, db *sql.DB, wx *wechat.Client, idem *store.Idem, log *slog.Logger) *Service {
	return &Service{cfg: cfg, db: db, wx: wx, idem: idem, log: log}
}

// IdemKey 校验 requestId 并构造幂等键。所有写请求都必须带 requestId（UUID v4）。
func (s *Service) IdemKey(requestID, familyID, actor, action string) (store.IdemKey, error) {
	requestID = strings.TrimSpace(requestID)
	if !requestIDRe.MatchString(requestID) {
		return store.IdemKey{}, apperr.Invalid("缺少或非法的 requestId")
	}
	scoped := sha256.Sum256([]byte(actor + ":" + requestID))
	return store.IdemKey{RequestID: hex.EncodeToString(scoped[:]), FamilyID: familyID, Actor: actor, Action: action}, nil
}

type txFunc func(tx *sql.Tx) (store.Audit, any, error)

// run 执行一次幂等写操作；重复请求且缓存已失效时返回通用成功响应。
func (s *Service) run(ctx context.Context, key store.IdemKey, fn txFunc) (any, error) {
	if key.FamilyID != "" && key.Action != "family.restore" && key.Action != "family.purge" {
		if _, err := s.requireMember(ctx, s.db, key.FamilyID, key.Actor); err != nil {
			return nil, err
		}
	}
	res, dup, err := s.idem.Run(ctx, key, fn)
	if err != nil {
		return nil, err
	}
	if dup && res == nil {
		return &model.Ack{OK: true, Duplicate: true}, nil
	}
	return res, nil
}

// ---------- 权限 ----------

// canWrite 是否为可写角色（管理员 / 记录者）。
func canWrite(role string) bool {
	return role == constant.RoleAdmin || role == constant.RoleRecorder
}

// requireMember 校验调用者是家庭的有效成员；roles 非空时角色必须命中。
func (s *Service) requireMember(ctx context.Context, q store.DBTX, familyID, openid string, roles ...string) (*model.Member, error) {
	if openid == "" {
		return nil, apperr.Unauthorized("请先登录")
	}
	if familyID == "" {
		return nil, apperr.Invalid("缺少 familyId")
	}
	if _, err := requireFamilyActive(ctx, q, familyID); err != nil {
		return nil, err
	}
	m, err := repository.GetMember(ctx, q, familyID, openid)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.Forbidden("你不是该家庭成员")
	}
	if err != nil {
		return nil, apperr.Wrap(err, "查询成员失败")
	}
	if m.Status != constant.MemberActive {
		return nil, apperr.Forbidden("成员资格尚未生效")
	}
	if len(roles) > 0 && !slices.Contains(roles, m.Role) {
		return nil, apperr.Forbidden("当前角色没有该操作权限")
	}
	return m, nil
}

// requireFamilyActive 家庭必须存在且处于有效状态。
func requireFamilyActive(ctx context.Context, q store.DBTX, familyID string) (*model.Family, error) {
	f, err := repository.GetFamily(ctx, q, familyID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("家庭不存在")
	}
	if err != nil {
		return nil, apperr.Wrap(err, "查询家庭失败")
	}
	if f.Status != constant.FamilyActive {
		return nil, apperr.Forbidden("该家庭已解散")
	}
	return f, nil
}

// requireBaby 宝宝必须属于该家庭且不在回收站。
func requireBaby(ctx context.Context, q store.DBTX, familyID, babyID string) (*model.Baby, error) {
	if babyID == "" {
		return nil, apperr.Invalid("缺少 babyId")
	}
	b, err := repository.GetBabyByID(ctx, q, babyID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("宝宝不存在")
	}
	if err != nil {
		return nil, apperr.Wrap(err, "查询宝宝失败")
	}
	if b.FamilyID != familyID || b.IsDeleted {
		return nil, apperr.NotFound("宝宝不存在")
	}
	return b, nil
}

// requireActiveMember openid 必须是该家庭的有效成员（用于校验责任人）。
func (s *Service) requireActiveMember(ctx context.Context, q store.DBTX, familyID, openid string) error {
	if openid == "" {
		return nil
	}
	m, err := repository.GetMember(ctx, q, familyID, openid)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && m.Status != constant.MemberActive) {
		return apperr.Invalid("指定的成员不在本家庭中")
	}
	if err != nil {
		return apperr.Wrap(err, "查询成员失败")
	}
	return nil
}

// ---------- 成员称呼 ----------

type nameMap map[string]string

// of 取称呼；未填写时显示为「家人·xxxx」。
func (n nameMap) of(openid string) string {
	if openid == "" {
		return ""
	}
	if v := n[openid]; v != "" {
		return v
	}
	return defaultNickname(openid)
}

func defaultNickname(openid string) string { return "家人·" + clock.ShortID(openid) }

// memberNames 读取家庭有效成员的称呼表。
func memberNames(ctx context.Context, q store.DBTX, familyID string) (nameMap, error) {
	m, err := repository.MemberNames(ctx, q, familyID)
	return nameMap(m), err
}

// adminOpenids 家庭有效管理员的 openid 列表（逾期待办的通知对象）。
func adminOpenids(ctx context.Context, q store.DBTX, familyID string) ([]string, error) {
	list, err := repository.ListMembers(ctx, q, familyID, constant.MemberActive)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, m := range list {
		if m.Role == constant.RoleAdmin {
			out = append(out, m.Openid)
		}
	}
	return out, nil
}

// ---------- 文本 ----------

// cleanText 去掉控制字符、把换行与制表符压成空格并裁剪首尾。
func cleanText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// checkText 清洗并校验必填文本长度（按字符计）。
func checkText(s, name string, min, max int) (string, error) {
	s = cleanText(s)
	if n := utf8.RuneCountInString(s); n < min || n > max {
		return "", apperr.Invalid("%s需为 %d–%d 个字符", name, min, max)
	}
	return s, nil
}

// optText 清洗并校验选填文本长度。
func optText(s, name string, max int) (string, error) {
	s = cleanText(s)
	if utf8.RuneCountInString(s) > max {
		return "", apperr.Invalid("%s不能超过 %d 个字符", name, max)
	}
	return s, nil
}

// secCheck 内容安全：用户填写的文本在入库前经过 msgSecCheck。
// 接口不可用时默认放行并记录日志；WX_SEC_STRICT=true 时改为拒绝写入。
func (s *Service) secCheck(ctx context.Context, openid string, texts ...string) error {
	if !s.cfg.WeChat.SecCheck || !s.wx.Enabled() {
		if s.cfg.IsProd() {
			return apperr.Unavailable("内容检查未配置")
		}
		return nil
	}
	parts := make([]string, 0, len(texts))
	for _, t := range texts {
		if t = strings.TrimSpace(t); t != "" {
			parts = append(parts, t)
		}
	}
	content := strings.Join(parts, "\n")
	if content == "" {
		return nil
	}
	if utf8.RuneCountInString(content) > 800 {
		runes := []rune(content)
		for start := 0; start < len(runes); start += 800 {
			end := min(start+800, len(runes))
			if err := s.secCheck(ctx, openid, string(runes[start:end])); err != nil {
				return err
			}
		}
		return nil
	}
	pass, err := s.wx.MsgSecCheck(ctx, openid, content)
	if err != nil {
		s.log.Warn("msgSecCheck unavailable", "err", err.Error())
		if s.cfg.WeChat.SecStrict || s.cfg.IsProd() {
			return apperr.Unavailable("内容安全检查暂不可用，请稍后重试")
		}
		return nil
	}
	if !pass {
		return apperr.Sec("内容包含敏感信息，请修改后重试")
	}
	return nil
}

// ---------- 家庭内文件（头像、作品图） ----------

// signFile 把家庭内文件路径签名成带过期时间的 URL；路径为空时返回空串。
func (s *Service) signFile(familyID, path string) string {
	if path == "" {
		return ""
	}
	exp := time.Now().Add(10 * time.Minute).UnixMilli()
	return s.cfg.HTTP.PublicBase + path + "?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + s.fileSig(path, exp)
}

func (s *Service) fileSig(path string, exp int64) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.Auth.JWTSecret))
	_, _ = fmt.Fprintf(mac, "GET\n%s\n%d", path, exp)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyFileSig 校验文件 URL 的签名与有效期。
func (s *Service) VerifyFileSig(path string, exp int64, sig string) bool {
	if path == "" || sig == "" || exp < clock.NowMS() {
		return false
	}
	got, err1 := hex.DecodeString(sig)
	want, err2 := hex.DecodeString(s.fileSig(path, exp))
	if err1 != nil || err2 != nil || len(got) == 0 {
		return false
	}
	return hmac.Equal(got, want)
}

// normalizeFile 校验并归一化家庭内文件路径：只接受 /files/<familyId>/<name>（或其完整 URL 形式）。
func normalizeFile(familyID, in string) (string, error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return "", nil
	}
	p := in
	if strings.Contains(in, "://") {
		u, err := url.Parse(in)
		if err != nil {
			return "", apperr.Invalid("文件地址无效")
		}
		p = u.Path
	}
	prefix := "/files/" + familyID + "/"
	if !strings.HasPrefix(p, prefix) || !fileNameRe.MatchString(strings.TrimPrefix(p, prefix)) {
		return "", apperr.Invalid("文件不属于本家庭存储目录")
	}
	return p, nil
}

// decorateBaby 把头像路径换成签名 URL，并补算月龄。
func (s *Service) decorateBaby(b *model.Baby) {
	b.AgeMonths = ageMonths(b.Birthday)
	b.AvatarURL = s.signFile(b.FamilyID, b.AvatarURL)
}

// ageMonths 由生日计算整月龄；生日非法时返回 0。
func ageMonths(birthday string) int {
	b, err := clock.ParseDate(birthday)
	if err != nil {
		return 0
	}
	now := clock.Now()
	months := (now.Year()-b.Year())*12 + int(now.Month()) - int(b.Month())
	if now.Day() < b.Day() {
		months--
	}
	return max(months, 0)
}
