package service

import (
	"context"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/constant"
	"familyhandover/internal/jwt"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
)

// Login 用 wx.login 的 code 换取登录态：code2Session → openid，签发 24h JWT。session_key 只存服务端。
func (s *Service) Login(ctx context.Context, code, nickname string) (*model.LoginResult, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, apperr.Unauthorized("缺少登录凭证")
	}
	var openid, sessionKey string
	if s.wx.Enabled() {
		var err error
		openid, sessionKey, err = s.wx.Code2Session(ctx, code)
		if err != nil {
			s.log.Warn("code2session failed", "err", err.Error())
			return nil, apperr.Unauthorized("微信登录失败，请重新进入小程序")
		}
	} else {
		if s.cfg.IsProd() || os.Getenv("FH_DEMO_MODE") != "true" {
			return nil, apperr.Unauthorized("微信登录未配置")
		}
		// 开发模式：未配置微信凭证时接受 dev:<标识> 形式的假 code，便于本地联调与自动化测试。生产环境必须配置 WX_APPID/WX_SECRET。
		m := devCodeRe.FindStringSubmatch(code)
		if m == nil {
			return nil, apperr.Unauthorized("登录凭证无效")
		}
		openid = "dev_" + m[1]
	}
	nickname = cleanText(nickname)
	if utf8.RuneCountInString(nickname) > 32 {
		nickname = ""
	}
	now := clock.NowMS()
	if err := repository.UpsertUser(ctx, s.db, openid, sessionKey, nickname, now); err != nil {
		return nil, apperr.Wrap(err, "写入用户失败")
	}
	user, err := repository.GetUser(ctx, s.db, openid)
	if err != nil {
		return nil, apperr.Wrap(err, "读取用户失败")
	}
	if user.Nickname == "" {
		user.Nickname = defaultNickname(openid)
	}
	fams, err := repository.ListFamiliesByOpenid(ctx, s.db, openid)
	if err != nil {
		return nil, apperr.Wrap(err, "查询家庭失败")
	}
	res := &model.LoginResult{Me: *user, Families: []model.Family{}, Pending: []model.Family{}}
	for _, f := range fams {
		switch f.MemberStatus {
		case constant.MemberActive:
			res.Families = append(res.Families, f)
		case constant.MemberPending:
			res.Pending = append(res.Pending, f)
		}
	}
	res.HasFamily = len(res.Families) > 0
	token, exp, err := jwt.Sign(s.cfg.Auth.JWTSecret, openid, time.Now(), s.cfg.Auth.TTL)
	if err != nil {
		return nil, apperr.Wrap(err, "签发登录态失败")
	}
	res.Token, res.ExpiresAt = token, exp
	return res, nil
}

// RefreshToken 为仍然有效的登录态续签一个新的 24h token。
func (s *Service) RefreshToken(openid string) (string, int64, error) {
	token, exp, err := jwt.Sign(s.cfg.Auth.JWTSecret, openid, time.Now(), s.cfg.Auth.TTL)
	if err != nil {
		return "", 0, apperr.Wrap(err, "签发登录态失败")
	}
	return token, exp, nil
}

// SetNickname 更新称呼：有家庭时更新成员表，同时作为该用户的默认称呼。
func (s *Service) SetNickname(ctx context.Context, openid, familyID, nickname string) error {
	nick, err := checkText(nickname, "称呼", 1, 32)
	if err != nil {
		return err
	}
	if familyID != "" {
		if _, err := s.requireMember(ctx, s.db, familyID, openid); err != nil {
			return err
		}
		if err := repository.UpdateMemberNickname(ctx, s.db, familyID, openid, nick); err != nil {
			return apperr.Wrap(err, "更新称呼失败")
		}
	}
	if err := repository.UpdateUserNickname(ctx, s.db, openid, nick); err != nil {
		return apperr.Wrap(err, "更新称呼失败")
	}
	return nil
}
