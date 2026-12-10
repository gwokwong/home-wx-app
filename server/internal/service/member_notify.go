package service

import (
	"context"
	"database/sql"
	"familyhandover/internal/clock"
	"familyhandover/internal/store"
)

func enqueueMemberNotification(ctx context.Context, tx *sql.Tx, family, member, recipient, kind, status string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO member_notifications(id,family_id,member_id,recipient,kind,member_status,created_at) VALUES(?,?,?,?,?,?,?)`,
		clock.UUID(), family, member, recipient, kind, status, clock.NowMS())
	return err
}

// SendMemberNotifications 仅发送已提交且仍与当前成员状态一致的申请/审批通知。
// 发送前持久化标记；网络结果不确定时不重发，与一次性订阅的既有策略一致。
func (s *Service) SendMemberNotifications(ctx context.Context) error {
	now := clock.NowMS()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM member_notifications WHERE created_at<?`, now-86400000); err != nil {
		return err
	}
	if !s.wx.Enabled() {
		return nil
	}
	configured := func(kind string) bool { t := s.cfg.Subscribe[kind]; return t.ID != "" && len(t.Fields) > 0 }
	rows, err := s.db.QueryContext(ctx, `SELECT id,family_id,member_id,recipient,kind,member_status,created_at FROM member_notifications
		WHERE dispatched_at IS NULL AND ((kind='join_request' AND ?=1) OR (kind='join_result' AND ?=1))
		ORDER BY created_at,id LIMIT 100`, configured("join_request"), configured("join_result"))
	if err != nil {
		return err
	}
	type notification struct {
		id, family, member, recipient, kind, status string
		at                                          int64
	}
	items := []notification{}
	for rows.Next() {
		var n notification
		if err = rows.Scan(&n.id, &n.family, &n.member, &n.recipient, &n.kind, &n.status, &n.at); err != nil {
			rows.Close()
			return err
		}
		items = append(items, n)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, n := range items {
		tmpl := s.cfg.Subscribe[n.kind]
		if tmpl.ID == "" || len(tmpl.Fields) == 0 {
			continue
		}
		valid, err := s.memberNotificationValid(ctx, s.db, n.family, n.member, n.recipient, n.kind, n.status, n.at)
		if err != nil {
			return err
		}
		res, err := s.db.ExecContext(ctx, `UPDATE member_notifications SET dispatched_at=? WHERE id=? AND dispatched_at IS NULL`, now, n.id)
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 || !valid {
			continue
		}
		content := "有家人申请加入，请打开家庭页审批"
		if n.kind == "join_result" {
			content = "加入申请未通过，请联系家庭管理员"
			if n.status == "active" {
				content = "加入申请已通过，可以查看家庭安排"
			}
		}
		page := "pages/setup/index?familyId=" + n.family + "&notice=" + n.kind
		s.notify(ctx, n.kind, []string{n.recipient}, map[string]string{"title": "家庭成员申请更新", "content": content, "time": formatClock(n.at)}, page)
	}
	return nil
}

func (s *Service) memberNotificationValid(ctx context.Context, q store.DBTX, family, member, recipient, kind, status string, at int64) (bool, error) {
	var count int
	query := `SELECT COUNT(*) FROM members m JOIN families f ON f.id=m.family_id WHERE m.id=? AND m.family_id=? AND m.status=? AND m.joined_at<=? AND f.status='active'`
	args := []any{member, family, status, at}
	if kind == "join_request" {
		query += ` AND EXISTS(SELECT 1 FROM members a WHERE a.family_id=m.family_id AND a.openid=? AND a.status='active' AND a.role='admin')`
	} else {
		query += ` AND m.openid=?`
	}
	args = append(args, recipient)
	err := q.QueryRowContext(ctx, query, args...).Scan(&count)
	return count == 1, err
}
