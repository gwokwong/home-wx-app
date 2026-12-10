// Package store 提供数据库连接与持久化的请求幂等执行器。
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"familyhandover/internal/apperr"
	"time"
)

type IdemKey struct{ RequestID, FamilyID, Actor, Action, Fingerprint string }
type Audit struct {
	FamilyID, Target string
	Detail           any
}

// Idem 将请求结果与业务写入、审计日志在同一事务内提交，重启后仍能返回原结果。
type Idem struct{ db *sql.DB }

func NewIdem(db *sql.DB) *Idem { return &Idem{db: db} }

func (i *Idem) Run(ctx context.Context, key IdemKey, fn func(tx *sql.Tx) (Audit, any, error)) (result any, duplicate bool, err error) {
	tx, err := i.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT IGNORE INTO op_logs(family_id,actor,action,target,detail,request_id,at) VALUES(?,?,?,'',NULL,?,?)`, key.FamilyID, key.Actor, key.Action, key.RequestID, time.Now().UnixMilli())
	if err != nil {
		return nil, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, false, err
	}
	if n == 0 {
		var actor, action, fingerprint string
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT actor,action,fingerprint,response FROM api_responses WHERE request_id=?`, key.RequestID).Scan(&actor, &action, &fingerprint, &raw)
		if err == sql.ErrNoRows {
			return nil, false, apperr.Conflict("重复请求缺少结果，请刷新后重试")
		}
		if err != nil {
			return nil, false, err
		}
		if actor != key.Actor || action != key.Action || fingerprint != key.Fingerprint {
			return nil, false, apperr.Conflict("requestId 已用于其他操作")
		}
		if err = json.Unmarshal(raw, &result); err != nil {
			return nil, false, err
		}
		return result, true, nil
	}
	audit, result, err := fn(tx)
	if err != nil {
		return nil, false, err
	}
	if audit.FamilyID != "" {
		key.FamilyID = audit.FamilyID
	}
	var detail any
	if audit.Detail != nil {
		b, e := json.Marshal(audit.Detail)
		if e != nil {
			return nil, false, e
		}
		detail = string(b)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE op_logs SET family_id=?,target=?,detail=? WHERE request_id=?`, key.FamilyID, audit.Target, detail, key.RequestID); err != nil {
		return nil, false, err
	}
	b, err := json.Marshal(result)
	if err != nil {
		return nil, false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO api_responses(request_id,actor,action,fingerprint,response) VALUES(?,?,?,?,?)`, key.RequestID, key.Actor, key.Action, key.Fingerprint, string(b)); err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return result, false, nil
}
