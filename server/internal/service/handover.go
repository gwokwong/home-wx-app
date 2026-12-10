package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/constant"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
)

// HandoverInput 生成交班卡的参数：指定 shift（取今天该班次的时间窗），
// 或自定义 windowStart/windowEnd；两者都不给时取最近一个已结束的班次。
type HandoverInput struct {
	Shift       string `json:"shift"`
	WindowStart int64  `json:"windowStart"`
	WindowEnd   int64  `json:"windowEnd"`
}

const (
	minWindowMS = int64(30 * 60 * 1000)      // 自定义时间窗下限
	maxWindowMS = int64(48 * 60 * 60 * 1000) // 自定义时间窗上限
	shiftLenMS  = int64(6 * 60 * 60 * 1000)  // 每个班次的时长
)

func clockParts(hhmm string) (hour, minute int) {
	_, _ = fmt.Sscanf(hhmm, "%d:%d", &hour, &minute)
	return hour, minute
}

// shiftWindowAt 固定班次在 at 当天的时间窗（Asia/Shanghai）。
func shiftWindowAt(shift string, at time.Time) (start, end time.Time, err error) {
	for _, sh := range constant.Shifts {
		if sh.Key != shift {
			continue
		}
		day, err := clock.ParseDate(clock.DateStr(at))
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		h1, m1 := clockParts(sh.Start)
		start = day.Add(time.Duration(h1)*time.Hour + time.Duration(m1)*time.Minute)
		if sh.End == "24:00" {
			return start, day.AddDate(0, 0, 1), nil
		}
		h2, m2 := clockParts(sh.End)
		return start, day.Add(time.Duration(h2)*time.Hour + time.Duration(m2)*time.Minute), nil
	}
	return time.Time{}, time.Time{}, apperr.Invalid("班次无效")
}

// currentShiftAt at 所在的班次及其时间窗。
func currentShiftAt(at time.Time) (shift constant.Shift, start, end time.Time) {
	for _, sh := range constant.Shifts {
		if st, en, err := shiftWindowAt(sh.Key, at); err == nil && !at.Before(st) && at.Before(en) {
			return sh, st, en
		}
	}
	st, en, _ := shiftWindowAt(constant.ShiftNight, at)
	return constant.Shifts[0], st, en
}

// shiftKeyOf 按时间窗起点的小时数推断班次键。
func shiftKeyOf(start time.Time) string {
	switch start.In(clock.Loc).Hour() {
	case 0:
		return constant.ShiftNight
	case 6:
		return constant.ShiftMorning
	case 12:
		return constant.ShiftNoon
	default:
		return constant.ShiftEvening
	}
}

// nightOverlap 时间窗是否覆盖任意一天的 00:00–06:00。
func nightOverlap(ws, we int64) bool {
	day, err := clock.ParseDate(clock.DateStr(time.UnixMilli(ws)))
	if err != nil {
		return false
	}
	for start := day; start.UnixMilli() < we; start = start.AddDate(0, 0, 1) {
		if ws < start.Add(6*time.Hour).UnixMilli() && we > start.UnixMilli() {
			return true
		}
	}
	return false
}

// resolveWindow 确定交班卡的时间窗。
func resolveWindow(in HandoverInput, now time.Time) (shift string, ws, we int64, err error) {
	nowMS := now.UnixMilli()
	if in.WindowStart > 0 && in.WindowEnd > 0 {
		ws, we = in.WindowStart, in.WindowEnd
		if we <= ws {
			return "", 0, 0, apperr.Invalid("结束时间需晚于开始时间")
		}
		if we-ws < minWindowMS || we-ws > maxWindowMS {
			return "", 0, 0, apperr.Invalid("时间窗需在 30 分钟到 48 小时之间")
		}
		if we > nowMS+5*time.Minute.Milliseconds() {
			return "", 0, 0, apperr.Invalid("结束时间不能晚于当前时间")
		}
		return constant.ShiftCustom, ws, we, nil
	}
	if in.Shift == "" || in.Shift == constant.ShiftCustom {
		_, cs, _ := currentShiftAt(now)
		ws, we = cs.Add(-6*time.Hour).UnixMilli(), cs.UnixMilli()
		return shiftKeyOf(cs.Add(-6 * time.Hour)), ws, we, nil
	}
	if !constant.ShiftKeys[in.Shift] {
		return "", 0, 0, apperr.Invalid("班次无效")
	}
	start, end, err := shiftWindowAt(in.Shift, now)
	if err != nil {
		return "", 0, 0, err
	}
	ws, we = start.UnixMilli(), end.UnixMilli()
	if we > nowMS { // 进行中的班次：统计到当前时刻
		we = nowMS
	}
	if we <= ws {
		return "", 0, 0, apperr.Invalid("该班次今天尚未开始")
	}
	return in.Shift, ws, we, nil
}

// buildHandover 聚合时间窗内的记录、待办、照护计划与兴趣班接送安排，生成交班卡快照。
func (s *Service) buildHandover(ctx context.Context, q store.DBTX, actor, familyID, babyID, shift string, ws, we, now int64) (*model.Handover, error) {
	// 多取前 24 小时的记录：跨班次的睡眠按实际重叠时长计入
	recs, err := repository.ListRecordsInRange(ctx, q, babyID, ws-dayMS, we)
	if err != nil {
		return nil, err
	}
	// 奶量环比：固定班次对比前一天同班次，自定义窗口对比紧邻的上一段
	prevFrom, prevTo := ws-we+ws, ws
	if shift != constant.ShiftCustom {
		prevFrom, prevTo = ws-dayMS, we-dayMS
	}
	prevRecs, err := repository.ListRecordsInRange(ctx, q, babyID, prevFrom, prevTo)
	if err != nil {
		return nil, err
	}
	prev, _ := Aggregate(prevRecs, AggregateOpts{From: prevFrom, To: prevTo})
	openTodos, err := repository.CountOpenTodos(ctx, q, babyID)
	if err != nil {
		return nil, err
	}
	names, err := memberNames(ctx, q, familyID)
	if err != nil {
		return nil, err
	}
	dateFrom, dateTo := clock.DateStr(time.UnixMilli(ws)), clock.DateStr(time.UnixMilli(we-1))

	planItems, done := []model.PlanBrief{}, 0
	if logs, err := repository.ListLogsForRange(ctx, q, babyID, dateFrom, dateTo); err == nil {
		for _, l := range logs {
			if l.DueAt < ws || l.DueAt >= we {
				continue
			}
			if l.Status == constant.LogDone || l.Status == constant.LogSkipped {
				done++
			}
			planItems = append(planItems, model.PlanBrief{Title: l.Title, TimeOfDay: l.TimeOfDay, Status: l.Status})
		}
	} else {
		return nil, err
	}
	sort.SliceStable(planItems, func(i, j int) bool { return planItems[i].TimeOfDay < planItems[j].TimeOfDay })

	briefs := []model.SessionBrief{}
	if sessions, err := repository.ListSessionsRange(ctx, q, familyID, babyID, "", dateFrom, dateTo, 100); err == nil {
		for _, ss := range sessions {
			if ss.DueAt < ws || ss.DueAt >= we {
				continue
			}
			briefs = append(briefs, model.SessionBrief{Name: ss.Name, StartTime: ss.StartTime,
				Sender: names.of(ss.SenderOpenid), Picker: names.of(ss.PickerOpenid)})
		}
	} else {
		return nil, err
	}

	summary, risks := Aggregate(recs, AggregateOpts{
		From: ws, To: we, OpenTodos: openTodos, CarePlanDone: done, CarePlanTotal: len(planItems),
		PrevAmount: prev.TotalAmount, NightOverlap: nightOverlap(ws, we), PlanItems: planItems, Sessions: briefs,
	})
	return &model.Handover{ID: clock.UUID(), FamilyID: familyID, BabyID: babyID, Shift: shift,
		WindowStart: ws, WindowEnd: we, Summary: summary, Risks: risks, CreatedBy: actor, CreatedAt: now}, nil
}

// GenerateHandover 生成交班卡（管理员 / 记录者）。班次结束后 cron 也会自动生成。
func (s *Service) GenerateHandover(ctx context.Context, openid, familyID, babyID string, in HandoverInput, key store.IdemKey) (any, error) {
	now := clock.Now()
	shift, ws, we, err := resolveWindow(in, now)
	if err != nil {
		return nil, err
	}
	res, err := s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder); err != nil {
			return store.Audit{}, nil, err
		}
		if _, err := requireBaby(ctx, tx, familyID, babyID); err != nil {
			return store.Audit{}, nil, err
		}
		h, err := s.buildHandover(ctx, tx, openid, familyID, babyID, shift, ws, we, now.UnixMilli())
		if err != nil {
			return store.Audit{}, nil, err
		}
		if err := repository.InsertHandover(ctx, tx, h); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: h.ID, Detail: map[string]any{
			"shift": shift, "windowStart": ws, "windowEnd": we, "risks": len(h.Risks),
		}}, &model.HandoverResult{HandoverID: h.ID, Summary: h.Summary, Risks: h.Risks}, nil
	})
	if err != nil {
		return nil, err
	}
	if r, ok := res.(*model.HandoverResult); ok {
		s.notifyHandover(ctx, familyID, babyID, r, openid)
	}
	return res, nil
}

// ListHandovers 交班卡列表。只读者只能看到当天最新的一张。
func (s *Service) ListHandovers(ctx context.Context, openid, familyID, babyID string, limit int) ([]model.Handover, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 100)
	if m.Role == constant.RoleViewer {
		limit = 1
	}
	list, err := repository.ListHandovers(ctx, s.db, familyID, babyID, limit)
	if err != nil {
		return nil, apperr.Wrap(err, "查询交班卡失败")
	}
	if m.Role == constant.RoleViewer && len(list) > 0 && clock.DateStr(time.UnixMilli(list[0].WindowStart)) != clock.Today() {
		list = nil
	}
	names, _ := memberNames(ctx, s.db, familyID)
	for i := range list {
		list[i].CreatedByName = names.of(list[i].CreatedBy)
	}
	return list, nil
}

// GetHandover 交班卡详情及其中的待办。
func (s *Service) GetHandover(ctx context.Context, openid, familyID, id string) (*model.HandoverDetail, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	h, err := repository.GetHandover(ctx, s.db, id)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && h.FamilyID != familyID) {
		return nil, apperr.NotFound("交班卡不存在")
	}
	if err != nil {
		return nil, apperr.Wrap(err, "查询交班卡失败")
	}
	if m.Role == constant.RoleViewer && clock.DateStr(time.UnixMilli(h.WindowStart)) != clock.Today() {
		return nil, apperr.Forbidden("只读成员仅可查看当日内容")
	}
	todos, err := repository.ListTodosByHandover(ctx, s.db, id)
	if err != nil {
		return nil, apperr.Wrap(err, "查询待办失败")
	}
	if m.Role == constant.RoleViewer {
		visible := []model.Todo{}
		for _, todo := range todos {
			if todo.AssigneeOpenid == openid && todo.Status != constant.TodoDone {
				visible = append(visible, todo)
			}
		}
		todos = visible
	}
	names, _ := memberNames(ctx, s.db, familyID)
	h.CreatedByName = names.of(h.CreatedBy)
	s.decorateTodos(todos, names)
	return &model.HandoverDetail{Handover: h, Todos: todos}, nil
}

// SettleLastShift 班次结束后，为所有在上一班次内有记录的宝宝生成交班卡（cron，幂等）。
func (s *Service) SettleLastShift(ctx context.Context, now time.Time) error {
	_, cs, _ := currentShiftAt(now)
	ws, we := cs.Add(-6*time.Hour).UnixMilli(), cs.UnixMilli()
	shift := shiftKeyOf(cs.Add(-6 * time.Hour))
	babies, err := repository.ListAllActiveBabies(ctx, s.db)
	if err != nil {
		return err
	}
	for i := range babies {
		b := babies[i]
		n, err := repository.CountRecordsInRange(ctx, s.db, b.ID, ws, we)
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		key := store.IdemKey{RequestID: fmt.Sprintf("cron-h-%d-%s", ws, b.ID), FamilyID: b.FamilyID,
			Actor: "system", Action: "handover.generate"}
		var result *model.Handover
		if _, _, err := s.idem.Run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
			h, err := s.buildHandover(ctx, tx, "system", b.FamilyID, b.ID, shift, ws, we, now.UnixMilli())
			if err != nil {
				return store.Audit{}, nil, err
			}
			if err := repository.InsertHandover(ctx, tx, h); err != nil {
				return store.Audit{}, nil, err
			}
			result = h
			return store.Audit{FamilyID: b.FamilyID, Target: h.ID, Detail: map[string]any{"shift": shift, "windowStart": ws}}, nil, nil
		}); err != nil {
			return err
		}
		if result != nil {
			s.notifyHandover(ctx, b.FamilyID, b.ID, &model.HandoverResult{Summary: result.Summary, Risks: result.Risks}, "system")
		}
	}
	return nil
}

// CurrentShift 当前班次信息（给前端对齐班次划分）。
func CurrentShift(now time.Time) model.ShiftInfo {
	sh, start, end := currentShiftAt(now)
	return model.ShiftInfo{Key: sh.Key, Label: sh.Label, WindowStart: start.UnixMilli(), WindowEnd: end.UnixMilli()}
}

// PrevShiftWindow 最近一个已结束班次的时间窗。
func PrevShiftWindow(now time.Time) model.ShiftInfo {
	_, cs, _ := currentShiftAt(now)
	start := cs.Add(-6 * time.Hour)
	return model.ShiftInfo{Key: shiftKeyOf(start), Label: shiftLabel(shiftKeyOf(start)),
		WindowStart: start.UnixMilli(), WindowEnd: cs.UnixMilli()}
}

func shiftLabel(key string) string {
	for _, sh := range constant.Shifts {
		if sh.Key == key {
			return sh.Label
		}
	}
	return ""
}
