package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
)

// SeedDemo 仅由显式开启的本地体验入口调用，演示数据与正式登录隔离。
func (s *Service) SeedDemo(ctx context.Context, openid string, key store.IdemKey) (any, error) {
	if s.cfg.IsProd() || openid != "dev_mom" {
		return nil, apperr.Forbidden("请使用妈妈演示账号初始化")
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		fams, e := repository.ListFamiliesByOpenid(ctx, tx, openid)
		if e != nil {
			return store.Audit{}, nil, e
		}
		for _, f := range fams {
			if f.Status == "active" {
				return store.Audit{}, map[string]any{"familyId": f.ID}, nil
			}
		}
		now := clock.NowMS()
		family := &model.Family{ID: clock.UUID(), OwnerOpenid: openid, Name: "小满的家 · 演示", Status: "active", MemberLimit: 3, CreatedAt: now}
		if e = repository.InsertFamily(ctx, tx, family); e != nil {
			return store.Audit{}, nil, e
		}
		for _, u := range []struct{ id, nick, role string }{{"dev_mom", "妈妈", "admin"}, {"dev_dad", "爸爸", "recorder"}, {"dev_grandma", "奶奶", "viewer"}} {
			if e = repository.UpsertUser(ctx, tx, u.id, "", u.nick, now); e != nil {
				return store.Audit{}, nil, e
			}
			if e = repository.InsertMember(ctx, tx, &model.Member{ID: clock.UUID(), FamilyID: family.ID, Openid: u.id, Nickname: u.nick, Role: u.role, Status: "active", JoinedAt: now}); e != nil {
				return store.Audit{}, nil, e
			}
		}
		baby := &model.Baby{ID: clock.UUID(), FamilyID: family.ID, Name: "小满", Birthday: clock.AddDays(clock.Today(), -950), CreatedAt: now}
		if e = repository.InsertBaby(ctx, tx, baby); e != nil {
			return store.Audit{}, nil, e
		}
		today := clock.Today()
		titles := []string{"准备随身物品", "整理今日照护记录", "户外活动", "整理明日安排"}
		times := []string{"08:30", "11:00", "16:00", "20:30"}
		for i, title := range titles {
			rule, _ := json.Marshal(model.RepeatRule{Type: "daily"})
			p := &model.CarePlan{ID: clock.UUID(), FamilyID: family.ID, BabyID: baby.ID, Title: title, TimeOfDay: times[i], RepeatRule: rule, StartDate: today, Enabled: true, AssigneeOpenid: "dev_mom", CreatedBy: openid, CreatedAt: now, UpdatedAt: now}
			if i == 2 {
				p.AssigneeOpenid = "dev_dad"
			}
			if e = repository.InsertPlan(ctx, tx, p); e != nil {
				return store.Audit{}, nil, e
			}
			l, e := ensureLog(ctx, tx, p, today, now)
			if e != nil {
				return store.Audit{}, nil, e
			}
			if i == 0 {
				_, e = repository.UpdateLogStatus(ctx, tx, l.ID, "done", openid, now, nil, "pending")
				if e != nil {
					return store.Audit{}, nil, e
				}
			}
		}
		cls := &model.InterestClass{ID: clock.UUID(), FamilyID: family.ID, BabyID: baby.ID, Name: "创意画画", Location: "家庭填写的上课地点", Teacher: "林老师（演示）", Weekday: clock.ISOWeekday(clock.Now()), StartTime: "17:00", EndTime: "18:00", StartDate: today, NextPayDate: clock.AddDays(today, 2), Fee: 80000, FeeCycle: "term", Enabled: true, CreatedBy: openid, CreatedAt: now, UpdatedAt: now}
		if e = repository.InsertClass(ctx, tx, cls); e != nil {
			return store.Audit{}, nil, e
		}
		ss, e := ensureSession(ctx, tx, cls, today, now)
		if e != nil {
			return store.Audit{}, nil, e
		}
		if _, e = repository.SetSessionPickup(ctx, tx, ss.ID, "sender_openid", "dev_dad"); e != nil {
			return store.Audit{}, nil, e
		}
		for i, v := range []struct {
			typ string
			p   any
		}{{"feeding", map[string]any{"method": "bottle", "amount": 150}}, {"diaper", map[string]any{"kind": "wet"}}, {"sleep", map[string]any{"duration": 5400, "awakeCount": 1}}, {"food", map[string]any{"name": "家庭填写的餐食", "amount": 80}}, {"other", map[string]any{"text": "今天一起读了绘本。"}}} {
			raw, _ := json.Marshal(v.p)
			dayStart, _ := clock.DateMS(today)
			step := min(int64(20*60000), (now-dayStart)/6)
			at := now - int64(5-i)*step
			r := &model.Record{ID: clock.UUID(), FamilyID: family.ID, BabyID: baby.ID, Type: v.typ, Params: raw, OccurredAt: at, CreatedBy: openid, CreatedAt: now, UpdatedAt: now, UpdatedBy: openid}
			if e = repository.InsertRecord(ctx, tx, r); e != nil {
				return store.Audit{}, nil, e
			}
		}
		todo := &model.Todo{ID: clock.UUID(), FamilyID: family.ID, BabyID: baby.ID, Content: "出门时带上画画用品", AssigneeOpenid: "dev_dad", DueAt: now + 3600000, Status: "pending", CreatedBy: openid, CreatedAt: now, UpdatedAt: now}
		if e = repository.InsertTodo(ctx, tx, todo); e != nil {
			return store.Audit{}, nil, e
		}
		return store.Audit{FamilyID: family.ID, Target: family.ID, Detail: map[string]any{"demo": true}}, map[string]any{"familyId": family.ID, "babyId": baby.ID, "message": fmt.Sprint("演示家庭已准备好")}, nil
	})
}
