package repository

import (
	"context"
	"database/sql"

	"familyhandover/internal/model"
)

// ---------- users ----------

// UpsertUser 登录时写入/更新用户；session_key 仅存服务端。
func UpsertUser(ctx context.Context, q DBTX, openid, sessionKey, nickname string, now int64) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO users (openid, session_key, nickname, created_at, last_login_at)
		VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			last_login_at = VALUES(last_login_at),
			session_key   = IF(VALUES(session_key) = '', session_key, VALUES(session_key)),
			nickname      = IF(VALUES(nickname) = '', nickname, VALUES(nickname))`,
		openid, sessionKey, nickname, now, now)
	return err
}

// GetUser 读取用户。
func GetUser(ctx context.Context, q DBTX, openid string) (*model.User, error) {
	var u model.User
	var nick sql.NullString
	err := q.QueryRowContext(ctx, `SELECT openid, nickname, created_at FROM users WHERE openid=?`, openid).
		Scan(&u.Openid, &nick, &u.CreatedAt)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Nickname = nick.String
	return &u, nil
}

// DeleteUser 注销时删除用户行。
func DeleteUser(ctx context.Context, q DBTX, openid string) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM member_notifications WHERE recipient=?`, openid); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, `DELETE FROM users WHERE openid=?`, openid)
	return err
}

// UpdateUserNickname 更新用户默认称呼。
func UpdateUserNickname(ctx context.Context, q DBTX, openid, nickname string) error {
	_, err := q.ExecContext(ctx, `UPDATE users SET nickname=? WHERE openid=?`, nickname, openid)
	return err
}

// ---------- families ----------

const familyCols = `id, owner_openid, name, status, member_limit, dissolve_at, created_at`

// GetFamily 读取家庭。
func GetFamily(ctx context.Context, q DBTX, id string) (*model.Family, error) {
	var f model.Family
	var dissolve sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT `+familyCols+` FROM families WHERE id=?`, id).
		Scan(&f.ID, &f.OwnerOpenid, &f.Name, &f.Status, &f.MemberLimit, &dissolve, &f.CreatedAt)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	f.DissolveAt = dissolve.Int64
	return &f, nil
}

// InsertFamily 新建家庭。
func InsertFamily(ctx context.Context, q DBTX, f *model.Family) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO families (id, owner_openid, name, status, member_limit, dissolve_at, created_at) VALUES (?, ?, ?, ?, ?, NULL, ?)`,
		f.ID, f.OwnerOpenid, f.Name, f.Status, f.MemberLimit, f.CreatedAt)
	return err
}

// UpdateFamilyName 修改家庭名称。
func UpdateFamilyName(ctx context.Context, q DBTX, id, name string) error {
	_, err := q.ExecContext(ctx, `UPDATE families SET name=? WHERE id=?`, name, id)
	return err
}

// SetFamilyMemberLimit 设置成员上限（支付发货）。
func SetFamilyMemberLimit(ctx context.Context, q DBTX, id string, limit int) error {
	_, err := q.ExecContext(ctx, `UPDATE families SET member_limit=? WHERE id=?`, limit, id)
	return err
}

// SetFamilyStatus 更新家庭状态；dissolveAt 为 0 时写 NULL。
func SetFamilyStatus(ctx context.Context, q DBTX, id, status string, dissolveAt int64) error {
	_, err := q.ExecContext(ctx, `UPDATE families SET status=?, dissolve_at=? WHERE id=?`, status, I64Ptr(dissolveAt), id)
	return err
}

// TransferOwner 转让家庭所有权。
func TransferOwner(ctx context.Context, q DBTX, familyID, newOwner string) error {
	_, err := q.ExecContext(ctx, `UPDATE families SET owner_openid=? WHERE id=?`, newOwner, familyID)
	return err
}

// CountOwnedFamilies 用户创建的有效家庭数量。
func CountOwnedFamilies(ctx context.Context, q DBTX, openid string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM families WHERE owner_openid=? AND status='active'`, openid).Scan(&n)
	return n, err
}

// ListFamiliesByOpenid 用户所属（有效或待审批）的家庭，附带其成员角色与状态。
func ListFamiliesByOpenid(ctx context.Context, db DBTX, openid string) ([]model.Family, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT f.id, f.owner_openid, f.name, f.status, f.member_limit, f.dissolve_at, f.created_at, m.role, m.status
		FROM families f JOIN members m ON m.family_id = f.id
		WHERE m.openid = ? AND m.status IN ('active','pending') AND f.status = 'active'
		ORDER BY f.created_at ASC`, openid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Family{}
	for rows.Next() {
		var f model.Family
		var dissolve sql.NullInt64
		if err := rows.Scan(&f.ID, &f.OwnerOpenid, &f.Name, &f.Status, &f.MemberLimit, &dissolve,
			&f.CreatedAt, &f.Role, &f.MemberStatus); err != nil {
			return nil, err
		}
		f.DissolveAt = dissolve.Int64
		f.IsOwner = f.OwnerOpenid == openid
		out = append(out, f)
	}
	return out, rows.Err()
}

// ListExpiredDissolved 进入回收站已超过期限的家庭（dissolve_at 早于 deadline）。
func ListExpiredDissolved(ctx context.Context, db DBTX, deadline int64, limit int) ([]model.Family, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+familyCols+` FROM families
		WHERE status='dissolved' AND dissolve_at IS NOT NULL AND dissolve_at < ? LIMIT ?`, deadline, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Family{}
	for rows.Next() {
		var f model.Family
		var dissolve sql.NullInt64
		if err := rows.Scan(&f.ID, &f.OwnerOpenid, &f.Name, &f.Status, &f.MemberLimit, &dissolve, &f.CreatedAt); err != nil {
			return nil, err
		}
		f.DissolveAt = dissolve.Int64
		out = append(out, f)
	}
	return out, rows.Err()
}

// ---------- members ----------

const memberCols = `id, family_id, openid, nickname, role, invited_by, status, joined_at`

func scanMember(sc rowScanner) (*model.Member, error) {
	var m model.Member
	var nick, invitedBy sql.NullString
	if err := sc.Scan(&m.ID, &m.FamilyID, &m.Openid, &nick, &m.Role, &invitedBy, &m.Status, &m.JoinedAt); err != nil {
		return nil, err
	}
	m.Nickname, m.InvitedBy = nick.String, invitedBy.String
	return &m, nil
}

// GetMember 按（家庭, openid）读取成员。
func GetMember(ctx context.Context, q DBTX, familyID, openid string) (*model.Member, error) {
	m, err := scanMember(q.QueryRowContext(ctx,
		`SELECT `+memberCols+` FROM members WHERE family_id=? AND openid=?`, familyID, openid))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return m, err
}

// GetMemberByID 按成员 ID 读取。
func GetMemberByID(ctx context.Context, q DBTX, id string) (*model.Member, error) {
	m, err := scanMember(q.QueryRowContext(ctx, `SELECT `+memberCols+` FROM members WHERE id=?`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return m, err
}

// ListMembers 列出家庭成员；statuses 为空表示全部状态。
func ListMembers(ctx context.Context, q DBTX, familyID string, statuses ...string) ([]model.Member, error) {
	query := `SELECT ` + memberCols + ` FROM members WHERE family_id=?`
	args := []any{familyID}
	if len(statuses) > 0 {
		query += ` AND status IN (` + placeholders(len(statuses)) + `)`
		for _, s := range statuses {
			args = append(args, s)
		}
	}
	query += ` ORDER BY FIELD(role,'admin','recorder','viewer'), joined_at, id`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Member{}
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// MemberNames 有效成员 openid → 称呼（未填写时为空串）。
func MemberNames(ctx context.Context, q DBTX, familyID string) (map[string]string, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT openid, nickname FROM members WHERE family_id=? AND status='active'`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var openid string
		var nick sql.NullString
		if err := rows.Scan(&openid, &nick); err != nil {
			return nil, err
		}
		names[openid] = nick.String
	}
	return names, rows.Err()
}

// InsertMember 新增成员。
func InsertMember(ctx context.Context, q DBTX, m *model.Member) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO members (id, family_id, openid, nickname, role, invited_by, status, joined_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.FamilyID, m.Openid, m.Nickname, m.Role, StrPtr(m.InvitedBy), m.Status, m.JoinedAt)
	return err
}

// UpsertPendingMember 申请加入：不存在则插入，曾被移除则恢复为待审批。
func UpsertPendingMember(ctx context.Context, q DBTX, m *model.Member) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO members (id, family_id, openid, nickname, role, invited_by, status, joined_at)
		VALUES (?, ?, ?, ?, ?, ?, 'pending', ?)
		ON DUPLICATE KEY UPDATE
			status = 'pending', role = VALUES(role), invited_by = VALUES(invited_by),
			joined_at = VALUES(joined_at), nickname = VALUES(nickname)`,
		m.ID, m.FamilyID, m.Openid, m.Nickname, m.Role, StrPtr(m.InvitedBy), m.JoinedAt)
	return err
}

// UpdateMemberRole 修改角色。
func UpdateMemberRole(ctx context.Context, q DBTX, id, role string) error {
	_, err := q.ExecContext(ctx, `UPDATE members SET role=? WHERE id=?`, role, id)
	return err
}

// UpdateMemberStatus 更新成员状态（审批通过时刷新 joined_at）。
func UpdateMemberStatus(ctx context.Context, q DBTX, id, status string, at int64) error {
	_, err := q.ExecContext(ctx, `UPDATE members SET status=?, joined_at=? WHERE id=?`, status, at, id)
	return err
}

// UpdateMemberNickname 修改成员称呼。
func UpdateMemberNickname(ctx context.Context, q DBTX, familyID, openid, nickname string) error {
	_, err := q.ExecContext(ctx, `UPDATE members SET nickname=? WHERE family_id=? AND openid=?`, nickname, familyID, openid)
	return err
}

// CountMembers 某状态的成员数。
func CountMembers(ctx context.Context, q DBTX, familyID, status string) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM members WHERE family_id=? AND status=?`, familyID, status).Scan(&n)
	return n, err
}

// ---------- babies ----------

const babyCols = `id, family_id, name, DATE_FORMAT(birthday,'%Y-%m-%d'), avatar_url, is_deleted, created_at`

func scanBaby(sc rowScanner) (*model.Baby, error) {
	var b model.Baby
	var avatar sql.NullString
	if err := sc.Scan(&b.ID, &b.FamilyID, &b.Name, &b.Birthday, &avatar, &b.IsDeleted, &b.CreatedAt); err != nil {
		return nil, err
	}
	b.AvatarURL = avatar.String
	return &b, nil
}

// InsertBaby 新增宝宝。
func InsertBaby(ctx context.Context, q DBTX, b *model.Baby) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO babies (id, family_id, name, birthday, avatar_url, is_deleted, created_at) VALUES (?, ?, ?, ?, ?, 0, ?)`,
		b.ID, b.FamilyID, b.Name, b.Birthday, StrPtr(b.AvatarURL), b.CreatedAt)
	return err
}

// GetBabyByID 读取宝宝（含已软删）。
func GetBabyByID(ctx context.Context, q DBTX, id string) (*model.Baby, error) {
	b, err := scanBaby(q.QueryRowContext(ctx, `SELECT `+babyCols+` FROM babies WHERE id=?`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return b, err
}

// ListBabies 家庭的宝宝；includeDeleted 为 false 时排除回收站中的宝宝。
func ListBabies(ctx context.Context, q DBTX, familyID string, includeDeleted bool) ([]model.Baby, error) {
	query := `SELECT ` + babyCols + ` FROM babies WHERE family_id=?`
	if !includeDeleted {
		query += ` AND is_deleted=0`
	}
	query += ` ORDER BY created_at, id`
	rows, err := q.QueryContext(ctx, query, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Baby{}
	for rows.Next() {
		b, err := scanBaby(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// UpdateBaby 更新宝宝可编辑字段。
func UpdateBaby(ctx context.Context, q DBTX, b *model.Baby) error {
	_, err := q.ExecContext(ctx,
		`UPDATE babies SET name=?, birthday=?, avatar_url=? WHERE id=?`,
		b.Name, b.Birthday, StrPtr(b.AvatarURL), b.ID)
	return err
}

// SetBabyDeleted 软删 / 恢复宝宝。
func SetBabyDeleted(ctx context.Context, q DBTX, id string, deleted bool, at int64) error {
	var t any
	if deleted {
		t = at
	}
	_, err := q.ExecContext(ctx, `UPDATE babies SET is_deleted=?, deleted_at=? WHERE id=?`, deleted, t, id)
	return err
}

// ListAllActiveBabies 全部有效家庭中的宝宝（cron 用）。
func ListAllActiveBabies(ctx context.Context, db DBTX) ([]model.Baby, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+babyCols+` FROM babies WHERE is_deleted=0 AND family_id IN (SELECT id FROM families WHERE status='active') ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Baby{}
	for rows.Next() {
		b, err := scanBaby(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// GetSessionKey 读取用户 session_key（仅用于虚拟支付签名，绝不下发）。
func GetSessionKey(ctx context.Context, q DBTX, openid string) (string, error) {
	var key sql.NullString
	err := q.QueryRowContext(ctx, `SELECT session_key FROM users WHERE openid=?`, openid).Scan(&key)
	if isNoRows(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return key.String, nil
}

// ListExpiredDeletedBabies 回收站中已超过期限的宝宝 ID。
func ListExpiredDeletedBabies(ctx context.Context, db DBTX, deadline int64, limit int) ([]string, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT id FROM babies WHERE is_deleted=1 AND deleted_at IS NOT NULL AND deleted_at < ? LIMIT ?`, deadline, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// PurgeBaby 彻底删除一个宝宝及其全部数据，返回其家庭 ID。
func PurgeBaby(ctx context.Context, q DBTX, babyID string) (string, error) {
	var familyID string
	if err := q.QueryRowContext(ctx, `SELECT family_id FROM babies WHERE id=?`, babyID).Scan(&familyID); err != nil {
		if isNoRows(err) {
			return "", ErrNotFound
		}
		return "", err
	}
	stmts := []string{
		`DELETE FROM record_revisions WHERE family_id=? AND record_id IN (SELECT id FROM records WHERE baby_id=?)`,
		`DELETE FROM records WHERE baby_id=?`,
		`DELETE FROM care_plan_logs WHERE baby_id=?`,
		`DELETE FROM care_plans WHERE baby_id=?`,
		`DELETE FROM class_sessions WHERE baby_id=?`,
		`DELETE FROM interest_classes WHERE baby_id=?`,
		`DELETE FROM todos WHERE baby_id=?`,
		`DELETE FROM handovers WHERE baby_id=?`,
		`DELETE FROM babies WHERE id=?`,
	}
	for i, stmt := range stmts {
		args := []any{babyID}
		if i == 0 {
			args = []any{familyID, babyID}
		}
		if _, err := q.ExecContext(ctx, stmt, args...); err != nil {
			return "", err
		}
	}
	return familyID, nil
}

// ---------- invites ----------

// InsertInvite 写入宝宝码。
func InsertInvite(ctx context.Context, q DBTX, inv *model.Invite) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO invites (id, family_id, code, role, status, created_by, expire_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		inv.ID, inv.FamilyID, inv.Code, inv.Role, inv.Status, inv.CreatedBy, inv.ExpireAt, inv.CreatedAt)
	return err
}

// DeactivateInvites 作废家庭当前所有有效宝宝码。
func DeactivateInvites(ctx context.Context, q DBTX, familyID string) error {
	_, err := q.ExecContext(ctx,
		`UPDATE invites SET status='revoked' WHERE family_id=? AND status='active'`, familyID)
	return err
}

// GetActiveInviteByCode 读取未过期的宝宝码。
func GetActiveInviteByCode(ctx context.Context, q DBTX, code string, now int64) (*model.Invite, error) {
	var inv model.Invite
	err := q.QueryRowContext(ctx, `
		SELECT id, family_id, code, role, status, created_by, expire_at, created_at
		FROM invites WHERE code=? AND status='active' AND expire_at > ?`, code, now).
		Scan(&inv.ID, &inv.FamilyID, &inv.Code, &inv.Role, &inv.Status, &inv.CreatedBy, &inv.ExpireAt, &inv.CreatedAt)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &inv, err
}

// ExpireInvites 把过期宝宝码标记为 expired。
func ExpireInvites(ctx context.Context, db DBTX, now int64) (int64, error) {
	res, err := db.ExecContext(ctx, `UPDATE invites SET status='expired' WHERE status='active' AND expire_at <= ?`, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---------- app_config ----------

// GetConfig 读取配置项。
func GetConfig(ctx context.Context, q DBTX, key string) (string, bool, error) {
	var v string
	err := q.QueryRowContext(ctx, `SELECT cfg_value FROM app_config WHERE cfg_key=?`, key).Scan(&v)
	if isNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// SetConfig 写入配置项（存在则覆盖）。
func SetConfig(ctx context.Context, q DBTX, key, value string, now int64) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO app_config (cfg_key, cfg_value, updated_at) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE cfg_value=VALUES(cfg_value), updated_at=VALUES(updated_at)`, key, value, now)
	return err
}

// ---------- deletion receipts ----------

// InsertReceipt 写入彻底删除回执。
func InsertReceipt(ctx context.Context, q DBTX, r *model.DeletionReceipt) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO deletion_receipts (openid, family_id, family_name, deleted_at) VALUES (?, ?, ?, ?)`,
		r.Openid, r.FamilyID, r.FamilyName, r.DeletedAt)
	return err
}

// ListReceipts 某用户的删除回执（按时间倒序）。
func ListReceipts(ctx context.Context, db DBTX, openid string, limit int) ([]model.DeletionReceipt, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, family_id, family_name, deleted_at FROM deletion_receipts WHERE openid=? ORDER BY id DESC LIMIT ?`,
		openid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.DeletionReceipt{}
	for rows.Next() {
		var r model.DeletionReceipt
		if err := rows.Scan(&r.ID, &r.FamilyID, &r.FamilyName, &r.DeletedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------- purge ----------

// familyTables 彻底删除家庭时需要按 family_id 清空的业务表（op_logs 单独处理）。
var familyTables = []string{
	"todos", "handovers", "record_revisions", "records",
	"care_plan_logs", "care_plans", "class_sessions", "interest_classes",
	"invites", "entitlements", "event_logs", "pay_orders",
	"members", "babies",
}

// PurgeFamily 彻底删除一个家庭的全部数据（不可恢复）。
// keepRequestID 对应的操作日志行会被保留，作为「彻底删除」这条留痕本身；调用方需在同一事务内写入回执。
func PurgeFamily(ctx context.Context, q DBTX, familyID, keepRequestID string) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM member_notifications WHERE family_id=?`, familyID); err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM api_responses WHERE request_id IN (SELECT request_id FROM op_logs WHERE family_id=? AND request_id<>?)`, familyID, keepRequestID); err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM record_clocks WHERE family_id=?`, familyID); err != nil {
		return err
	}
	for _, t := range familyTables {
		if _, err := q.ExecContext(ctx, `DELETE FROM `+t+` WHERE family_id=?`, familyID); err != nil {
			return err
		}
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM op_logs WHERE family_id=? AND request_id<>?`, familyID, keepRequestID); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, `DELETE FROM families WHERE id=?`, familyID)
	return err
}
