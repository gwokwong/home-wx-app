package service

import (
	"context"
	"database/sql"
	"encoding/csv"
	"strings"
	"time"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/jwt"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
)

func (s *Service) Bootstrap(ctx context.Context, openid, family string) (*model.Bootstrap, error) {
	m, e := s.requireMember(ctx, s.db, family, openid)
	if e != nil {
		return nil, e
	}
	f, e := repository.GetFamily(ctx, s.db, family)
	if e != nil {
		return nil, e
	}
	f.Role = m.Role
	f.IsOwner = f.OwnerOpenid == openid
	bs, e := repository.ListBabies(ctx, s.db, family, false)
	if e != nil {
		return nil, e
	}
	members, e := repository.ListMembers(ctx, s.db, family, "active")
	if e != nil {
		return nil, e
	}
	pending := []model.Member{}
	if m.Role == "admin" {
		pending, e = repository.ListMembers(ctx, s.db, family, "pending")
		if e != nil {
			return nil, e
		}
	}
	out := &model.Bootstrap{Family: f, Babies: bs, Members: members, PendingMembers: pending, Date: clock.Today(), Today: map[string]*model.BabyToday{}, CanWrite: canWrite(m.Role), Openid: openid, Shift: CurrentShift(clock.Now()), SubscribeTemplates: s.Templates()}
	for i := range out.Babies {
		s.decorateBaby(&out.Babies[i])
		b := out.Babies[i]
		plans, e := s.DayLogs(ctx, openid, family, b.ID, clock.Today())
		if e != nil {
			return nil, e
		}
		sessions, e := s.DaySessions(ctx, openid, family, b.ID, clock.Today())
		if e != nil {
			return nil, e
		}
		sum, e := s.DaySummary(ctx, openid, family, b.ID, clock.Today())
		if e != nil {
			return nil, e
		}
		todos, e := s.ListTodos(ctx, openid, family, b.ID, true, 50)
		if e != nil {
			return nil, e
		}
		out.Today[b.ID] = &model.BabyToday{PlanItems: plans.Items, PlanStats: plans.Stats, Sessions: sessions.Items, FeeReminders: sessions.FeeReminders, Todos: todos, Summary: sum.Summary}
	}
	return out, nil
}
func (s *Service) Templates() map[string]string {
	out := map[string]string{}
	for k, v := range s.cfg.Subscribe {
		if v.ID != "" {
			out[k] = v.ID
		}
	}
	return out
}
func (s *Service) Records(ctx context.Context, openid, family, baby, date string, page, limit int) ([]model.Record, error) {
	m, e := s.requireMember(ctx, s.db, family, openid)
	if e != nil {
		return nil, e
	}
	if m.Role == "viewer" {
		return nil, apperr.Forbidden("只读成员仅可查看今日摘要")
	}
	if _, e = requireBaby(ctx, s.db, family, baby); e != nil {
		return nil, e
	}
	from, e := clock.DateMS(date)
	if e != nil {
		return nil, apperr.Invalid("日期无效")
	}
	to, _ := clock.EndOfDateMS(date)
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 30
	}
	rows, e := s.db.QueryContext(ctx, `SELECT id FROM records WHERE baby_id=? AND family_id=? AND occurred_at>=? AND occurred_at<? AND is_deleted=0 ORDER BY occurred_at DESC,id DESC LIMIT ? OFFSET ?`, baby, family, from, to, limit, (page-1)*limit)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	out := []model.Record{}
	for _, id := range ids {
		r, e := repository.GetRecord(ctx, s.db, id)
		if e != nil {
			return nil, e
		}
		out = append(out, *r)
	}
	return out, nil
}
func (s *Service) Weekly(ctx context.Context, openid, family, baby string) (*model.WeeklyReport, error) {
	m, e := s.requireMember(ctx, s.db, family, openid)
	if e != nil {
		return nil, e
	}
	if m.Role == "viewer" {
		return nil, apperr.Forbidden("只读成员无历史权限")
	}
	if _, e = requireBaby(ctx, s.db, family, baby); e != nil {
		return nil, e
	}
	to := clock.Today()
	from := clock.AddDays(to, -6)
	plans, e := repository.LogStats(ctx, s.db, baby, from, to)
	if e != nil {
		return nil, e
	}
	sessions, e := repository.SessionStats(ctx, s.db, baby, from, to)
	if e != nil {
		return nil, e
	}
	total, claimed, e := repository.SessionPickupStats(ctx, s.db, baby, from, to)
	if e != nil {
		return nil, e
	}
	start, _ := clock.DateMS(from)
	end, _ := clock.EndOfDateMS(to)
	todos, onTime, e := repository.TodoStats(ctx, s.db, baby, start, end)
	if e != nil {
		return nil, e
	}
	records, e := repository.CountRecordsByType(ctx, s.db, baby, start, end)
	if e != nil {
		return nil, e
	}
	out := &model.WeeklyReport{From: from, To: to, CarePlan: plans, Sessions: sessions, Pickup: map[string]int{"total": total, "claimed": claimed}, Todos: map[string]int{"total": todos, "onTime": onTime}, Records: records, Daily: []model.DailyStat{}}
	out.CarePlanRate = rate(plans["done"]+plans["skipped"], plans["total"])
	out.SessionRate = rate(sessions["attended"]+sessions["leave"]+sessions["absent"], sessions["total"])
	out.PickupRate = rate(claimed, total)
	out.TodoRate = rate(onTime, todos)
	for _, n := range records {
		out.RecordTotal += n
	}
	for d := from; d <= to; d = clock.AddDays(d, 1) {
		a, _ := clock.DateMS(d)
		b, _ := clock.EndOfDateMS(d)
		n, e := repository.CountRecordsInRange(ctx, s.db, baby, a, b)
		if e != nil {
			return nil, e
		}
		p, e := repository.LogStats(ctx, s.db, baby, d, d)
		if e != nil {
			return nil, e
		}
		out.Daily = append(out.Daily, model.DailyStat{Date: d, RecordCount: n, PlanTotal: p["total"], PlanDone: p["done"] + p["skipped"]})
	}
	return out, nil
}
func rate(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) * 100 / float64(b)
}
func (s *Service) Export(ctx context.Context, openid, family, baby, kind string) (*model.ExportDoc, error) {
	if _, e := s.requireMember(ctx, s.db, family, openid, "admin"); e != nil {
		return nil, e
	}
	b, e := requireBaby(ctx, s.db, family, baby)
	if e != nil {
		return nil, e
	}
	if kind != "medical" && kind != "archive" && kind != "growth" {
		return nil, apperr.Invalid("导出类型无效")
	}
	from := clock.AddDays(clock.Today(), -6)
	if kind == "archive" || kind == "growth" {
		from = clock.AddDays(clock.Today(), -29)
	}
	out := &model.ExportDoc{Type: kind, Title: b.Name + " · 家庭照护档案", Subtitle: from + " 至 " + clock.Today(), GeneratedAt: clock.NowMS(), Sections: []model.ExportSection{}}
	plain := []string{out.Title, out.Subtitle, "仅整理家庭填写的数据。"}
	table := &model.ExportTable{Headers: []string{"时间", "类型", "内容"}, Rows: [][]string{}}
	images := []string{}
	if kind == "growth" {
		sessions, e := s.ListSessions(ctx, openid, family, baby, "", from, clock.Today(), 500)
		if e != nil {
			return nil, e
		}
		for _, ss := range sessions {
			if ss.Status == "pending" {
				continue
			}
			table.Rows = append(table.Rows, []string{ss.DueDate, ss.Name + " / " + ss.Status, ss.Note})
			images = append(images, ss.WorkImages...)
		}
	} else {
		a, _ := clock.DateMS(from)
		z, _ := clock.EndOfDateMS(clock.Today())
		records, e := repository.ListRecordsInRange(ctx, s.db, baby, a, z)
		if e != nil {
			return nil, e
		}
		for _, r := range records {
			table.Rows = append(table.Rows, []string{formatClock(r.OccurredAt), r.Type, string(r.Params)})
		}
		plans, e := repository.ListLogsForRange(ctx, s.db, baby, from, clock.Today())
		if e != nil {
			return nil, e
		}
		for _, p := range plans {
			table.Rows = append(table.Rows, []string{p.DueDate + " " + p.TimeOfDay, "照护计划 / " + p.Status, p.Title + " " + p.Note})
		}
	}
	out.Sections = append(out.Sections, model.ExportSection{Heading: "家庭填写的记录", Table: table, Images: images})
	var sb strings.Builder
	sb.WriteRune('\ufeff')
	cw := csv.NewWriter(&sb)
	cw.Write(table.Headers)
	for _, row := range table.Rows {
		plain = append(plain, strings.Join(row, " · "))
		safe := append([]string{}, row...)
		for i, x := range safe {
			if strings.HasPrefix(strings.TrimSpace(x), "=") || strings.HasPrefix(strings.TrimSpace(x), "+") || strings.HasPrefix(strings.TrimSpace(x), "-") || strings.HasPrefix(strings.TrimSpace(x), "@") {
				safe[i] = "'" + x
			}
		}
		cw.Write(safe)
	}
	cw.Flush()
	if e = cw.Error(); e != nil {
		return nil, e
	}
	out.CSV = sb.String()
	out.Plain = strings.Join(plain, "\n")
	return out, nil
}
func (s *Service) Leave(ctx context.Context, openid string, key store.IdemKey, family string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, e := s.requireMember(ctx, tx, family, openid)
		if e != nil {
			return store.Audit{}, nil, e
		}
		f, e := repository.GetFamily(ctx, tx, family)
		if e != nil {
			return store.Audit{}, nil, e
		}
		if f.OwnerOpenid == openid {
			return store.Audit{}, nil, apperr.Invalid("创建者请先转让家庭")
		}
		e = repository.UpdateMemberStatus(ctx, tx, m.ID, "removed", clock.NowMS())
		return store.Audit{FamilyID: family, Target: m.ID}, &model.Ack{OK: true}, e
	})
}
func (s *Service) UploadAllowed(ctx context.Context, openid, family string) error {
	_, e := s.requireMember(ctx, s.db, family, openid, "admin", "recorder")
	return e
}
func (s *Service) FileURL(family, path string) string { return s.signFile(family, path) }
func (s *Service) WebCode(ctx context.Context, openid string) (string, error) {
	code := clock.RandomDigits(8)
	_, e := s.db.ExecContext(ctx, `INSERT INTO web_codes(code,openid,expire_at) VALUES(?,?,?)`, code, openid, clock.NowMS()+300000)
	return code, e
}
func (s *Service) ExchangeCode(ctx context.Context, code string) (any, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var openid string
	e = tx.QueryRowContext(ctx, `SELECT openid FROM web_codes WHERE code=? AND expire_at>? FOR UPDATE`, code, clock.NowMS()).Scan(&openid)
	if e != nil {
		return nil, apperr.Unauthorized("登录码无效或已过期")
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM web_codes WHERE code=?`, code); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	token, exp, e := jwt.Sign(s.cfg.Auth.JWTSecret, openid, time.Now(), s.cfg.Auth.TTL)
	if e != nil {
		return nil, e
	}
	u, e := repository.GetUser(ctx, s.db, openid)
	return map[string]any{"token": token, "expiresAt": exp, "me": u}, e
}
func (s *Service) RunScheduler(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	lastDate := ""
	lastToken := time.Time{}
	for {
		now := clock.Now()
		tasks := []struct {
			name string
			run  func(context.Context) error
		}{{"overdue", s.ScanOverdue}, {"todos", s.ScanTodos}, {"reminders", s.SendDue}, {"member_notifications", s.SendMemberNotifications}, {"file_cleanup", s.CleanupFamilyFiles}}
		if lastDate != clock.Today() {
			d := clock.Today()
			tasks = append(tasks, struct {
				name string
				run  func(context.Context) error
			}{"generate", func(c context.Context) error {
				e := s.GenerateDaily(c, d)
				if e == nil {
					lastDate = d
				}
				return e
			}}, struct {
				name string
				run  func(context.Context) error
			}{"purge", s.PurgeExpired}, struct {
				name string
				run  func(context.Context) error
			}{"purge_babies", s.PurgeDeletedBabies})
		}
		if now.Hour() >= 8 {
			tasks = append(tasks, struct {
				name string
				run  func(context.Context) error
			}{"fees", s.FeeReminders})
		}
		if now.Minute() >= 5 {
			tasks = append(tasks, struct {
				name string
				run  func(context.Context) error
			}{"handover", func(c context.Context) error { return s.SettleLastShift(c, now) }})
		}
		if s.wx.Enabled() && time.Since(lastToken) > 7000*time.Second {
			tasks = append(tasks, struct {
				name string
				run  func(context.Context) error
			}{"wx_token", func(c context.Context) error {
				e := s.wx.RefreshToken(c)
				if e == nil {
					lastToken = time.Now()
				}
				return e
			}})
		}
		for _, t := range tasks {
			if ctx.Err() != nil {
				return
			}
			taskCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
			if e := t.run(taskCtx); e != nil {
				s.log.Error("scheduled task failed", "task", t.name, "error", e)
			}
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (s *Service) CheckImage(ctx context.Context, raw []byte) error {
	if !s.wx.Enabled() {
		if s.cfg.IsProd() {
			return apperr.Unavailable("内容检查未配置")
		}
		return nil
	}
	if err := s.wx.ImageCheck(ctx, raw); err != nil {
		return apperr.Sec("图片检查未通过，请调整后重试")
	}
	return nil
}
func (s *Service) Trash(ctx context.Context, openid string) (any, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,name,dissolve_at FROM families WHERE owner_openid=? AND status='dissolved' ORDER BY dissolve_at DESC`, openid)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, name string
		var at int64
		if e = rows.Scan(&id, &name, &at); e != nil {
			return nil, e
		}
		items = append(items, map[string]any{"id": id, "name": name, "dissolveAt": at})
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	return map[string]any{"families": items}, nil
}
