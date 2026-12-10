package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"familyhandover/internal/clock"

	"familyhandover/internal/model"
)

// =============================================================
// 照护计划与当日实例
// =============================================================

const planCols = `p.id, p.family_id, p.baby_id, p.title, p.note, TIME_FORMAT(p.time_of_day,'%H:%i'), ` +
	`p.repeat_rule, DATE_FORMAT(p.start_date,'%Y-%m-%d'), DATE_FORMAT(p.end_date,'%Y-%m-%d'), ` +
	`p.assignee_openid, p.enabled, p.created_by, p.created_at, p.updated_at`

func scanPlan(sc rowScanner) (*model.CarePlan, error) {
	var p model.CarePlan
	var note, end, assignee sql.NullString
	var rule []byte
	if err := sc.Scan(&p.ID, &p.FamilyID, &p.BabyID, &p.Title, &note, &p.TimeOfDay, &rule,
		&p.StartDate, &end, &assignee, &p.Enabled, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.Note, p.EndDate, p.AssigneeOpenid = note.String, end.String, assignee.String
	if len(rule) > 0 {
		p.RepeatRule = json.RawMessage(rule)
	} else {
		p.RepeatRule = json.RawMessage(`{}`)
	}
	return &p, nil
}

// GetPlan 读取计划（含已软删，用于保留历史实例的标题）。
func GetPlan(ctx context.Context, q DBTX, id string) (*model.CarePlan, error) {
	p, err := scanPlan(q.QueryRowContext(ctx,
		`SELECT `+planCols+` FROM care_plans p WHERE p.id=?`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return p, err
}

// ListPlans 家庭（可再按宝宝）的未删除计划，按执行时间排序。
func ListPlans(ctx context.Context, q DBTX, familyID, babyID string) ([]model.CarePlan, error) {
	query := `SELECT ` + planCols + ` FROM care_plans p WHERE p.family_id=? AND p.is_deleted=0`
	args := []any{familyID}
	if babyID != "" {
		query += ` AND p.baby_id=?`
		args = append(args, babyID)
	}
	query += ` ORDER BY p.time_of_day, p.created_at, p.id`
	return queryPlans(ctx, q, query, args...)
}

// ListActivePlansOnDate 某日处于有效期内的启用计划。
func ListActivePlansOnDate(ctx context.Context, q DBTX, date string) ([]model.CarePlan, error) {
	return queryPlans(ctx, q, `SELECT `+planCols+` FROM care_plans p
		WHERE p.enabled=1 AND p.is_deleted=0 AND p.family_id IN (SELECT id FROM families WHERE status='active')
		  AND p.baby_id IN (SELECT id FROM babies WHERE is_deleted=0) AND p.start_date <= ? AND (p.end_date IS NULL OR p.end_date >= ?)
		ORDER BY p.created_at, p.id`, date, date)
}

func queryPlans(ctx context.Context, q DBTX, query string, args ...any) ([]model.CarePlan, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.CarePlan{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// InsertPlan 新建计划。
func InsertPlan(ctx context.Context, q DBTX, p *model.CarePlan) error {
	rule, err := JSONArg(p.RepeatRule)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `
		INSERT INTO care_plans (id, family_id, baby_id, title, note, time_of_day, repeat_rule, start_date, end_date, assignee_openid, enabled, created_by, created_at, updated_at, is_deleted)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
		p.ID, p.FamilyID, p.BabyID, p.Title, StrPtr(p.Note), p.TimeOfDay+":00", rule,
		p.StartDate, StrPtr(p.EndDate), StrPtr(p.AssigneeOpenid), p.Enabled, p.CreatedBy, p.CreatedAt, p.UpdatedAt)
	return err
}

// UpdatePlan 覆盖计划的可编辑字段。
func UpdatePlan(ctx context.Context, q DBTX, p *model.CarePlan) error {
	rule, err := JSONArg(p.RepeatRule)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `
		UPDATE care_plans SET title=?, note=?, time_of_day=?, repeat_rule=?, start_date=?, end_date=?,
			assignee_openid=?, enabled=?, updated_at=? WHERE id=?`,
		p.Title, StrPtr(p.Note), p.TimeOfDay+":00", rule, p.StartDate, StrPtr(p.EndDate),
		StrPtr(p.AssigneeOpenid), p.Enabled, p.UpdatedAt, p.ID)
	return err
}

// SoftDeletePlan 软删计划；历史完成记录保留。
func SoftDeletePlan(ctx context.Context, q DBTX, id string, now int64) error {
	_, err := q.ExecContext(ctx, `UPDATE care_plans SET is_deleted=1, enabled=0, updated_at=? WHERE id=?`, now, id)
	return err
}

// ---------- 实例 ----------

const logCols = `l.id, l.plan_id, l.family_id, l.baby_id, DATE_FORMAT(l.due_date,'%Y-%m-%d'), l.due_at, l.status, ` +
	`l.done_by, l.done_at, l.note, l.created_at, l.reminded_at, p.title, p.note, TIME_FORMAT(p.time_of_day,'%H:%i'), p.assignee_openid`

const logJoin = ` FROM care_plan_logs l JOIN care_plans p ON p.id = l.plan_id `

func scanLog(sc rowScanner) (*model.CarePlanLog, error) {
	var l model.CarePlanLog
	var doneBy, note, planNote, assignee sql.NullString
	var doneAt, remindedAt sql.NullInt64
	if err := sc.Scan(&l.ID, &l.PlanID, &l.FamilyID, &l.BabyID, &l.DueDate, &l.DueAt, &l.Status,
		&doneBy, &doneAt, &note, &l.CreatedAt, &remindedAt,
		&l.Title, &planNote, &l.TimeOfDay, &assignee); err != nil {
		return nil, err
	}
	l.DoneBy, l.DoneAt, l.Note, l.RemindedAt = doneBy.String, doneAt.Int64, note.String, remindedAt.Int64
	l.PlanNote, l.AssigneeOpenid = planNote.String, assignee.String
	return &l, nil
}

func queryLogs(ctx context.Context, q DBTX, where string, args ...any) ([]model.CarePlanLog, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+logCols+logJoin+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.CarePlanLog{}
	for rows.Next() {
		l, err := scanLog(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

// GetLog 读取实例。
func GetLog(ctx context.Context, q DBTX, id string) (*model.CarePlanLog, error) {
	logs, err := queryLogs(ctx, q, `WHERE l.id=?`, id)
	if err != nil {
		return nil, err
	}
	if len(logs) == 0 {
		return nil, ErrNotFound
	}
	return &logs[0], nil
}

// GetLogByPlanDate 读取某计划某日的实例。
func GetLogByPlanDate(ctx context.Context, q DBTX, planID, dueDate string) (*model.CarePlanLog, error) {
	logs, err := queryLogs(ctx, q, `WHERE l.plan_id=? AND l.due_date=?`, planID, dueDate)
	if err != nil {
		return nil, err
	}
	if len(logs) == 0 {
		return nil, ErrNotFound
	}
	return &logs[0], nil
}

// ListLogsForDay 某宝宝某日的清单（已删除计划的实例不展示），按执行时间排序。
func ListLogsForDay(ctx context.Context, q DBTX, familyID, babyID, date string) ([]model.CarePlanLog, error) {
	return queryLogs(ctx, q, `WHERE l.family_id=? AND l.baby_id=? AND l.due_date=? AND ((l.due_date=? AND p.is_deleted=0 AND p.enabled=1) OR (l.due_date<>?))
 ORDER BY p.time_of_day, l.created_at, l.id`, familyID, babyID, date, clock.Today(), clock.Today())
}

// ListLogsForRange 某宝宝日期区间内的实例。
func ListLogsForRange(ctx context.Context, q DBTX, babyID, from, to string) ([]model.CarePlanLog, error) {
	return queryLogs(ctx, q, `WHERE l.baby_id=? AND l.due_date >= ? AND l.due_date <= ? ORDER BY l.due_at, l.id`, babyID, from, to)
}

// ListLogsForPlanFrom 某计划自某日起的全部实例（改期后同步到期时间用）。
func ListLogsForPlanFrom(ctx context.Context, q DBTX, planID, from string) ([]model.CarePlanLog, error) {
	return queryLogs(ctx, q, `WHERE l.plan_id=? AND l.due_date >= ? ORDER BY l.due_date`, planID, from)
}

// InsertLogIgnore 幂等写入当日实例；返回是否为新建。
func InsertLogIgnore(ctx context.Context, q DBTX, l *model.CarePlanLog) (bool, error) {
	res, err := q.ExecContext(ctx, `
		INSERT IGNORE INTO care_plan_logs (id, plan_id, family_id, baby_id, due_date, due_at, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 'pending', ?)`,
		l.ID, l.PlanID, l.FamilyID, l.BabyID, l.DueDate, l.DueAt, l.CreatedAt)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// UpdateLogStatus 在给定前置状态下更新实例状态与留痕；返回是否更新成功。
func UpdateLogStatus(ctx context.Context, q DBTX, id, status, doneBy string, doneAt int64, note *string, from ...string) (bool, error) {
	query := `UPDATE care_plan_logs SET status=?, done_by=?, done_at=?, note=? WHERE id=? AND status IN (` +
		placeholders(len(from)) + `)`
	args := []any{status, StrPtr(doneBy), I64Ptr(doneAt), note, id}
	for _, s := range from {
		args = append(args, s)
	}
	return affected(ctx, q, query, args...)
}

// ReopenLog 把已完成/已跳过的实例恢复为待完成。
func ReopenLog(ctx context.Context, q DBTX, id string) (bool, error) {
	return affected(ctx, q, `UPDATE care_plan_logs SET status='pending', done_by=NULL, done_at=NULL, note=NULL
		WHERE id=? AND status IN ('done','skipped')`, id)
}

// SetLogDueAt 计划改期后同步当日及以后实例的到期时间。
func SetLogDueAt(ctx context.Context, q DBTX, id string, dueAt int64) error {
	_, err := q.ExecContext(ctx, `UPDATE care_plan_logs SET due_at=?, reminded_at=NULL WHERE id=?`, dueAt, id)
	return err
}

// MarkLogsOverdue 把到期的待完成实例标记为逾期（仅改状态，不做任何判断或建议）。
func MarkLogsOverdue(ctx context.Context, db DBTX, now, graceMS, toleranceMS int64) (int64, error) {
	res, err := db.ExecContext(ctx, `
		UPDATE care_plan_logs SET status='overdue'
		WHERE status='pending' AND due_at + ? < ? AND created_at < due_at + ?`, graceMS, now, toleranceMS)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListDueLogs 到点待提醒的实例：未完成、未提醒过、到期时间在 [from, to] 内。
func ListDueLogs(ctx context.Context, db DBTX, from, to int64) ([]model.DueItem, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT l.id, l.family_id, l.baby_id, b.name, p.title, p.assignee_openid, l.due_at, l.created_at
		FROM care_plan_logs l
		JOIN care_plans p ON p.id = l.plan_id
		JOIN babies b ON b.id = l.baby_id
		WHERE l.status='pending' AND l.reminded_at IS NULL AND l.due_at <= ? AND l.due_at >= ?
		  AND p.enabled=1 AND p.is_deleted=0 AND b.is_deleted=0
		  AND l.family_id IN (SELECT id FROM families WHERE status='active')
		ORDER BY l.due_at LIMIT 500`, to, from)
	if err != nil {
		return nil, err
	}
	return scanDueItems(rows, "plan")
}

// MarkLogsReminded 记录已提醒，保证每个实例每天最多一条。
func MarkLogsReminded(ctx context.Context, db DBTX, ids []string, now int64) error {
	if len(ids) == 0 {
		return nil
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, now)
	for _, id := range ids {
		args = append(args, id)
	}
	_, err := db.ExecContext(ctx, `UPDATE care_plan_logs SET reminded_at=? WHERE id IN (`+
		placeholders(len(ids))+`)`, args...)
	return err
}

// LogStats 日期区间内各状态的实例数。
func LogStats(ctx context.Context, q DBTX, babyID, from, to string) (map[string]int, error) {
	return statsByStatus(ctx, q, `SELECT status, COUNT(*) FROM care_plan_logs
		WHERE baby_id=? AND due_date >= ? AND due_date <= ? GROUP BY status`, babyID, from, to)
}

// =============================================================
// 兴趣班课程与课时
// =============================================================

const classCols = `c.id, c.family_id, c.baby_id, c.name, c.location, c.teacher, c.contact, c.fee, c.fee_cycle, ` +
	`DATE_FORMAT(c.next_pay_date,'%Y-%m-%d'), c.weekday, TIME_FORMAT(c.start_time,'%H:%i'), TIME_FORMAT(c.end_time,'%H:%i'), ` +
	`DATE_FORMAT(c.start_date,'%Y-%m-%d'), DATE_FORMAT(c.end_date,'%Y-%m-%d'), c.enabled, c.created_by, c.created_at, c.updated_at`

func scanClass(sc rowScanner) (*model.InterestClass, error) {
	var c model.InterestClass
	var location, teacher, contact, feeCycle, nextPay, end sql.NullString
	var fee sql.NullInt64
	if err := sc.Scan(&c.ID, &c.FamilyID, &c.BabyID, &c.Name, &location, &teacher, &contact, &fee, &feeCycle,
		&nextPay, &c.Weekday, &c.StartTime, &c.EndTime, &c.StartDate, &end,
		&c.Enabled, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Location, c.Teacher, c.Contact = location.String, teacher.String, contact.String
	c.Fee, c.FeeCycle, c.NextPayDate, c.EndDate = int(fee.Int64), feeCycle.String, nextPay.String, end.String
	return &c, nil
}

func queryClasses(ctx context.Context, q DBTX, query string, args ...any) ([]model.InterestClass, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.InterestClass{}
	for rows.Next() {
		c, err := scanClass(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// GetClass 读取课程。
func GetClass(ctx context.Context, q DBTX, id string) (*model.InterestClass, error) {
	list, err := queryClasses(ctx, q, `SELECT `+classCols+` FROM interest_classes c WHERE c.id=?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// ListClasses 家庭（可再按宝宝）的未删除课程，按星期与开始时间排序。
func ListClasses(ctx context.Context, q DBTX, familyID, babyID string) ([]model.InterestClass, error) {
	query := `SELECT ` + classCols + ` FROM interest_classes c WHERE c.family_id=? AND c.is_deleted=0`
	args := []any{familyID}
	if babyID != "" {
		query += ` AND c.baby_id=?`
		args = append(args, babyID)
	}
	query += ` ORDER BY c.weekday, c.start_time, c.created_at`
	return queryClasses(ctx, q, query, args...)
}

// ListActiveClassesOnDate 某日处于有效期内、且星期命中的启用课程。
func ListActiveClassesOnDate(ctx context.Context, q DBTX, date string, weekday int) ([]model.InterestClass, error) {
	return queryClasses(ctx, q, `SELECT `+classCols+` FROM interest_classes c
		WHERE c.enabled=1 AND c.is_deleted=0 AND c.family_id IN (SELECT id FROM families WHERE status='active') AND c.weekday=?
		  AND c.baby_id IN (SELECT id FROM babies WHERE is_deleted=0)
		  AND c.start_date <= ? AND (c.end_date IS NULL OR c.end_date >= ?)
		ORDER BY c.created_at, c.id`, weekday, date, date)
}

// ListFeeDueClasses 下次缴费日落在 [from, to] 的启用课程。
func ListFeeDueClasses(ctx context.Context, db DBTX, from, to string) ([]model.InterestClass, error) {
	return queryClasses(ctx, db, `SELECT `+classCols+` FROM interest_classes c
		WHERE c.enabled=1 AND c.is_deleted=0 AND c.next_pay_date IS NOT NULL
		  AND c.family_id IN (SELECT id FROM families WHERE status='active')
		  AND c.baby_id IN (SELECT id FROM babies WHERE is_deleted=0)
		  AND c.next_pay_date >= ? AND c.next_pay_date <= ?
		ORDER BY c.next_pay_date, c.id`, from, to)
}

// InsertClass 新建课程。
func InsertClass(ctx context.Context, q DBTX, c *model.InterestClass) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO interest_classes (id, family_id, baby_id, name, location, teacher, contact, fee, fee_cycle, next_pay_date,
			weekday, start_time, end_time, start_date, end_date, enabled, created_by, created_at, updated_at, is_deleted)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
		c.ID, c.FamilyID, c.BabyID, c.Name, StrPtr(c.Location), StrPtr(c.Teacher), StrPtr(c.Contact),
		I64Ptr(int64(c.Fee)), StrPtr(c.FeeCycle), StrPtr(c.NextPayDate),
		c.Weekday, c.StartTime+":00", c.EndTime+":00", c.StartDate, StrPtr(c.EndDate),
		c.Enabled, c.CreatedBy, c.CreatedAt, c.UpdatedAt)
	return err
}

// UpdateClass 覆盖课程的可编辑字段。
func UpdateClass(ctx context.Context, q DBTX, c *model.InterestClass) error {
	_, err := q.ExecContext(ctx, `
		UPDATE interest_classes SET name=?, location=?, teacher=?, contact=?, fee=?, fee_cycle=?, next_pay_date=?,
			weekday=?, start_time=?, end_time=?, start_date=?, end_date=?, enabled=?, updated_at=?
		WHERE id=?`,
		c.Name, StrPtr(c.Location), StrPtr(c.Teacher), StrPtr(c.Contact),
		I64Ptr(int64(c.Fee)), StrPtr(c.FeeCycle), StrPtr(c.NextPayDate),
		c.Weekday, c.StartTime+":00", c.EndTime+":00", c.StartDate, StrPtr(c.EndDate),
		c.Enabled, c.UpdatedAt, c.ID)
	return err
}

// SoftDeleteClass 软删课程；历史课时记录保留。
func SoftDeleteClass(ctx context.Context, q DBTX, id string, now int64) error {
	_, err := q.ExecContext(ctx, `UPDATE interest_classes SET is_deleted=1, enabled=0, updated_at=? WHERE id=?`, now, id)
	return err
}

// SetClassRemindedPayDate 记录已就哪个缴费日提醒过。
func SetClassRemindedPayDate(ctx context.Context, q DBTX, id, date string) error {
	_, err := q.ExecContext(ctx, `UPDATE interest_classes SET reminded_pay_date=? WHERE id=?`, StrPtr(date), id)
	return err
}

// ---------- 课时实例 ----------

const sessionCols = `s.id, s.class_id, s.family_id, s.baby_id, DATE_FORMAT(s.due_date,'%Y-%m-%d'), s.due_at, s.status, ` +
	`s.sender_openid, s.picker_openid, s.note, s.work_image_urls, s.done_by, s.done_at, s.created_at, s.reminded_at, ` +
	`c.name, c.location, c.teacher, TIME_FORMAT(c.start_time,'%H:%i'), TIME_FORMAT(c.end_time,'%H:%i')`

const sessionJoin = ` FROM class_sessions s JOIN interest_classes c ON c.id = s.class_id `

func scanSession(sc rowScanner) (*model.ClassSession, error) {
	var s model.ClassSession
	var sender, picker, note, doneBy, location, teacher sql.NullString
	var images []byte
	var doneAt, remindedAt sql.NullInt64
	if err := sc.Scan(&s.ID, &s.ClassID, &s.FamilyID, &s.BabyID, &s.DueDate, &s.DueAt, &s.Status,
		&sender, &picker, &note, &images, &doneBy, &doneAt, &s.CreatedAt, &remindedAt,
		&s.Name, &location, &teacher, &s.StartTime, &s.EndTime); err != nil {
		return nil, err
	}
	s.SenderOpenid, s.PickerOpenid, s.Note = sender.String, picker.String, note.String
	s.DoneBy, s.DoneAt, s.RemindedAt = doneBy.String, doneAt.Int64, remindedAt.Int64
	s.Location, s.Teacher = location.String, teacher.String
	s.WorkImages = []string{}
	if len(images) > 0 {
		_ = json.Unmarshal(images, &s.WorkImages)
		if s.WorkImages == nil {
			s.WorkImages = []string{}
		}
	}
	return &s, nil
}

func querySessions(ctx context.Context, q DBTX, where string, args ...any) ([]model.ClassSession, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+sessionCols+sessionJoin+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ClassSession{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// GetSession 读取课时实例。
func GetSession(ctx context.Context, q DBTX, id string) (*model.ClassSession, error) {
	list, err := querySessions(ctx, q, `WHERE s.id=?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// GetSessionByClassDate 读取某课程某日的实例。
func GetSessionByClassDate(ctx context.Context, q DBTX, classID, dueDate string) (*model.ClassSession, error) {
	list, err := querySessions(ctx, q, `WHERE s.class_id=? AND s.due_date=?`, classID, dueDate)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// ListSessionsForDay 某宝宝某日的课时（已删除课程的实例不展示）。
func ListSessionsForDay(ctx context.Context, q DBTX, familyID, babyID, date string) ([]model.ClassSession, error) {
	return querySessions(ctx, q, `WHERE s.family_id=? AND s.baby_id=? AND s.due_date=? AND ((s.due_date=? AND c.is_deleted=0 AND c.enabled=1) OR s.due_date<>?)
 ORDER BY s.due_at, s.id`, familyID, babyID, date, clock.Today(), clock.Today())
}

// ListSessionsRange 日期区间内的课时；classID 或 babyID 至少给一个。按到期时间倒序。
func ListSessionsRange(ctx context.Context, q DBTX, familyID, babyID, classID, from, to string, limit int) ([]model.ClassSession, error) {
	where := `WHERE s.family_id=? AND s.due_date >= ? AND s.due_date <= ?`
	args := []any{familyID, from, to}
	if classID != "" {
		where += ` AND s.class_id=?`
		args = append(args, classID)
	}
	if babyID != "" {
		where += ` AND s.baby_id=?`
		args = append(args, babyID)
	}
	where += ` ORDER BY s.due_at DESC, s.id DESC LIMIT ?`
	args = append(args, limit)
	return querySessions(ctx, q, where, args...)
}

// InsertSessionIgnore 幂等写入课时实例；返回是否为新建。
func InsertSessionIgnore(ctx context.Context, q DBTX, s *model.ClassSession) (bool, error) {
	res, err := q.ExecContext(ctx, `
		INSERT IGNORE INTO class_sessions (id, class_id, family_id, baby_id, due_date, due_at, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 'pending', ?)`,
		s.ID, s.ClassID, s.FamilyID, s.BabyID, s.DueDate, s.DueAt, s.CreatedAt)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// SetSessionPickup 认领/取消接送；column 只允许 sender_openid / picker_openid，value 为 nil 表示取消。
func SetSessionPickup(ctx context.Context, q DBTX, id, column string, value any) (bool, error) {
	if column != "sender_openid" && column != "picker_openid" {
		return false, ErrNotFound
	}
	return affected(ctx, q, `UPDATE class_sessions SET `+column+`=? WHERE id=?`, value, id)
}

// UpdateSessionRecord 写入到课记录（状态、表现一句话、作品图），原样存储。
func UpdateSessionRecord(ctx context.Context, q DBTX, s *model.ClassSession) (bool, error) {
	images, err := JSONArg(s.WorkImages)
	if err != nil {
		return false, err
	}
	return affected(ctx, q, `UPDATE class_sessions SET status=?, note=?, work_image_urls=?, done_by=?, done_at=? WHERE id=?`,
		s.Status, StrPtr(s.Note), images, StrPtr(s.DoneBy), I64Ptr(s.DoneAt), s.ID)
}

// ListDueSessions 到点待提醒的课时：未记录、未提醒过、开课时间在 [from, to] 内。
func ListDueSessions(ctx context.Context, db DBTX, from, to int64) ([]model.DueItem, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT s.id, s.family_id, s.baby_id, b.name, c.name, '', s.due_at, s.created_at
		FROM class_sessions s
		JOIN interest_classes c ON c.id = s.class_id
		JOIN babies b ON b.id = s.baby_id
		WHERE s.status='pending' AND s.reminded_at IS NULL AND s.due_at <= ? AND s.due_at >= ?
		  AND c.enabled=1 AND c.is_deleted=0 AND b.is_deleted=0
		  AND s.family_id IN (SELECT id FROM families WHERE status='active')
		ORDER BY s.due_at LIMIT 500`, to, from)
	if err != nil {
		return nil, err
	}
	return scanDueItems(rows, "class")
}

// MarkSessionsReminded 记录已提醒。
func MarkSessionsReminded(ctx context.Context, db DBTX, ids []string, now int64) error {
	if len(ids) == 0 {
		return nil
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, now)
	for _, id := range ids {
		args = append(args, id)
	}
	_, err := db.ExecContext(ctx, `UPDATE class_sessions SET reminded_at=? WHERE id IN (`+
		placeholders(len(ids))+`)`, args...)
	return err
}

// SessionStats 日期区间内各状态课时数。
func SessionStats(ctx context.Context, q DBTX, babyID, from, to string) (map[string]int, error) {
	return statsByStatus(ctx, q, `SELECT status, COUNT(*) FROM class_sessions
		WHERE baby_id=? AND due_date >= ? AND due_date <= ? GROUP BY status`, babyID, from, to)
}

// SessionPickupStats 日期区间内课时总数与已认领送/接的数量。
func SessionPickupStats(ctx context.Context, q DBTX, babyID, from, to string) (total, claimed int, err error) {
	var t, c sql.NullInt64
	err = q.QueryRowContext(ctx, `
		SELECT COUNT(*), SUM(sender_openid IS NOT NULL OR picker_openid IS NOT NULL) FROM class_sessions
		WHERE baby_id=? AND due_date >= ? AND due_date <= ?`, babyID, from, to).Scan(&t, &c)
	if err != nil {
		return 0, 0, err
	}
	return int(t.Int64), int(c.Int64), nil
}

// ---------- 公共小工具 ----------

func affected(ctx context.Context, q DBTX, query string, args ...any) (bool, error) {
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func statsByStatus(ctx context.Context, q DBTX, query string, args ...any) (map[string]int, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

func scanDueItems(rows *sql.Rows, kind string) ([]model.DueItem, error) {
	defer rows.Close()
	out := []model.DueItem{}
	for rows.Next() {
		var it model.DueItem
		var babyName, assignee sql.NullString
		if err := rows.Scan(&it.ID, &it.FamilyID, &it.BabyID, &babyName, &it.Title, &assignee, &it.DueAt, &it.CreatedAt); err != nil {
			return nil, err
		}
		it.BabyName, it.Assignee, it.Kind = babyName.String, assignee.String, kind
		out = append(out, it)
	}
	return out, rows.Err()
}
