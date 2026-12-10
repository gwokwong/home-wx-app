package repository

import (
	"context"
	"database/sql"
	"encoding/json"

	"familyhandover/internal/model"
)

const recordCols = `client_updated_at, id, family_id, baby_id, type, params, occurred_at, created_by, created_at, updated_at, updated_by, is_deleted`

func scanRecord(sc rowScanner) (*model.Record, error) {
	var r model.Record
	var params []byte
	var updatedBy sql.NullString
	if err := sc.Scan(&r.ClientUpdatedAt, &r.ID, &r.FamilyID, &r.BabyID, &r.Type, &params, &r.OccurredAt,
		&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt, &updatedBy, &r.IsDeleted); err != nil {
		return nil, err
	}
	if len(params) > 0 {
		r.Params = json.RawMessage(params)
	} else {
		r.Params = json.RawMessage(`{}`)
	}
	r.UpdatedBy = updatedBy.String
	return &r, nil
}

// GetRecord 读取单条记录（含墓碑）。
func GetRecord(ctx context.Context, q DBTX, id string) (*model.Record, error) {
	r, err := scanRecord(q.QueryRowContext(ctx, `SELECT `+recordCols+` FROM records WHERE id=?`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return r, err
}

// InsertRecord 写入新记录。
func InsertRecord(ctx context.Context, q DBTX, r *model.Record) error {
	params, err := JSONArg(r.Params)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `
		INSERT INTO records (id, family_id, baby_id, type, params, occurred_at, created_by, created_at, updated_at, updated_by, is_deleted, client_updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.FamilyID, r.BabyID, r.Type, params, r.OccurredAt, r.CreatedBy, r.CreatedAt,
		r.UpdatedAt, StrPtr(r.UpdatedBy), r.IsDeleted, r.ClientUpdatedAt)
	return err
}

// UpdateRecordLWW 仅当传入版本更新且记录未被删除时覆盖（删除优先，墓碑不复活）。
func UpdateRecordLWW(ctx context.Context, q DBTX, r *model.Record) (bool, error) {
	params, err := JSONArg(r.Params)
	if err != nil {
		return false, err
	}
	res, err := q.ExecContext(ctx, `
		UPDATE records SET params=?, occurred_at=?, updated_by=?, is_deleted=?, updated_at=?, client_updated_at=?
		WHERE id=? AND is_deleted=0 AND (client_updated_at < ? OR ?=1)`,
		params, r.OccurredAt, StrPtr(r.UpdatedBy), r.IsDeleted, r.UpdatedAt, r.ClientUpdatedAt, r.ID, r.ClientUpdatedAt, r.IsDeleted)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ListRecordsInRange 某宝宝时间窗内的未删除记录，按发生时间升序。
func ListRecordsInRange(ctx context.Context, q DBTX, babyID string, from, to int64) ([]model.Record, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+recordCols+` FROM records
		WHERE baby_id=? AND occurred_at >= ? AND occurred_at < ? AND is_deleted=0
		ORDER BY occurred_at ASC, id ASC`, babyID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Record{}
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// CountRecordsInRange 时间窗内未删除记录数。
func CountRecordsInRange(ctx context.Context, q DBTX, babyID string, from, to int64) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM records
		WHERE baby_id=? AND occurred_at >= ? AND occurred_at < ? AND is_deleted=0`, babyID, from, to).Scan(&n)
	return n, err
}

// FindNearbyID 查找同宝宝同类型、发生时间落在 ±window 毫秒内的其它未删除记录；没有则返回空串。
func FindNearbyID(ctx context.Context, q DBTX, babyID, typ string, occurredAt, window int64, excludeID string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `
		SELECT id FROM records
		WHERE baby_id=? AND type=? AND is_deleted=0 AND id<>?
		  AND occurred_at > ? AND occurred_at < ?
		ORDER BY occurred_at ASC LIMIT 1`,
		babyID, typ, excludeID, occurredAt-window, occurredAt+window).Scan(&id)
	if isNoRows(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

// PullRecords 按 (updated_at, id) 游标增量拉取家庭的全部记录（含墓碑）。
// cursorID 为空表示从头拉取；since 为 occurred_at 下界；until 为服务端本次拉取的上界，保证翻页稳定。
// 返回最多 limit+1 条，多出的一条用于判断是否还有下一页。
func PullRecords(ctx context.Context, q DBTX, familyID string, since, cursorT int64, cursorID string, until int64, limit int) ([]model.Record, error) {
	cond := `family_id=? AND updated_at<=? AND updated_at>=?`
	args := []any{familyID, until, since}
	if cursorID != "" {
		cond += ` AND (updated_at > ? OR (updated_at = ? AND id > ?))`
		args = append(args, cursorT, cursorT, cursorID)
	} else {
		cond += ` AND updated_at >= ?`
		args = append(args, since)
	}
	rows, err := q.QueryContext(ctx, `SELECT `+recordCols+` FROM records WHERE `+cond+
		` ORDER BY updated_at ASC, id ASC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Record{}
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// CountRecordsByType 时间窗内各类型未删除记录数。
func CountRecordsByType(ctx context.Context, q DBTX, babyID string, from, to int64) (map[string]int, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT type, COUNT(*) FROM records
		WHERE baby_id=? AND occurred_at >= ? AND occurred_at < ? AND is_deleted=0
		GROUP BY type`, babyID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var typ string
		var n int
		if err := rows.Scan(&typ, &n); err != nil {
			return nil, err
		}
		out[typ] = n
	}
	return out, rows.Err()
}

// InsertRevision 写入一条修改留痕。
func InsertRevision(ctx context.Context, q DBTX, rev *model.RecordRevision) error {
	diff, err := JSONArg(rev.Diff)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `
		INSERT INTO record_revisions (record_id, family_id, changed_by, diff, at) VALUES (?, ?, ?, ?, ?)`,
		rev.RecordID, rev.FamilyID, rev.ChangedBy, diff, rev.At)
	return err
}

// ListRevisions 某记录最近的修改留痕（时间倒序）。
func ListRevisions(ctx context.Context, q DBTX, recordID string, limit int) ([]model.RecordRevision, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT changed_by, diff, at FROM record_revisions WHERE record_id=? ORDER BY id DESC LIMIT ?`, recordID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.RecordRevision{}
	for rows.Next() {
		var rev model.RecordRevision
		var diff []byte
		if err := rows.Scan(&rev.ChangedBy, &diff, &rev.At); err != nil {
			return nil, err
		}
		if len(diff) > 0 {
			rev.Diff = json.RawMessage(diff)
		} else {
			rev.Diff = json.RawMessage(`{}`)
		}
		out = append(out, rev)
	}
	return out, rows.Err()
}
