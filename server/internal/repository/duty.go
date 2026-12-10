package repository

import (
	"context"
	"database/sql"
	"encoding/json"

	"familyhandover/internal/model"
)

// =============================================================
// 交班卡
// =============================================================

const handoverCols = `id, family_id, baby_id, shift, window_start, window_end, summary, risks, created_by, created_at`

func scanHandover(sc rowScanner) (*model.Handover, error) {
	var h model.Handover
	var summary, risks []byte
	if err := sc.Scan(&h.ID, &h.FamilyID, &h.BabyID, &h.Shift, &h.WindowStart, &h.WindowEnd,
		&summary, &risks, &h.CreatedBy, &h.CreatedAt); err != nil {
		return nil, err
	}
	h.Summary = &model.Summary{}
	h.Risks = []model.Risk{}
	if len(summary) > 0 {
		_ = json.Unmarshal(summary, h.Summary)
	}
	if len(risks) > 0 {
		_ = json.Unmarshal(risks, &h.Risks)
		if h.Risks == nil {
			h.Risks = []model.Risk{}
		}
	}
	return &h, nil
}

// InsertHandover 写入交班卡（summary/risks 为生成时刻的快照）。
func InsertHandover(ctx context.Context, q DBTX, h *model.Handover) error {
	summary, err := JSONArg(h.Summary)
	if err != nil {
		return err
	}
	risks, err := JSONArg(h.Risks)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `
		INSERT INTO handovers (id, family_id, baby_id, shift, window_start, window_end, summary, risks, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		h.ID, h.FamilyID, h.BabyID, h.Shift, h.WindowStart, h.WindowEnd, summary, risks, h.CreatedBy, h.CreatedAt)
	return err
}

// GetHandover 读取交班卡。
func GetHandover(ctx context.Context, q DBTX, id string) (*model.Handover, error) {
	h, err := scanHandover(q.QueryRowContext(ctx, `SELECT `+handoverCols+` FROM handovers WHERE id=?`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return h, err
}

// ListHandovers 某宝宝的交班卡，按时间窗起点倒序。
func ListHandovers(ctx context.Context, q DBTX, familyID, babyID string, limit int) ([]model.Handover, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+handoverCols+` FROM handovers
		WHERE family_id=? AND baby_id=? ORDER BY window_start DESC, id DESC LIMIT ?`, familyID, babyID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Handover{}
	for rows.Next() {
		h, err := scanHandover(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *h)
	}
	return out, rows.Err()
}

// ListHandoversSince 时间窗起点不早于 from 的交班卡（导出用）。
func ListHandoversSince(ctx context.Context, q DBTX, familyID, babyID string, from int64, limit int) ([]model.Handover, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+handoverCols+` FROM handovers
		WHERE family_id=? AND baby_id=? AND window_start >= ? ORDER BY window_start DESC LIMIT ?`, familyID, babyID, from, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Handover{}
	for rows.Next() {
		h, err := scanHandover(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *h)
	}
	return out, rows.Err()
}

// =============================================================
// 一次性待办
// =============================================================

const todoCols = `t.id, t.handover_id, t.family_id, t.baby_id, t.assignee_openid, t.content, t.due_at, t.status, ` +
	`t.created_by, t.done_by, t.done_at, t.created_at, t.updated_at`

func scanTodo(sc rowScanner) (*model.Todo, error) {
	var t model.Todo
	var handoverID, doneBy sql.NullString
	var doneAt sql.NullInt64
	if err := sc.Scan(&t.ID, &handoverID, &t.FamilyID, &t.BabyID, &t.AssigneeOpenid, &t.Content, &t.DueAt,
		&t.Status, &t.CreatedBy, &doneBy, &doneAt, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	t.HandoverID, t.DoneBy, t.DoneAt = handoverID.String, doneBy.String, doneAt.Int64
	return &t, nil
}

// InsertTodo 新建待办。
func InsertTodo(ctx context.Context, q DBTX, t *model.Todo) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO todos (id, handover_id, family_id, baby_id, assignee_openid, content, due_at, status, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, StrPtr(t.HandoverID), t.FamilyID, t.BabyID, t.AssigneeOpenid, t.Content, t.DueAt,
		t.Status, t.CreatedBy, t.CreatedAt, t.UpdatedAt)
	return err
}

// GetTodo 读取待办。
func GetTodo(ctx context.Context, q DBTX, id string) (*model.Todo, error) {
	t, err := scanTodo(q.QueryRowContext(ctx, `SELECT `+todoCols+` FROM todos t WHERE t.id=?`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return t, err
}

// ListTodos 待办列表；assignee 非空时只取指派给该人的；openOnly 时只取未闭环的。
func ListTodos(ctx context.Context, q DBTX, familyID, babyID, assignee string, openOnly bool, limit int) ([]model.Todo, error) {
	query := `SELECT ` + todoCols + ` FROM todos t WHERE t.family_id=?`
	args := []any{familyID}
	if babyID != "" {
		query += ` AND t.baby_id=?`
		args = append(args, babyID)
	}
	if assignee != "" {
		query += ` AND t.assignee_openid=?`
		args = append(args, assignee)
	}
	if openOnly {
		query += ` AND t.status IN ('pending','doing','overdue')`
	}
	query += ` ORDER BY FIELD(t.status,'overdue','pending','doing','done'), t.due_at, t.id LIMIT ?`
	args = append(args, limit)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Todo{}
	for rows.Next() {
		t, err := scanTodo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// ListTodosByHandover 某张交班卡内的待办。
func ListTodosByHandover(ctx context.Context, q DBTX, handoverID string) ([]model.Todo, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+todoCols+` FROM todos t WHERE t.handover_id=? ORDER BY t.due_at, t.id`, handoverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Todo{}
	for rows.Next() {
		t, err := scanTodo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// CountOpenTodos 某宝宝未闭环的待办数。
func CountOpenTodos(ctx context.Context, q DBTX, babyID string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM todos WHERE baby_id=? AND status IN ('pending','doing','overdue')`, babyID).Scan(&n)
	return n, err
}

// UpdateTodoStatus 在给定前置状态下流转待办状态并留痕；返回是否更新成功。
func UpdateTodoStatus(ctx context.Context, q DBTX, id, status, doneBy string, doneAt, now int64, from ...string) (bool, error) {
	query := `UPDATE todos SET status=?, done_by=?, done_at=?, updated_at=? WHERE id=? AND status IN (` +
		placeholders(len(from)) + `)`
	args := []any{status, StrPtr(doneBy), I64Ptr(doneAt), now, id}
	for _, s := range from {
		args = append(args, s)
	}
	return affected(ctx, q, query, args...)
}

// UpdateTodoFields 修改待办内容、截止时间、责任人。
func UpdateTodoFields(ctx context.Context, q DBTX, id, content, assignee string, dueAt, now int64) error {
	_, err := q.ExecContext(ctx, `UPDATE todos SET content=?, due_at=?, assignee_openid=?, updated_at=? WHERE id=?`,
		content, dueAt, assignee, now, id)
	return err
}

// ListOverdueTodos 已过截止时间仍未闭环、且尚未通知管理员的待办。
func ListOverdueTodos(ctx context.Context, db DBTX, now, graceMS int64) ([]model.Todo, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT t.id, t.handover_id, t.family_id, t.baby_id, t.assignee_openid, t.content, t.due_at, t.status,
			t.created_by, t.done_by, t.done_at, t.created_at, t.updated_at
		FROM todos t
		WHERE t.status IN ('pending','doing') AND t.due_at + ? < ? AND t.escalated_at IS NULL
		  AND t.family_id IN (SELECT id FROM families WHERE status='active')
		  AND t.baby_id IN (SELECT id FROM babies WHERE is_deleted=0)
		ORDER BY t.due_at LIMIT 500`, graceMS, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Todo{}
	for rows.Next() {
		t, err := scanTodo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// MarkTodoOverdue 标记逾期并记录通知时间。
func MarkTodoOverdue(ctx context.Context, db DBTX, id string, now int64) error {
	_, err := db.ExecContext(ctx, `
		UPDATE todos SET status='overdue', escalated_at=?, updated_at=?
		WHERE id=? AND status IN ('pending','doing')`, now, now, id)
	return err
}

// TodoStats 时间窗内创建的待办总数与按时闭环数。
func TodoStats(ctx context.Context, q DBTX, babyID string, from, to int64) (total, onTime int, err error) {
	var t, o sql.NullInt64
	err = q.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(status='done' AND done_at IS NOT NULL AND done_at <= due_at), 0)
		FROM todos WHERE baby_id=? AND created_at >= ? AND created_at < ?`, babyID, from, to).Scan(&t, &o)
	if err != nil {
		return 0, 0, err
	}
	return int(t.Int64), int(o.Int64), nil
}
