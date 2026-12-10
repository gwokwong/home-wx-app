package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/constant"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
)

// =============================================================
// 重复规则（照护计划与兴趣班课时共用同一套日期命中逻辑）
// =============================================================

// validateRepeat 校验重复规则并做规范化：weekly 的星期去重排序，其它类型清空无关字段。
func validateRepeat(r *model.RepeatRule) error {
	switch r.Type {
	case constant.RepeatDaily:
		r.Days, r.Every, r.AnchorDate = nil, 0, ""
	case constant.RepeatWeekly:
		if len(r.Days) == 0 {
			return apperr.Invalid("请选择重复的星期")
		}
		seen, out := map[int]bool{}, []int{}
		for _, d := range r.Days {
			if d < 1 || d > 7 {
				return apperr.Invalid("星期需为 1–7（1=周一，7=周日）")
			}
			if !seen[d] {
				seen[d], out = true, append(out, d)
			}
		}
		sort.Ints(out)
		r.Days, r.Every, r.AnchorDate = out, 0, ""
	case constant.RepeatInterval:
		if r.Every < 1 || r.Every > 365 {
			return apperr.Invalid("间隔天数需为 1–365")
		}
		if r.AnchorDate != "" {
			if _, err := clock.ParseDate(r.AnchorDate); err != nil {
				return apperr.Invalid("锚点日期格式应为 YYYY-MM-DD")
			}
		}
		r.Days = nil
	default:
		return apperr.Invalid("重复规则无效")
	}
	return nil
}

// repeatHits 日期是否命中重复规则；date 早于规则生效日 startDate 时不命中。
func repeatHits(r model.RepeatRule, startDate, date string) bool {
	d, err := clock.ParseDate(date)
	if err != nil || date < startDate {
		return false
	}
	switch r.Type {
	case constant.RepeatDaily:
		return true
	case constant.RepeatWeekly:
		return slices.Contains(r.Days, clock.ISOWeekday(d))
	case constant.RepeatInterval:
		anchor := r.AnchorDate
		if anchor == "" {
			anchor = startDate
		}
		a, err := clock.ParseDate(anchor)
		if err != nil {
			return false
		}
		n := clock.DayNumber(d) - clock.DayNumber(a)
		return n >= 0 && n%int64(r.Every) == 0
	}
	return false
}

// =============================================================
// 照护计划
// =============================================================

// PlanInput 创建/编辑照护计划。title/note 全部由用户填写，后端不提供任何默认值或事项库。
type PlanInput struct {
	BabyID         string           `json:"babyId"`
	Title          string           `json:"title"`
	Note           string           `json:"note"`
	TimeOfDay      string           `json:"timeOfDay"`
	RepeatRule     model.RepeatRule `json:"repeatRule"`
	StartDate      string           `json:"startDate"`
	EndDate        string           `json:"endDate"`
	AssigneeOpenid string           `json:"assigneeOpenid"`
	Enabled        *bool            `json:"enabled"`
}

// validatePlanInput 校验计划输入并规范化。
func validatePlanInput(in *PlanInput) error {
	var err error
	if in.BabyID == "" {
		return apperr.Invalid("请选择宝宝")
	}
	if in.Title, err = checkText(in.Title, "事项名称", 1, 64); err != nil {
		return err
	}
	if in.Note, err = optText(in.Note, "备注", 256); err != nil {
		return err
	}
	if err := clock.ValidateTime(in.TimeOfDay); err != nil {
		return apperr.Invalid("执行时间格式应为 HH:mm")
	}
	if err := validateRepeat(&in.RepeatRule); err != nil {
		return err
	}
	if _, err := clock.ParseDate(in.StartDate); err != nil {
		return apperr.Invalid("开始日期格式应为 YYYY-MM-DD")
	}
	if in.EndDate = cleanText(in.EndDate); in.EndDate != "" {
		if _, err := clock.ParseDate(in.EndDate); err != nil {
			return apperr.Invalid("结束日期格式应为 YYYY-MM-DD")
		}
		if in.EndDate < in.StartDate {
			return apperr.Invalid("结束日期不能早于开始日期")
		}
	}
	in.AssigneeOpenid = cleanText(in.AssigneeOpenid)
	return nil
}

// ensureLog 为计划在某日生成实例（幂等：同计划同日只有一条），返回该实例。
func ensureLog(ctx context.Context, q store.DBTX, p *model.CarePlan, date string, now int64) (*model.CarePlanLog, error) {
	due, err := clock.DueAt(date, p.TimeOfDay)
	if err != nil {
		return nil, err
	}
	l := &model.CarePlanLog{ID: clock.UUID(), PlanID: p.ID, FamilyID: p.FamilyID, BabyID: p.BabyID,
		DueDate: date, DueAt: due, Status: constant.LogPending, CreatedAt: now}
	if _, err := repository.InsertLogIgnore(ctx, q, l); err != nil {
		return nil, err
	}
	return repository.GetLogByPlanDate(ctx, q, p.ID, date)
}

// decoratePlans 补全称呼与「当前用户能否管理」。
func decoratePlans(list []model.CarePlan, names nameMap, role, openid string) {
	for i := range list {
		list[i].AssigneeName = names.of(list[i].AssigneeOpenid)
		list[i].CreatedByName = names.of(list[i].CreatedBy)
		list[i].CanManage = role == constant.RoleAdmin || list[i].CreatedBy == openid || list[i].AssigneeOpenid == openid
	}
}

// CreatePlan 创建照护计划（管理员 / 记录者）。若今日命中规则，立即生成当日实例，避免首日空窗。
func (s *Service) CreatePlan(ctx context.Context, openid string, key store.IdemKey, familyID string, in PlanInput) (any, error) {
	if err := validatePlanInput(&in); err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, in.Title, in.Note); err != nil {
		return nil, err
	}
	rule, _ := json.Marshal(in.RepeatRule)
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if _, err := requireBaby(ctx, tx, familyID, in.BabyID); err != nil {
			return store.Audit{}, nil, err
		}
		if err := s.requireActiveMember(ctx, tx, familyID, in.AssigneeOpenid); err != nil {
			return store.Audit{}, nil, err
		}
		now := clock.NowMS()
		p := &model.CarePlan{ID: clock.UUID(), FamilyID: familyID, BabyID: in.BabyID, Title: in.Title, Note: in.Note,
			TimeOfDay: in.TimeOfDay, RepeatRule: rule, StartDate: in.StartDate, EndDate: in.EndDate,
			AssigneeOpenid: in.AssigneeOpenid, Enabled: true, CreatedBy: openid, CreatedAt: now, UpdatedAt: now}
		if in.Enabled != nil {
			p.Enabled = *in.Enabled
		}
		if err := repository.InsertPlan(ctx, tx, p); err != nil {
			return store.Audit{}, nil, err
		}
		res := map[string]any{"plan": *p, "todayLogId": ""}
		if p.Enabled {
			if today := clock.Today(); repeatHits(in.RepeatRule, in.StartDate, today) && (p.EndDate == "" || p.EndDate >= today) {
				if l, err := ensureLog(ctx, tx, p, today, now); err == nil && l != nil {
					res["todayLogId"] = l.ID
				}
			}
		}
		names, _ := memberNames(ctx, tx, familyID)
		plan := *p
		decoratePlans([]model.CarePlan{plan}, names, m.Role, openid)
		res["plan"] = plan
		return store.Audit{FamilyID: familyID, Target: p.ID, Detail: map[string]any{"title": p.Title, "repeat": in.RepeatRule.Type}}, res, nil
	})
}

// canManagePlan 当前用户能否管理该计划：管理员全部可管；记录者只能管自己创建或负责的。
func canManagePlan(p *model.CarePlan, role, openid string) bool {
	return role == constant.RoleAdmin || p.CreatedBy == openid || p.AssigneeOpenid == openid
}

// UpdatePlan 编辑/暂停/恢复计划（管理员，或创建/负责该计划的记录者）。
func (s *Service) UpdatePlan(ctx context.Context, openid string, key store.IdemKey, familyID, planID string, in PlanInput) (any, error) {
	if err := validatePlanInput(&in); err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, in.Title, in.Note); err != nil {
		return nil, err
	}
	rule, _ := json.Marshal(in.RepeatRule)
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		p, err := repository.GetPlan(ctx, tx, planID)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && p.FamilyID != familyID) {
			return store.Audit{}, nil, apperr.NotFound("计划不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !canManagePlan(p, m.Role, openid) {
			return store.Audit{}, nil, apperr.Forbidden("只能管理自己负责的计划")
		}
		if _, err := requireBaby(ctx, tx, familyID, in.BabyID); err != nil {
			return store.Audit{}, nil, err
		}
		if err := s.requireActiveMember(ctx, tx, familyID, in.AssigneeOpenid); err != nil {
			return store.Audit{}, nil, err
		}
		enabled := p.Enabled
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		if p.BabyID != in.BabyID {
			return store.Audit{}, nil, apperr.Invalid("计划不能迁移到另一位宝宝")
		}
		p.BabyID, p.Title, p.Note, p.TimeOfDay = in.BabyID, in.Title, in.Note, in.TimeOfDay
		p.RepeatRule, p.StartDate, p.EndDate, p.AssigneeOpenid = rule, in.StartDate, in.EndDate, in.AssigneeOpenid
		p.Enabled, p.UpdatedAt = enabled, clock.NowMS()
		if err := repository.UpdatePlan(ctx, tx, p); err != nil {
			return store.Audit{}, nil, err
		}
		// 改了执行时间：同步今天及以后未完成实例的到期时间
		today := clock.Today()
		logs, err := repository.ListLogsForPlanFrom(ctx, tx, p.ID, today)
		if err != nil {
			return store.Audit{}, nil, err
		}
		for _, l := range logs {
			if l.Status == constant.LogPending || l.Status == constant.LogOverdue {
				if !repeatHits(in.RepeatRule, p.StartDate, l.DueDate) || (p.EndDate != "" && l.DueDate > p.EndDate) {
					if _, err := tx.ExecContext(ctx, `DELETE FROM care_plan_logs WHERE id=? AND status IN ('pending','overdue')`, l.ID); err != nil {
						return store.Audit{}, nil, err
					}
				} else if due, err := clock.DueAt(l.DueDate, p.TimeOfDay); err == nil && due != l.DueAt {
					if err := repository.SetLogDueAt(ctx, tx, l.ID, due); err != nil {
						return store.Audit{}, nil, err
					}
				}
			}
		}
		res := map[string]any{"plan": *p, "todayLogId": ""}
		if p.Enabled && repeatHits(in.RepeatRule, p.StartDate, today) && (p.EndDate == "" || p.EndDate >= today) {
			l, err := ensureLog(ctx, tx, p, today, clock.NowMS())
			if err != nil {
				return store.Audit{}, nil, err
			}
			res["todayLogId"] = l.ID
		}
		names, _ := memberNames(ctx, tx, familyID)
		plan := *p
		decoratePlans([]model.CarePlan{plan}, names, m.Role, openid)
		res["plan"] = plan
		return store.Audit{FamilyID: familyID, Target: p.ID, Detail: map[string]any{"title": p.Title, "enabled": p.Enabled}}, res, nil
	})
}

// DeletePlan 删除计划（软删）。历史完成记录保留可查，首页不再显示。
func (s *Service) DeletePlan(ctx context.Context, openid string, key store.IdemKey, familyID, planID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		p, err := repository.GetPlan(ctx, tx, planID)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && p.FamilyID != familyID) {
			return store.Audit{}, nil, apperr.NotFound("计划不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !canManagePlan(p, m.Role, openid) {
			return store.Audit{}, nil, apperr.Forbidden("只能管理自己负责的计划")
		}
		if err := repository.SoftDeletePlan(ctx, tx, p.ID, clock.NowMS()); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: p.ID, Detail: map[string]any{"title": p.Title}}, &model.Ack{OK: true}, nil
	})
}

// ListPlans 计划列表（所有有效成员可读）。
func (s *Service) ListPlans(ctx context.Context, openid, familyID, babyID string) ([]model.CarePlan, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	if m.Role == constant.RoleViewer {
		return nil, apperr.Forbidden("只读成员仅可查看今日清单")
	}
	if babyID != "" {
		if _, err := requireBaby(ctx, s.db, familyID, babyID); err != nil {
			return nil, err
		}
	}
	list, err := repository.ListPlans(ctx, s.db, familyID, babyID)
	if err != nil {
		return nil, apperr.Wrap(err, "查询计划失败")
	}
	names, _ := memberNames(ctx, s.db, familyID)
	decoratePlans(list, names, m.Role, openid)
	return list, nil
}

// isLogOverdue 实例是否应显示为逾期：到期 30 分钟后仍未完成。
// 实例若在到期之后才生成（如当天才新建计划），不再自动判逾期。
func isLogOverdue(l *model.CarePlanLog, now int64) bool {
	return l.Status == constant.LogPending &&
		now > l.DueAt+constant.LogOverdueGraceMS &&
		l.CreatedAt < l.DueAt+constant.LogCreateToleranceMS
}

// ensureTodayLogs 为某宝宝今天命中规则的启用计划补生成实例（幂等），用于首页读取时兜底。
func (s *Service) ensureTodayLogs(ctx context.Context, q store.DBTX, familyID, babyID string) error {
	today := clock.Today()
	plans, err := repository.ListPlans(ctx, q, familyID, babyID)
	if err != nil {
		return err
	}
	now := clock.NowMS()
	for _, p := range plans {
		var rule model.RepeatRule
		if !p.Enabled || json.Unmarshal(p.RepeatRule, &rule) != nil || !repeatHits(rule, p.StartDate, today) {
			continue
		}
		if _, err := ensureLog(ctx, q, &p, today, now); err != nil {
			return err
		}
	}
	return nil
}

// DayLogs 某日照护清单（首页首屏）。只读成员只能查看当天；补记只开放给最近 30 天。
func (s *Service) DayLogs(ctx context.Context, openid, familyID, babyID, date string) (*model.DayPlanItems, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	if _, err := requireBaby(ctx, s.db, familyID, babyID); err != nil {
		return nil, err
	}
	today := clock.Today()
	if date == "" {
		date = today
	}
	if _, err := clock.ParseDate(date); err != nil {
		return nil, apperr.Invalid("日期格式应为 YYYY-MM-DD")
	}
	if date > today {
		return nil, apperr.Invalid("不能查看未来日期")
	}
	if m.Role == constant.RoleViewer && date != today {
		return nil, apperr.Forbidden("只读成员仅可查看当日清单")
	}
	if date < clock.AddDays(today, -constant.MaxExportDays) {
		return nil, apperr.Invalid("只能回看最近 30 天")
	}
	if date == today {
		if err := s.ensureTodayLogs(ctx, s.db, familyID, babyID); err != nil {
			return nil, apperr.Wrap(err, "生成今日清单失败")
		}
	}
	logs, err := repository.ListLogsForDay(ctx, s.db, familyID, babyID, date)
	if err != nil {
		return nil, apperr.Wrap(err, "查询照护清单失败")
	}
	now := clock.NowMS()
	stats := model.PlanStats{}
	for i := range logs {
		if isLogOverdue(&logs[i], now) {
			logs[i].Status = constant.LogOverdue
		}
		switch logs[i].Status {
		case constant.LogDone:
			stats.Done++
		case constant.LogSkipped:
			stats.Skipped++
		case constant.LogOverdue:
			stats.Overdue++
		default:
			stats.Pending++
		}
	}
	stats.Total = len(logs)
	if stats.Total > 0 {
		stats.Rate = float64(stats.Done+stats.Skipped) / float64(stats.Total) * 100
	}
	names, _ := memberNames(ctx, s.db, familyID)
	for i := range logs {
		logs[i].DoneByName = names.of(logs[i].DoneBy)
		logs[i].AssigneeName = names.of(logs[i].AssigneeOpenid)
	}
	return &model.DayPlanItems{Items: logs, Stats: stats}, nil
}

// logFor 取实例并校验归属与可操作角色。
func (s *Service) logFor(ctx context.Context, q store.DBTX, openid, familyID, logID string) (*model.CarePlanLog, error) {
	if _, err := s.requireMember(ctx, q, familyID, openid, constant.RoleAdmin, constant.RoleRecorder); err != nil {
		return nil, err
	}
	l, err := repository.GetLog(ctx, q, logID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && l.FamilyID != familyID) {
		return nil, apperr.NotFound("事项不存在")
	}
	if err != nil {
		return nil, apperr.Wrap(err, "查询事项失败")
	}
	return l, nil
}

// CompleteLog 完成计划实例，记录完成人与时间。
func (s *Service) CompleteLog(ctx context.Context, openid string, key store.IdemKey, familyID, logID, note string) (any, error) {
	note, err := optText(note, "备注", 256)
	if err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, note); err != nil {
		return nil, err
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		l, err := s.logFor(ctx, tx, openid, familyID, logID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if l.DueDate < clock.AddDays(clock.Today(), -1) || l.DueDate > clock.Today() {
			return store.Audit{}, nil, apperr.Invalid("仅支持今日及昨日补记")
		}
		now := clock.NowMS()
		ok, err := repository.UpdateLogStatus(ctx, tx, l.ID, constant.LogDone, openid, now, repository.StrPtr(note), constant.LogPending, constant.LogOverdue)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !ok {
			return store.Audit{}, nil, apperr.Conflict("该事项已是「%s」状态", logStatusLabel(l.Status))
		}
		return store.Audit{FamilyID: familyID, Target: l.ID, Detail: map[string]any{"status": constant.LogDone, "onTime": now <= l.DueAt}},
			map[string]any{"ok": true, "doneAt": now}, nil
	})
}

// SkipLog 跳过计划实例，留痕。
func (s *Service) SkipLog(ctx context.Context, openid string, key store.IdemKey, familyID, logID, note string) (any, error) {
	note, err := optText(note, "备注", 256)
	if err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, note); err != nil {
		return nil, err
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		l, err := s.logFor(ctx, tx, openid, familyID, logID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if l.DueDate < clock.AddDays(clock.Today(), -1) || l.DueDate > clock.Today() {
			return store.Audit{}, nil, apperr.Invalid("仅支持今日及昨日补记")
		}
		now := clock.NowMS()
		ok, err := repository.UpdateLogStatus(ctx, tx, l.ID, constant.LogSkipped, openid, now, repository.StrPtr(note), constant.LogPending, constant.LogOverdue)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !ok {
			return store.Audit{}, nil, apperr.Conflict("该事项已是「%s」状态", logStatusLabel(l.Status))
		}
		return store.Audit{FamilyID: familyID, Target: l.ID, Detail: map[string]any{"status": constant.LogSkipped}}, &model.Ack{OK: true}, nil
	})
}

// ReopenLog 撤销完成/跳过（误点后 5 秒内撤销用），恢复为待完成。
func (s *Service) ReopenLog(ctx context.Context, openid string, key store.IdemKey, familyID, logID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		l, err := s.logFor(ctx, tx, openid, familyID, logID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		ok, err := repository.ReopenLog(ctx, tx, l.ID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !ok {
			return store.Audit{}, nil, apperr.Conflict("该事项尚未完成")
		}
		return store.Audit{FamilyID: familyID, Target: l.ID, Detail: map[string]any{"status": constant.LogPending}}, &model.Ack{OK: true}, nil
	})
}

func logStatusLabel(status string) string {
	switch status {
	case constant.LogDone:
		return "已完成"
	case constant.LogSkipped:
		return "已跳过"
	case constant.LogOverdue:
		return "已逾期"
	}
	return "待完成"
}

// GenerateDaily 生成当日的照护计划实例与兴趣班课时（cron 每日 00:05，幂等）。
func (s *Service) GenerateDaily(ctx context.Context, date string) error {
	weekday, err := clock.Weekday(date)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	now := clock.NowMS()
	plans, err := repository.ListActivePlansOnDate(ctx, tx, date)
	if err == nil {
		for i := range plans {
			p := plans[i]
			var rule model.RepeatRule
			if json.Unmarshal(p.RepeatRule, &rule) == nil && repeatHits(rule, p.StartDate, date) {
				_, err = ensureLog(ctx, tx, &p, date, now)
				if err != nil {
					break
				}
			}
		}
	}
	if err == nil {
		var classes []model.InterestClass
		if classes, err = repository.ListActiveClassesOnDate(ctx, tx, date, weekday); err == nil {
			for i := range classes {
				if _, err = ensureSession(ctx, tx, &classes[i], date, now); err != nil {
					break
				}
			}
		}
	}
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ScanOverdue 计划实例逾期扫描（cron，每 5 分钟）：只改状态，不做任何判断或提示。
func (s *Service) ScanOverdue(ctx context.Context) error {
	_, err := repository.MarkLogsOverdue(ctx, s.db, clock.NowMS(), constant.LogOverdueGraceMS, constant.LogCreateToleranceMS)
	return err
}

// planStatsRange 日期区间内各状态的实例数。
func planStatsRange(ctx context.Context, q store.DBTX, babyID, from, to string) map[string]int {
	m, _ := repository.LogStats(ctx, q, babyID, from, to)
	if m == nil {
		m = map[string]int{}
	}
	return m
}
