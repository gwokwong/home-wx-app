package service

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
	"familyhandover/internal/wechat"
)

func formatClock(ms int64) string { return time.UnixMilli(ms).In(clock.Loc).Format("2006-01-02 15:04") }
func (s *Service) notify(ctx context.Context, kind string, people []string, fields map[string]string, page string) {
	t := s.cfg.Subscribe[kind]
	if !s.wx.Enabled() || t.ID == "" || len(t.Fields) == 0 {
		return
	}
	for _, person := range people {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			s.log.Error("notification transaction", "error", err)
			continue
		}
		ok, err := repository.ConsumeQuota(ctx, tx, person, t.ID, clock.NowMS())
		if err != nil || !ok {
			tx.Rollback()
			continue
		}
		if err = tx.Commit(); err != nil {
			s.log.Error("notification quota commit", "error", err)
			continue
		}
		data := map[string]any{}
		for source, key := range t.Fields {
			v := fields[source]
			if v == "" {
				v = "家庭日程更新"
			}
			data[key] = map[string]string{"value": v}
		}
		if t.Page != "" {
			base, query, hasQuery := strings.Cut(page, "?")
			page = t.Page
			if hasQuery && page == base {
				page += "?" + query
			}
		}
		err = s.wx.SubscribeSend(ctx, person, t.ID, page, data)
		if errors.Is(err, wechat.ErrRefused) {
			if e := repository.SetQuota(ctx, s.db, person, t.ID, 0, clock.NowMS()); e != nil {
				s.log.Error("quota clear", "error", e)
			}
		} else if err != nil {
			s.log.Warn("notification delivery uncertain; not retried", "error", err)
		}
	}
}
func (s *Service) notifyHandover(ctx context.Context, family, baby string, result *model.HandoverResult, actor string) {
	members, err := repository.ListMembers(ctx, s.db, family, "active")
	if err != nil {
		return
	}
	people := []string{}
	for _, m := range members {
		if m.Openid != actor {
			people = append(people, m.Openid)
		}
	}
	s.notify(ctx, "handover", people, map[string]string{"title": "交班卡已生成", "content": "打开查看照护摘要与待办", "time": formatClock(clock.NowMS())}, "pages/handover/index")
}
func (s *Service) Grant(ctx context.Context, openid string, key store.IdemKey, tmpl, result string) (any, error) {
	valid := false
	for _, t := range s.cfg.Subscribe {
		if tmpl != "" && t.ID == tmpl {
			valid = true
		}
	}
	if !valid {
		return nil, apperr.Invalid("模板未配置")
	}
	if result != "accept" && result != "reject" && result != "ban" {
		return nil, apperr.Invalid("授权结果无效")
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		var err error
		if result == "accept" {
			err = repository.AddQuota(ctx, tx, openid, tmpl, 1, clock.NowMS())
		} else {
			err = repository.SetQuota(ctx, tx, openid, tmpl, 0, clock.NowMS())
		}
		return store.Audit{}, &model.Ack{OK: true}, err
	})
}
func (s *Service) Quotas(ctx context.Context, openid string) ([]model.Quota, error) {
	return repository.ListQuotas(ctx, s.db, openid)
}
func (s *Service) SendDue(ctx context.Context) error {
	now := clock.NowMS()
	plans, e := repository.ListDueLogs(ctx, s.db, now-2*3600000, now)
	if e != nil {
		return e
	}
	classes, e := repository.ListDueSessions(ctx, s.db, now-2*3600000, now)
	if e != nil {
		return e
	}
	for _, item := range append(plans, classes...) {
		var people []string
		if item.Assignee != "" {
			people = []string{item.Assignee}
		} else {
			people, e = adminOpenids(ctx, s.db, item.FamilyID)
			if e != nil {
				return e
			}
		}
		if item.Kind == "plan" {
			e = repository.MarkLogsReminded(ctx, s.db, []string{item.ID}, now)
		} else {
			e = repository.MarkSessionsReminded(ctx, s.db, []string{item.ID}, now)
		}
		if e != nil {
			return e
		}
		s.notify(ctx, item.Kind, people, map[string]string{"title": item.Title, "content": item.Title, "baby": item.BabyName, "time": formatClock(item.DueAt)}, "pages/home/index")
	}
	return nil
}
func (s *Service) Track(ctx context.Context, openid, family, event string, params []byte) error {
	if family != "" {
		if _, err := s.requireMember(ctx, s.db, family, openid); err != nil {
			return err
		}
	}
	if len(params) > 2048 {
		return apperr.Invalid("事件内容过长")
	}
	if strings.TrimSpace(event) == "" {
		return apperr.Invalid("缺少事件名")
	}
	return repository.InsertEvents(ctx, s.db, []model.TrackEvent{{FamilyID: family, Openid: openid, Name: event, Params: params, At: clock.NowMS()}})
}
