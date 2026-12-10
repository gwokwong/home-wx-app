package service

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/constant"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
)

// ClassInput 创建/编辑兴趣班课程。课程名、地点、老师、费用、时间全部由用户填写；
// 后端不提供机构库、不校验课程真实性、不生成任何推荐。
type ClassInput struct {
	BabyID      string `json:"babyId"`
	Name        string `json:"name"`
	Location    string `json:"location"`
	Teacher     string `json:"teacher"`
	Contact     string `json:"contact"`
	Fee         int    `json:"fee"` // 单位：分
	FeeCycle    string `json:"feeCycle"`
	NextPayDate string `json:"nextPayDate"`
	Weekday     int    `json:"weekday"`
	StartTime   string `json:"startTime"`
	EndTime     string `json:"endTime"`
	StartDate   string `json:"startDate"`
	EndDate     string `json:"endDate"`
	Enabled     *bool  `json:"enabled"`
}

const (
	classNameMax        = 64
	classLocationMax    = 128
	classTeacherMax     = 64
	classContactMax     = 64
	maxFeeCents         = 10_000_000
	sessionNoteMax      = 512
	sessionRangeMaxDays = 62
	sessionListMax      = 500
	feeOverdueDays      = 30
)

// validateClassInput 校验课程输入并规范化。
func validateClassInput(in *ClassInput) error {
	var err error
	if in.BabyID == "" {
		return apperr.Invalid("请选择宝宝")
	}
	if in.Name, err = checkText(in.Name, "课程名", 1, classNameMax); err != nil {
		return err
	}
	if in.Location, err = optText(in.Location, "地点", classLocationMax); err != nil {
		return err
	}
	if in.Teacher, err = optText(in.Teacher, "老师", classTeacherMax); err != nil {
		return err
	}
	if in.Contact, err = optText(in.Contact, "联系方式", classContactMax); err != nil {
		return err
	}
	if in.Fee < 0 || in.Fee > maxFeeCents {
		return apperr.Invalid("费用金额无效")
	}
	in.FeeCycle = cleanText(in.FeeCycle)
	if in.FeeCycle != "" && !constant.FeeCycles[in.FeeCycle] {
		return apperr.Invalid("缴费周期无效")
	}
	if in.NextPayDate = cleanText(in.NextPayDate); in.NextPayDate != "" {
		if _, err := clock.ParseDate(in.NextPayDate); err != nil {
			return apperr.Invalid("下次缴费日期格式应为 YYYY-MM-DD")
		}
	}
	if in.Weekday < 1 || in.Weekday > 7 {
		return apperr.Invalid("星期需为 1–7（1=周一，7=周日）")
	}
	if err := clock.ValidateTime(in.StartTime); err != nil {
		return apperr.Invalid("上课时间格式应为 HH:mm")
	}
	if err := clock.ValidateTime(in.EndTime); err != nil {
		return apperr.Invalid("下课时间格式应为 HH:mm")
	}
	if in.EndTime <= in.StartTime {
		return apperr.Invalid("下课时间需晚于上课时间")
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
	return nil
}

// ensureSession 为课程在某日生成课时实例（幂等：一课一天一条），返回该实例。
func ensureSession(ctx context.Context, q store.DBTX, c *model.InterestClass, date string, now int64) (*model.ClassSession, error) {
	due, err := clock.DueAt(date, c.StartTime)
	if err != nil {
		return nil, err
	}
	sess := &model.ClassSession{ID: clock.UUID(), ClassID: c.ID, FamilyID: c.FamilyID, BabyID: c.BabyID,
		DueDate: date, DueAt: due, Status: constant.SessionPending, CreatedAt: now}
	if _, err := repository.InsertSessionIgnore(ctx, q, sess); err != nil {
		return nil, err
	}
	return repository.GetSessionByClassDate(ctx, q, c.ID, date)
}

// canManageClass 当前用户能否管理课程：管理员全部可管；记录者只能管自己创建的。
func canManageClass(c *model.InterestClass, role, openid string) bool {
	return role == constant.RoleAdmin || c.CreatedBy == openid
}

// decorateClasses 补全称呼与「能否管理」。
func decorateClasses(list []model.InterestClass, names nameMap, role, openid string) {
	for i := range list {
		list[i].CreatedByName = names.of(list[i].CreatedBy)
		list[i].CanManage = canManageClass(&list[i], role, openid)
	}
}

// decorateSessions 补全称呼，并把作品图路径换成签名 URL。
func (s *Service) decorateSessions(list []model.ClassSession, names nameMap) {
	for i := range list {
		ss := &list[i]
		ss.SenderName = names.of(ss.SenderOpenid)
		ss.PickerName = names.of(ss.PickerOpenid)
		ss.DoneByName = names.of(ss.DoneBy)
		urls := make([]string, 0, len(ss.WorkImages))
		for _, p := range ss.WorkImages {
			if u := s.signFile(ss.FamilyID, p); u != "" {
				urls = append(urls, u)
			}
		}
		ss.WorkImages = urls
	}
}

// CreateClass 新建课程（管理员 / 记录者）。若今天命中星期规则，立即生成当日课时实例。
func (s *Service) CreateClass(ctx context.Context, openid string, key store.IdemKey, familyID string, in ClassInput) (any, error) {
	if err := validateClassInput(&in); err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, in.Name, in.Location, in.Teacher); err != nil {
		return nil, err
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if _, err := requireBaby(ctx, tx, familyID, in.BabyID); err != nil {
			return store.Audit{}, nil, err
		}
		now := clock.NowMS()
		c := &model.InterestClass{ID: clock.UUID(), FamilyID: familyID, BabyID: in.BabyID, Name: in.Name,
			Location: in.Location, Teacher: in.Teacher, Contact: in.Contact, Fee: in.Fee, FeeCycle: in.FeeCycle,
			NextPayDate: in.NextPayDate, Weekday: in.Weekday, StartTime: in.StartTime, EndTime: in.EndTime,
			StartDate: in.StartDate, EndDate: in.EndDate, Enabled: true, CreatedBy: openid, CreatedAt: now, UpdatedAt: now}
		if in.Enabled != nil {
			c.Enabled = *in.Enabled
		}
		if err := repository.InsertClass(ctx, tx, c); err != nil {
			return store.Audit{}, nil, err
		}
		res := map[string]any{"class": *c, "todaySessionId": ""}
		if c.Enabled {
			if today := clock.Today(); classHitsToday(c, today) {
				if sess, err := ensureSession(ctx, tx, c, today, now); err == nil && sess != nil {
					res["todaySessionId"] = sess.ID
				}
			}
		}
		names, _ := memberNames(ctx, tx, familyID)
		out := *c
		decorateClasses([]model.InterestClass{out}, names, m.Role, openid)
		res["class"] = out
		return store.Audit{FamilyID: familyID, Target: c.ID, Detail: map[string]any{"name": c.Name, "weekday": c.Weekday}}, res, nil
	})
}

// classHitsToday 课程在今天是否处于有效期内且星期命中。
func classHitsToday(c *model.InterestClass, today string) bool {
	wd, err := clock.Weekday(today)
	if err != nil || c.Weekday != wd || c.StartDate > today || (c.EndDate != "" && c.EndDate < today) {
		return false
	}
	return true
}

// UpdateClass 编辑/暂停/恢复课程（管理员或创建该课程的记录者）。
func (s *Service) UpdateClass(ctx context.Context, openid string, key store.IdemKey, familyID, classID string, in ClassInput) (any, error) {
	if err := validateClassInput(&in); err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, in.Name, in.Location, in.Teacher); err != nil {
		return nil, err
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		c, err := repository.GetClass(ctx, tx, classID)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && c.FamilyID != familyID) {
			return store.Audit{}, nil, apperr.NotFound("课程不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !canManageClass(c, m.Role, openid) {
			return store.Audit{}, nil, apperr.Forbidden("只能管理自己创建的课程")
		}
		if _, err := requireBaby(ctx, tx, familyID, in.BabyID); err != nil {
			return store.Audit{}, nil, err
		}
		enabled := c.Enabled
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		if c.BabyID != in.BabyID {
			return store.Audit{}, nil, apperr.Invalid("课程不能迁移到另一位宝宝")
		}
		c.BabyID, c.Name, c.Location, c.Teacher, c.Contact = in.BabyID, in.Name, in.Location, in.Teacher, in.Contact
		c.Fee, c.FeeCycle, c.NextPayDate = in.Fee, in.FeeCycle, in.NextPayDate
		c.Weekday, c.StartTime, c.EndTime, c.StartDate, c.EndDate = in.Weekday, in.StartTime, in.EndTime, in.StartDate, in.EndDate
		c.Enabled, c.UpdatedAt = enabled, clock.NowMS()
		if err := repository.UpdateClass(ctx, tx, c); err != nil {
			return store.Audit{}, nil, err
		}
		today := clock.Today()
		if !classHitsToday(c, today) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM class_sessions WHERE class_id=? AND due_date=? AND status='pending'`, c.ID, today); err != nil {
				return store.Audit{}, nil, err
			}
		} else {
			due, _ := clock.DueAt(today, c.StartTime)
			if _, err := tx.ExecContext(ctx, `UPDATE class_sessions SET due_at=?, reminded_at=NULL WHERE class_id=? AND due_date=? AND status='pending' AND due_at<>?`, due, c.ID, today, due); err != nil {
				return store.Audit{}, nil, err
			}
		}
		res := map[string]any{"class": *c, "todaySessionId": ""}
		if c.Enabled && classHitsToday(c, today) {
			sess, err := ensureSession(ctx, tx, c, today, clock.NowMS())
			if err != nil {
				return store.Audit{}, nil, err
			}
			res["todaySessionId"] = sess.ID
		}
		names, _ := memberNames(ctx, tx, familyID)
		out := *c
		decorateClasses([]model.InterestClass{out}, names, m.Role, openid)
		res["class"] = out
		return store.Audit{FamilyID: familyID, Target: c.ID, Detail: map[string]any{"name": c.Name, "enabled": c.Enabled}}, res, nil
	})
}

// DeleteClass 删除课程（软删）。历史课时记录保留可查，首页不再显示。
func (s *Service) DeleteClass(ctx context.Context, openid string, key store.IdemKey, familyID, classID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		c, err := repository.GetClass(ctx, tx, classID)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && c.FamilyID != familyID) {
			return store.Audit{}, nil, apperr.NotFound("课程不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !canManageClass(c, m.Role, openid) {
			return store.Audit{}, nil, apperr.Forbidden("只能管理自己创建的课程")
		}
		if err := repository.SoftDeleteClass(ctx, tx, c.ID, clock.NowMS()); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: c.ID, Detail: map[string]any{"name": c.Name}}, &model.Ack{OK: true}, nil
	})
}

// ListClasses 课程表（所有有效成员可读）。
func (s *Service) ListClasses(ctx context.Context, openid, familyID, babyID string) ([]model.InterestClass, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	if m.Role == constant.RoleViewer {
		return nil, apperr.Forbidden("只读成员仅可查看今日安排")
	}
	if babyID != "" {
		if _, err := requireBaby(ctx, s.db, familyID, babyID); err != nil {
			return nil, err
		}
	}
	list, err := repository.ListClasses(ctx, s.db, familyID, babyID)
	if err != nil {
		return nil, apperr.Wrap(err, "查询课程失败")
	}
	names, _ := memberNames(ctx, s.db, familyID)
	decorateClasses(list, names, m.Role, openid)
	return list, nil
}

// ensureTodaySessions 为某宝宝今天命中星期规则的启用课程补生成课时实例（幂等）。
func ensureTodaySessions(ctx context.Context, q store.DBTX, familyID, babyID, today string, now int64) error {
	classes, err := repository.ListClasses(ctx, q, familyID, babyID)
	if err != nil {
		return err
	}
	for _, c := range classes {
		if !c.Enabled || !classHitsToday(&c, today) {
			continue
		}
		if _, err := ensureSession(ctx, q, &c, today, now); err != nil {
			return err
		}
	}
	return nil
}

// feeRemindersFor 费用提醒：下次缴费日在 [今天-30 天, 今天+3 天] 的启用课程。数据由用户自填，仅提醒不代收。
func feeRemindersFor(ctx context.Context, q store.DBTX, familyID, babyID, today string) ([]model.FeeReminder, error) {
	classes, err := repository.ListClasses(ctx, q, familyID, babyID)
	if err != nil {
		return nil, err
	}
	out := []model.FeeReminder{}
	todayNum := clock.DayNumber(mustDate(today))
	for _, c := range classes {
		if !c.Enabled || c.NextPayDate == "" || (c.EndDate != "" && c.EndDate < today) {
			continue
		}
		pay, err := clock.ParseDate(c.NextPayDate)
		if err != nil {
			continue
		}
		days := int(clock.DayNumber(pay) - todayNum)
		if days < -feeOverdueDays || days > constant.FeeRemindAheadDays {
			continue
		}
		out = append(out, model.FeeReminder{ClassID: c.ID, Name: c.Name, NextPayDate: c.NextPayDate, Fee: c.Fee, DaysLeft: days})
	}
	return out, nil
}

// DaySessions 某日课时与接送安排。只读成员只能查看当天，且不展示费用提醒。
func (s *Service) DaySessions(ctx context.Context, openid, familyID, babyID, date string) (*model.DaySessions, error) {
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
		return nil, apperr.Forbidden("只读成员仅可查看当日安排")
	}
	if date == today {
		if err := ensureTodaySessions(ctx, s.db, familyID, babyID, today, clock.NowMS()); err != nil {
			return nil, apperr.Wrap(err, "生成今日课时失败")
		}
	}
	items, err := repository.ListSessionsForDay(ctx, s.db, familyID, babyID, date)
	if err != nil {
		return nil, apperr.Wrap(err, "查询课时失败")
	}
	names, _ := memberNames(ctx, s.db, familyID)
	s.decorateSessions(items, names)
	out := &model.DaySessions{Items: items, FeeReminders: []model.FeeReminder{}}
	if m.Role != constant.RoleViewer {
		if out.FeeReminders, err = feeRemindersFor(ctx, s.db, familyID, babyID, today); err != nil {
			return nil, apperr.Wrap(err, "查询费用提醒失败")
		}
	}
	return out, nil
}

// ListSessions 课时历史（按课程或按宝宝、日期区间），用于成长记录时间线与按周查看。
func (s *Service) ListSessions(ctx context.Context, openid, familyID, babyID, classID, from, to string, limit int) ([]model.ClassSession, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	if m.Role == constant.RoleViewer {
		return nil, apperr.Forbidden("只读成员仅可查看当日安排")
	}
	today := clock.Today()
	if to == "" {
		to = today
	}
	if _, err := clock.ParseDate(to); err != nil {
		return nil, apperr.Invalid("结束日期格式应为 YYYY-MM-DD")
	}
	if from == "" {
		from = clock.AddDays(to, -(sessionRangeMaxDays / 2))
	}
	if _, err := clock.ParseDate(from); err != nil {
		return nil, apperr.Invalid("开始日期格式应为 YYYY-MM-DD")
	}
	if from > to {
		return nil, apperr.Invalid("开始日期不能晚于结束日期")
	}
	if clock.DayNumber(mustDate(to))-clock.DayNumber(mustDate(from)) > sessionRangeMaxDays {
		return nil, apperr.Invalid("单次最多查询 %d 天", sessionRangeMaxDays)
	}
	if babyID != "" {
		if _, err := requireBaby(ctx, s.db, familyID, babyID); err != nil {
			return nil, err
		}
	}
	if classID != "" {
		c, err := repository.GetClass(ctx, s.db, classID)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && c.FamilyID != familyID) {
			return nil, apperr.NotFound("课程不存在")
		}
		if err != nil {
			return nil, apperr.Wrap(err, "查询课程失败")
		}
	}
	if limit <= 0 || limit > sessionListMax {
		limit = sessionListMax
	}
	list, err := repository.ListSessionsRange(ctx, s.db, familyID, babyID, classID, from, to, limit)
	if err != nil {
		return nil, apperr.Wrap(err, "查询课时失败")
	}
	names, _ := memberNames(ctx, s.db, familyID)
	s.decorateSessions(list, names)
	return list, nil
}

func mustDate(date string) (t time.Time) {
	t, _ = clock.ParseDate(date)
	return t
}

// sessionFor 取课时实例并校验归属与可操作角色。
func (s *Service) sessionFor(ctx context.Context, q store.DBTX, openid, familyID, sessionID string) (*model.Member, *model.ClassSession, error) {
	m, err := s.requireMember(ctx, q, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
	if err != nil {
		return nil, nil, err
	}
	ss, err := repository.GetSession(ctx, q, sessionID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && ss.FamilyID != familyID) {
		return nil, nil, apperr.NotFound("课时不存在")
	}
	if err != nil {
		return nil, nil, apperr.Wrap(err, "查询课时失败")
	}
	return m, ss, nil
}

// Pickup 认领「谁送 / 谁接」，认领即留痕；cancel=true 取消（只能取消自己的认领，管理员可取消任何人的）。
func (s *Service) Pickup(ctx context.Context, openid string, key store.IdemKey, familyID, sessionID, typ string, cancel bool) (any, error) {
	if typ != constant.PickupSend && typ != constant.PickupPick {
		return nil, apperr.Invalid("接送类型无效")
	}
	column, label := "picker_openid", "接"
	if typ == constant.PickupSend {
		column, label = "sender_openid", "送"
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, ss, err := s.sessionFor(ctx, tx, openid, familyID, sessionID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		var locked string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM class_sessions WHERE id=? FOR UPDATE`, ss.ID).Scan(&locked); err != nil {
			return store.Audit{}, nil, err
		}
		ss, err = repository.GetSession(ctx, tx, ss.ID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		current := ss.PickerOpenid
		if typ == constant.PickupSend {
			current = ss.SenderOpenid
		}
		if !cancel && current != "" && current != openid {
			return store.Audit{}, nil, apperr.Conflict("已有家人认领")
		}
		var value any
		action := "claim"
		if cancel {
			cur := ss.PickerOpenid
			if typ == constant.PickupSend {
				cur = ss.SenderOpenid
			}
			if cur != openid && m.Role != constant.RoleAdmin {
				return store.Audit{}, nil, apperr.Forbidden("只能取消自己的认领")
			}
			action = "cancel"
		} else {
			value = openid
		}
		if _, err := repository.SetSessionPickup(ctx, tx, ss.ID, column, value); err != nil {
			return store.Audit{}, nil, err
		}
		fresh, err := repository.GetSession(ctx, tx, ss.ID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		names, _ := memberNames(ctx, tx, familyID)
		out := []model.ClassSession{*fresh}
		s.decorateSessions(out, names)
		return store.Audit{FamilyID: familyID, Target: ss.ID, Detail: map[string]any{"type": typ, "action": action}},
			map[string]any{"session": out[0], "label": label}, nil
	})
}

// RecordSession 记录到课 / 请假 / 缺勤，可附一句「本节课学了什么」与作品图。
// 课时记录原样存储与展示，后端不做任何评价、打分或评级处理。
func (s *Service) RecordSession(ctx context.Context, openid string, key store.IdemKey, familyID, sessionID, status, note string, images []string) (any, error) {
	switch status {
	case constant.SessionAttended, constant.SessionLeave, constant.SessionAbsent:
	default:
		return nil, apperr.Invalid("课时状态无效")
	}
	note, err := optText(note, "课堂记录", sessionNoteMax)
	if err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, note); err != nil {
		return nil, err
	}
	if len(images) > constant.MaxWorkImages {
		return nil, apperr.Invalid("作品图最多 %d 张", constant.MaxWorkImages)
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, ss, err := s.sessionFor(ctx, tx, openid, familyID, sessionID); err != nil {
			return store.Audit{}, nil, err
		} else {
			// 作品图必须属于本家庭的存储目录
			paths := make([]string, 0, len(images))
			for _, u := range images {
				p, err := normalizeFile(familyID, u)
				if err != nil {
					return store.Audit{}, nil, err
				}
				if p != "" {
					if _, err := os.Stat(filepath.Join(s.cfg.Upload.Dir, familyID, strings.TrimPrefix(p, "/files/"+familyID+"/"))); err != nil {
						return store.Audit{}, nil, apperr.Invalid("作品图不存在，请重新上传")
					}
					paths = append(paths, p)
				}
			}
			ss.Status, ss.Note, ss.WorkImages = status, note, paths
			ss.DoneBy, ss.DoneAt = openid, clock.NowMS()
			if _, err := repository.UpdateSessionRecord(ctx, tx, ss); err != nil {
				return store.Audit{}, nil, err
			}
			fresh, err := repository.GetSession(ctx, tx, ss.ID)
			if err != nil {
				return store.Audit{}, nil, err
			}
			names, _ := memberNames(ctx, tx, familyID)
			out := []model.ClassSession{*fresh}
			s.decorateSessions(out, names)
			return store.Audit{FamilyID: familyID, Target: ss.ID, Detail: map[string]any{
				"status": status, "hasNote": note != "", "hasWork": len(paths) > 0,
			}}, out[0], nil
		}
	})
}

// FeeReminders 缴费提醒（cron 每日 08:00）：对 3 天内到期的课程，用已攒额度提醒管理员。
// 每个缴费日只提醒一次；无额度则静默跳过。
func (s *Service) FeeReminders(ctx context.Context) error {
	today := clock.Today()
	classes, err := repository.ListFeeDueClasses(ctx, s.db, today, clock.AddDays(today, constant.FeeRemindAheadDays))
	if err != nil {
		return err
	}
	for _, c := range classes {
		key := "fee_remind_" + c.ID
		last, _, err := repository.GetConfig(ctx, s.db, key)
		if err != nil {
			return err
		}
		if last == c.NextPayDate {
			continue
		}
		admins, err := adminOpenids(ctx, s.db, c.FamilyID)
		if err != nil {
			return err
		}
		s.notify(ctx, "class", admins, map[string]string{"title": c.Name, "time": c.NextPayDate, "content": "缴费日期将到"}, "pages/classes/index")
		if err = repository.SetConfig(ctx, s.db, key, c.NextPayDate, clock.NowMS()); err != nil {
			return err
		}
	}
	return nil
}
