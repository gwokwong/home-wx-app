package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"familyhandover/internal/clock"
	"familyhandover/internal/model"
)

// ---------- 订阅额度 ----------

// AddQuota 增加一次性订阅额度（accept → remain+1），不会降为负数。
func AddQuota(ctx context.Context, q DBTX, openid, tmplID string, delta int, now int64) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO quotas (id, openid, tmpl_id, remain, updated_at) VALUES (?, ?, ?, GREATEST(?, 0), ?)
		ON DUPLICATE KEY UPDATE remain = GREATEST(0, remain + VALUES(remain)), updated_at = VALUES(updated_at)`,
		clock.UUID(), openid, tmplID, delta, now)
	return err
}

// SetQuota 直接设置剩余额度（用户拒绝后清零）。
func SetQuota(ctx context.Context, q DBTX, openid, tmplID string, remain int, now int64) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO quotas (id, openid, tmpl_id, remain, updated_at) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE remain = VALUES(remain), updated_at = VALUES(updated_at)`,
		clock.UUID(), openid, tmplID, remain, now)
	return err
}

// ConsumeQuota 原子扣减一条额度；无额度时返回 false。
func ConsumeQuota(ctx context.Context, q DBTX, openid, tmplID string, now int64) (bool, error) {
	return affected(ctx, q, `UPDATE quotas SET remain = remain - 1, updated_at=? WHERE openid=? AND tmpl_id=? AND remain > 0`,
		now, openid, tmplID)
}

// ListQuotas 用户的全部订阅额度。
func ListQuotas(ctx context.Context, db DBTX, openid string) ([]model.Quota, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT tmpl_id, remain, updated_at FROM quotas WHERE openid=?`, openid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Quota{}
	for rows.Next() {
		var item model.Quota
		if err := rows.Scan(&item.TmplID, &item.Remain, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ---------- 操作日志 ----------

// ListOpLogs 家庭操作日志，按 id 倒序；before 为 0 时取最新一页。
func ListOpLogs(ctx context.Context, db DBTX, familyID string, before int64, limit int) ([]model.OpLog, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, family_id, actor, action, target, detail, at FROM op_logs
		WHERE family_id=? AND (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?`, familyID, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.OpLog{}
	for rows.Next() {
		var l model.OpLog
		var detail []byte
		if err := rows.Scan(&l.ID, &l.FamilyID, &l.Actor, &l.Action, &l.Target, &detail, &l.At); err != nil {
			return nil, err
		}
		if len(detail) > 0 && json.Valid(detail) {
			l.Detail = json.RawMessage(detail)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---------- 埋点 ----------

// InsertEvents 批量写入埋点事件。
func InsertEvents(ctx context.Context, db DBTX, events []model.TrackEvent) error {
	if len(events) == 0 {
		return nil
	}
	var sb strings.Builder
	sb.WriteString(`INSERT INTO event_logs (family_id, openid, event, params, at) VALUES `)
	args := make([]any, 0, len(events)*5)
	for i, e := range events {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(`(?, ?, ?, ?, ?)`)
		var params any
		if len(e.Params) > 0 {
			params = string(e.Params)
		}
		args = append(args, e.FamilyID, e.Openid, e.Name, params, e.At)
	}
	_, err := db.ExecContext(ctx, sb.String(), args...)
	return err
}

// ---------- 虚拟支付 ----------

// InsertPayOrder 创建待支付订单。
func InsertPayOrder(ctx context.Context, q DBTX, o *model.PayOrder) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO pay_orders (id, wx_order_id, openid, family_id, product_id, quantity, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		o.ID, StrPtr(o.WxOrderID), o.Openid, o.FamilyID, o.ProductID, o.Quantity, o.Status, o.CreatedAt)
	return err
}

// GetPayOrder 按商户订单号读取。
func GetPayOrder(ctx context.Context, q DBTX, id string) (*model.PayOrder, error) {
	var o model.PayOrder
	var wxID sql.NullString
	var deliveredAt sql.NullInt64
	err := q.QueryRowContext(ctx, `
		SELECT id, wx_order_id, openid, family_id, product_id, quantity, status, created_at, delivered_at
		FROM pay_orders WHERE id=?`, id).
		Scan(&o.ID, &wxID, &o.Openid, &o.FamilyID, &o.ProductID, &o.Quantity, &o.Status, &o.CreatedAt, &deliveredAt)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	o.WxOrderID, o.DeliveredAt = wxID.String, deliveredAt.Int64
	return &o, nil
}

// MarkPayOrderDelivering 把订单从 pending 置为 delivered 并写入微信订单号；
// 唯一索引 + 状态条件共同保证同一订单只发货一次。返回是否由本次调用抢占成功。
func MarkPayOrderDelivering(ctx context.Context, q DBTX, id, wxOrderID string, now int64) (bool, error) {
	return affected(ctx, q, `UPDATE pay_orders SET status='delivered', wx_order_id=?, delivered_at=?
		WHERE id=? AND status='pending'`, StrPtr(wxOrderID), now, id)
}

// ListPayOrders 用户的订单（时间倒序）。
func ListPayOrders(ctx context.Context, db DBTX, openid string, limit int) ([]model.PayOrder, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, wx_order_id, openid, family_id, product_id, quantity, status, created_at, delivered_at
		FROM pay_orders WHERE openid=? ORDER BY created_at DESC LIMIT ?`, openid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.PayOrder{}
	for rows.Next() {
		var o model.PayOrder
		var wxID sql.NullString
		var deliveredAt sql.NullInt64
		if err := rows.Scan(&o.ID, &wxID, &o.Openid, &o.FamilyID, &o.ProductID, &o.Quantity, &o.Status,
			&o.CreatedAt, &deliveredAt); err != nil {
			return nil, err
		}
		o.WxOrderID, o.DeliveredAt = wxID.String, deliveredAt.Int64
		out = append(out, o)
	}
	return out, rows.Err()
}

// ---------- 权益 ----------

// AddEntitlement 增加某项权益的剩余次数。
func AddEntitlement(ctx context.Context, q DBTX, familyID, key string, delta int, now int64) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO entitlements (family_id, entitlement, remain, updated_at) VALUES (?, ?, GREATEST(?, 0), ?)
		ON DUPLICATE KEY UPDATE remain = GREATEST(0, remain + VALUES(remain)), updated_at = VALUES(updated_at)`,
		familyID, key, delta, now)
	return err
}

// ConsumeEntitlement 原子扣减一次权益；无剩余时返回 false。
func ConsumeEntitlement(ctx context.Context, q DBTX, familyID, key string, now int64) (bool, error) {
	return affected(ctx, q, `UPDATE entitlements SET remain = remain - 1, updated_at=?
		WHERE family_id=? AND entitlement=? AND remain > 0`, now, familyID, key)
}

// ListEntitlements 家庭的全部权益。
func ListEntitlements(ctx context.Context, db DBTX, familyID string) ([]model.Entitlement, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT entitlement, remain FROM entitlements WHERE family_id=? ORDER BY entitlement`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Entitlement{}
	for rows.Next() {
		var e model.Entitlement
		if err := rows.Scan(&e.Key, &e.Remain); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
