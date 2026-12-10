package service

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/constant"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
)

// MyFamilies 当前用户的有效家庭（附宝宝与成员）与待审批家庭。
func (s *Service) MyFamilies(ctx context.Context, openid string) (active, pending []model.Family, err error) {
	fams, err := repository.ListFamiliesByOpenid(ctx, s.db, openid)
	if err != nil {
		return nil, nil, apperr.Wrap(err, "查询家庭失败")
	}
	active, pending = []model.Family{}, []model.Family{}
	for _, f := range fams {
		switch f.MemberStatus {
		case constant.MemberActive:
			if f.Babies, err = repository.ListBabies(ctx, s.db, f.ID, false); err != nil {
				return nil, nil, apperr.Wrap(err, "查询宝宝失败")
			}
			for i := range f.Babies {
				s.decorateBaby(&f.Babies[i])
			}
			if f.Members, err = repository.ListMembers(ctx, s.db, f.ID, constant.MemberActive); err != nil {
				return nil, nil, apperr.Wrap(err, "查询成员失败")
			}
			for i := range f.Members {
				f.Members[i].Nickname = displayNameOf(f.Members[i].Nickname, f.Members[i].Openid)
				f.Members[i].IsOwner = f.Members[i].Openid == f.OwnerOpenid
			}
			if f.PendingCount, err = repository.CountMembers(ctx, s.db, f.ID, constant.MemberPending); err != nil {
				return nil, nil, apperr.Wrap(err, "查询成员失败")
			}
			active = append(active, f)
		case constant.MemberPending:
			pending = append(pending, f)
		}
	}
	return active, pending, nil
}

// displayNameOf 成员称呼；未填写时显示为「家人·xxxx」。
func displayNameOf(nick, openid string) string {
	if nick != "" {
		return nick
	}
	return defaultNickname(openid)
}

// CreateFamily 创建家庭：创建者成为管理员，可同时建立第一个宝宝档案。
func (s *Service) CreateFamily(ctx context.Context, openid string, key store.IdemKey, in model.FamilyInput) (any, error) {
	name, err := checkText(in.Name, "家庭名称", 1, 64)
	if err != nil {
		return nil, err
	}
	nick, err := optText(in.Nickname, "称呼", 32)
	if err != nil {
		return nil, err
	}
	if nick == "" {
		nick = defaultNickname(openid)
	}
	var baby *model.Baby
	if in.Baby != nil {
		if baby, err = buildBaby(in.Baby, ""); err != nil {
			return nil, err
		}
	}
	babyName := ""
	if baby != nil {
		babyName = baby.Name
	}
	if err := s.secCheck(ctx, openid, name, nick, babyName); err != nil {
		return nil, err
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		n, err := repository.CountOwnedFamilies(ctx, tx, openid)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if n >= constant.MaxCreateFamilies {
			return store.Audit{}, nil, apperr.Limit("最多创建 %d 个家庭", constant.MaxCreateFamilies)
		}
		now := clock.NowMS()
		fam := &model.Family{ID: clock.UUID(), OwnerOpenid: openid, Name: name,
			Status: constant.FamilyActive, MemberLimit: s.cfg.MemberLimitFree, CreatedAt: now}
		if err := repository.InsertFamily(ctx, tx, fam); err != nil {
			return store.Audit{}, nil, err
		}
		m := &model.Member{ID: clock.UUID(), FamilyID: fam.ID, Openid: openid, Nickname: nick,
			Role: constant.RoleAdmin, Status: constant.MemberActive, JoinedAt: now}
		if err := repository.InsertMember(ctx, tx, m); err != nil {
			return store.Audit{}, nil, err
		}
		_ = repository.UpdateUserNickname(ctx, tx, openid, nick)
		created := &model.FamilyCreated{FamilyID: fam.ID}
		if baby != nil {
			baby.ID, baby.FamilyID, baby.CreatedAt = clock.UUID(), fam.ID, now
			if err := repository.InsertBaby(ctx, tx, baby); err != nil {
				return store.Audit{}, nil, err
			}
			created.BabyID = baby.ID
		}
		return store.Audit{FamilyID: fam.ID, Target: fam.ID, Detail: map[string]any{"name": name}}, created, nil
	})
}

// UpdateFamily 重命名家庭（管理员）。
func (s *Service) UpdateFamily(ctx context.Context, openid string, key store.IdemKey, familyID, name string) (any, error) {
	name, err := checkText(name, "家庭名称", 1, 64)
	if err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, name); err != nil {
		return nil, err
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin); err != nil {
			return store.Audit{}, nil, err
		}
		if _, err := requireFamilyActive(ctx, tx, familyID); err != nil {
			return store.Audit{}, nil, err
		}
		if err := repository.UpdateFamilyName(ctx, tx, familyID, name); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: familyID, Detail: map[string]any{"name": name}}, &model.Ack{OK: true}, nil
	})
}

// CreateInvite 生成 6 位宝宝码（24 小时有效）。生成新码的同时作废旧码；仅管理员。
func (s *Service) CreateInvite(ctx context.Context, openid string, key store.IdemKey, familyID, role string) (any, error) {
	if role == "" {
		role = constant.RoleViewer
	}
	if role != constant.RoleRecorder && role != constant.RoleViewer {
		return nil, apperr.Invalid("邀请角色无效")
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin); err != nil {
			return store.Audit{}, nil, err
		}
		if _, err := requireFamilyActive(ctx, tx, familyID); err != nil {
			return store.Audit{}, nil, err
		}
		if err := repository.DeactivateInvites(ctx, tx, familyID); err != nil {
			return store.Audit{}, nil, err
		}
		now := clock.NowMS()
		var lastErr error
		for i := 0; i < 5; i++ {
			inv := &model.Invite{ID: clock.UUID(), FamilyID: familyID, Code: clock.RandomDigits(6), Role: role,
				Status: constant.InviteActive, CreatedBy: openid, ExpireAt: now + constant.InviteTTLMS, CreatedAt: now}
			lastErr = repository.InsertInvite(ctx, tx, inv)
			if lastErr == nil {
				return store.Audit{FamilyID: familyID, Target: inv.ID, Detail: map[string]any{"role": role}}, inv, nil
			}
			if !repository.IsDuplicate(lastErr) {
				return store.Audit{}, nil, lastErr
			}
		}
		return store.Audit{}, nil, apperr.Wrap(lastErr, "生成宝宝码失败")
	})
}

// PreviewInvite 输码/扫码后先展示将加入的家庭，再由用户确认申请。
func (s *Service) PreviewInvite(ctx context.Context, openid, code string) (*model.InvitePreview, error) {
	if openid == "" {
		return nil, apperr.Unauthorized("请先登录")
	}
	inv, err := repository.GetActiveInviteByCode(ctx, s.db, code, clock.NowMS())
	if errors.Is(err, repository.ErrNotFound) {
		return nil, apperr.NotFound("宝宝码无效或已过期")
	}
	if err != nil {
		return nil, apperr.Wrap(err, "查询宝宝码失败")
	}
	fam, err := repository.GetFamily(ctx, s.db, inv.FamilyID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && fam.Status != constant.FamilyActive) {
		return nil, apperr.NotFound("宝宝码无效或已过期")
	}
	if err != nil {
		return nil, apperr.Wrap(err, "查询家庭失败")
	}
	preview := &model.InvitePreview{FamilyID: fam.ID, FamilyName: fam.Name, Role: inv.Role}
	if babies, err := repository.ListBabies(ctx, s.db, fam.ID, false); err == nil && len(babies) > 0 {
		preview.BabyName = babies[0].Name
	}
	return preview, nil
}

// InviteQRCode 为有效宝宝码生成小程序码（scene=c=宝宝码，落地到加入页）。
func (s *Service) InviteQRCode(ctx context.Context, openid, code string) ([]byte, error) {
	if openid == "" {
		return nil, apperr.Unauthorized("请先登录")
	}
	inv, err := repository.GetActiveInviteByCode(ctx, s.db, code, clock.NowMS())
	if err != nil {
		return nil, apperr.NotFound("宝宝码无效或已过期")
	}
	if _, err := s.requireMember(ctx, s.db, inv.FamilyID, openid, constant.RoleAdmin); err != nil {
		return nil, err
	}
	if !s.wx.Enabled() {
		return nil, apperr.Unavailable("未配置微信凭证，暂不能生成小程序码；可直接把 6 位宝宝码发给家人")
	}
	return s.wx.QRCode(ctx, "c="+code, "pages/setup/index")
}

// Join 申请加入家庭：需有效宝宝码；加入后为待审批状态，由管理员审批。
func (s *Service) Join(ctx context.Context, openid string, key store.IdemKey, familyID, code, nickname string) (any, error) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return nil, apperr.Invalid("请输入 6 位宝宝码")
	}
	nickname, err := optText(nickname, "称呼", 32)
	if err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, nickname); err != nil {
		return nil, err
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		var locked string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM families WHERE id=? FOR UPDATE`, familyID).Scan(&locked); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return store.Audit{}, nil, apperr.NotFound("宝宝码无效或已过期")
			}
			return store.Audit{}, nil, err
		}
		fam, err := repository.GetFamily(ctx, tx, familyID)
		if errors.Is(err, repository.ErrNotFound) {
			return store.Audit{}, nil, apperr.NotFound("宝宝码无效或已过期")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if fam.Status != constant.FamilyActive {
			return store.Audit{}, nil, apperr.Forbidden("该家庭已解散")
		}
		now := clock.NowMS()
		existing, err := repository.GetMember(ctx, tx, familyID, openid)
		if err != nil && !errors.Is(err, repository.ErrNotFound) {
			return store.Audit{}, nil, err
		}
		if existing != nil && existing.Status != constant.MemberRemoved {
			if nickname != "" {
				_ = repository.UpdateMemberNickname(ctx, tx, familyID, openid, nickname)
			}
			res := &model.JoinResult{MemberID: existing.ID, Status: existing.Status, Role: existing.Role}
			return store.Audit{FamilyID: familyID, Target: existing.ID, Detail: map[string]any{"status": existing.Status}}, res, nil
		}
		inv, err := repository.GetActiveInviteByCode(ctx, tx, code, now)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && inv.FamilyID != familyID) {
			return store.Audit{}, nil, apperr.NotFound("宝宝码无效或已过期")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		n, err := repository.CountMembers(ctx, tx, familyID, constant.MemberActive)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if n >= fam.MemberLimit {
			return store.Audit{}, nil, apperr.Limit("该家庭成员已满（上限 %d 人）", fam.MemberLimit)
		}
		if nickname == "" {
			nickname = defaultNickname(openid)
		}
		m := &model.Member{ID: clock.UUID(), FamilyID: familyID, Openid: openid, Nickname: nickname,
			Role: inv.Role, InvitedBy: inv.CreatedBy, Status: constant.MemberPending, JoinedAt: now}
		if err := repository.UpsertPendingMember(ctx, tx, m); err != nil {
			return store.Audit{}, nil, err
		}
		saved, err := repository.GetMember(ctx, tx, familyID, openid)
		if err != nil {
			return store.Audit{}, nil, err
		}
		admins, err := adminOpenids(ctx, tx, familyID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		for _, admin := range admins {
			if err := enqueueMemberNotification(ctx, tx, familyID, saved.ID, admin, "join_request", constant.MemberPending); err != nil {
				return store.Audit{}, nil, err
			}
		}
		return store.Audit{FamilyID: familyID, Target: saved.ID, Detail: map[string]any{"role": saved.Role}},
			&model.JoinResult{MemberID: saved.ID, Status: constant.MemberPending, Role: saved.Role}, nil
	})
}

// JoinStatus 调用者在某家庭的成员状态：active / pending / none。
func (s *Service) JoinStatus(ctx context.Context, openid, familyID string) (string, error) {
	if _, err := requireFamilyActive(ctx, s.db, familyID); err != nil {
		return "", err
	}
	m, err := repository.GetMember(ctx, s.db, familyID, openid)
	if errors.Is(err, repository.ErrNotFound) {
		return "none", nil
	}
	if err != nil {
		return "", apperr.Wrap(err, "查询成员失败")
	}
	if m.Status == constant.MemberRemoved {
		return "none", nil
	}
	return m.Status, nil
}

// Approve 审批加入申请（管理员）。通过时可直接指定角色；受成员上限约束。
func (s *Service) Approve(ctx context.Context, openid string, key store.IdemKey, familyID, memberID string, approve bool, role string) (any, error) {
	if role != "" && !constant.Roles[role] {
		return nil, apperr.Invalid("角色无效")
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin); err != nil {
			return store.Audit{}, nil, err
		}
		var locked string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM families WHERE id=? FOR UPDATE`, familyID).Scan(&locked); err != nil {
			return store.Audit{}, nil, err
		}
		fam, err := requireFamilyActive(ctx, tx, familyID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		m, err := repository.GetMemberByID(ctx, tx, memberID)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && m.FamilyID != familyID) {
			return store.Audit{}, nil, apperr.NotFound("成员不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if m.Status != constant.MemberPending {
			return store.Audit{}, nil, apperr.Conflict("该申请已处理")
		}
		now := clock.NowMS()
		if !approve {
			if err := repository.UpdateMemberStatus(ctx, tx, m.ID, constant.MemberRemoved, now); err != nil {
				return store.Audit{}, nil, err
			}
			if err := enqueueMemberNotification(ctx, tx, familyID, m.ID, m.Openid, "join_result", constant.MemberRemoved); err != nil {
				return store.Audit{}, nil, err
			}
			return store.Audit{FamilyID: familyID, Target: m.ID, Detail: map[string]any{"approve": false}}, &model.Ack{OK: true}, nil
		}
		if role == "" {
			role = m.Role
		}
		n, err := repository.CountMembers(ctx, tx, familyID, constant.MemberActive)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if n >= fam.MemberLimit {
			return store.Audit{}, nil, apperr.Limit("家庭成员已达上限（%d 人）", fam.MemberLimit)
		}
		if err := repository.UpdateMemberRole(ctx, tx, m.ID, role); err != nil {
			return store.Audit{}, nil, err
		}
		if err := repository.UpdateMemberStatus(ctx, tx, m.ID, constant.MemberActive, now); err != nil {
			return store.Audit{}, nil, err
		}
		if err := enqueueMemberNotification(ctx, tx, familyID, m.ID, m.Openid, "join_result", constant.MemberActive); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: m.ID, Detail: map[string]any{"approve": true, "role": role}}, &model.Ack{OK: true}, nil
	})
}

// ChangeMemberRole 调整成员角色或移除成员（TDD：PUT /api/members/{id}/role）。
//   - 管理员可调整其他有效成员的角色、移除除创建者以外的成员；
//   - 任何成员都可以对自己传 remove=true 退出家庭，但管理员需先转让或解散。
func (s *Service) ChangeMemberRole(ctx context.Context, openid string, key store.IdemKey, memberID, role string, remove bool) (any, error) {
	if !remove && !constant.Roles[role] {
		return nil, apperr.Invalid("角色无效")
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := repository.GetMemberByID(ctx, tx, memberID)
		if errors.Is(err, repository.ErrNotFound) {
			return store.Audit{}, nil, apperr.NotFound("成员不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		self, err := s.requireMember(ctx, tx, m.FamilyID, openid)
		if err != nil {
			return store.Audit{}, nil, err
		}
		fam, err := repository.GetFamily(ctx, tx, m.FamilyID)
		if err != nil {
			return store.Audit{}, nil, apperr.Wrap(err, "查询家庭失败")
		}
		now := clock.NowMS()
		if remove {
			if m.Openid == openid {
				if self.Role == constant.RoleAdmin {
					return store.Audit{}, nil, apperr.Forbidden("管理员请先转让家庭或解散家庭")
				}
			} else if self.Role != constant.RoleAdmin {
				return store.Audit{}, nil, apperr.Forbidden("仅管理员可移除成员")
			} else if m.Openid == fam.OwnerOpenid {
				return store.Audit{}, nil, apperr.Forbidden("不能移除家庭创建者")
			}
			if m.Status == constant.MemberRemoved {
				return store.Audit{FamilyID: m.FamilyID, Target: m.ID}, &model.Ack{OK: true}, nil
			}
			if err := repository.UpdateMemberStatus(ctx, tx, m.ID, constant.MemberRemoved, now); err != nil {
				return store.Audit{}, nil, err
			}
			return store.Audit{FamilyID: m.FamilyID, Target: m.ID, Detail: map[string]any{"removed": true}}, &model.Ack{OK: true}, nil
		}
		if self.Role != constant.RoleAdmin {
			return store.Audit{}, nil, apperr.Forbidden("仅管理员可调整角色")
		}
		if m.Openid == fam.OwnerOpenid {
			return store.Audit{}, nil, apperr.Forbidden("家庭创建者的角色不可更改")
		}
		if m.Status != constant.MemberActive {
			return store.Audit{}, nil, apperr.Conflict("只能调整已生效成员的角色")
		}
		if err := repository.UpdateMemberRole(ctx, tx, m.ID, role); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: m.FamilyID, Target: m.ID, Detail: map[string]any{"role": role}}, &model.Ack{OK: true}, nil
	})
}

// Transfer 把家庭转让给另一位有效成员；原创建者降为记录者（仅创建者）。
func (s *Service) Transfer(ctx context.Context, openid string, key store.IdemKey, familyID, memberID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		self, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin)
		if err != nil {
			return store.Audit{}, nil, err
		}
		fam, err := requireFamilyActive(ctx, tx, familyID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if fam.OwnerOpenid != openid {
			return store.Audit{}, nil, apperr.Forbidden("仅家庭创建者可转让家庭")
		}
		target, err := repository.GetMemberByID(ctx, tx, memberID)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && (target.FamilyID != familyID || target.Status != constant.MemberActive)) {
			return store.Audit{}, nil, apperr.NotFound("成员不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if target.Openid == openid {
			return store.Audit{}, nil, apperr.Invalid("不能转让给自己")
		}
		if err := repository.TransferOwner(ctx, tx, familyID, target.Openid); err != nil {
			return store.Audit{}, nil, err
		}
		if err := repository.UpdateMemberRole(ctx, tx, target.ID, constant.RoleAdmin); err != nil {
			return store.Audit{}, nil, err
		}
		if err := repository.UpdateMemberRole(ctx, tx, self.ID, constant.RoleRecorder); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: memberID, Detail: map[string]any{"newOwner": target.Nickname}}, &model.Ack{OK: true}, nil
	})
}

// Dissolve 解散家庭：进入 30 天回收站，期间创建者可恢复或彻底删除（仅创建者）。
func (s *Service) Dissolve(ctx context.Context, openid string, key store.IdemKey, familyID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin); err != nil {
			return store.Audit{}, nil, err
		}
		fam, err := requireFamilyActive(ctx, tx, familyID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if fam.OwnerOpenid != openid {
			return store.Audit{}, nil, apperr.Forbidden("仅家庭创建者可解散家庭")
		}
		now := clock.NowMS()
		if err := repository.SetFamilyStatus(ctx, tx, familyID, constant.FamilyDissolved, now); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: familyID, Detail: map[string]any{"dissolveAt": now}},
			map[string]any{"ok": true, "purgeAt": now + constant.RecycleBinMS}, nil
	})
}

// Restore 从回收站恢复家庭（仅创建者，30 天内）。
func (s *Service) Restore(ctx context.Context, openid string, key store.IdemKey, familyID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		fam, err := s.ownerFamily(ctx, tx, openid, familyID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if fam.Status != constant.FamilyDissolved {
			return store.Audit{}, nil, apperr.Conflict("家庭不在回收站中")
		}
		if fam.DissolveAt+constant.RecycleBinMS < clock.NowMS() {
			return store.Audit{}, nil, apperr.NotFound("家庭已彻底删除")
		}
		if err := repository.SetFamilyStatus(ctx, tx, familyID, constant.FamilyActive, 0); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: familyID}, &model.Ack{OK: true}, nil
	})
}

// PurgeFamily 彻底删除已解散的家庭并出具回执（仅创建者）。
func (s *Service) PurgeFamily(ctx context.Context, openid string, key store.IdemKey, familyID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		fam, err := s.ownerFamily(ctx, tx, openid, familyID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if fam.Status != constant.FamilyDissolved {
			return store.Audit{}, nil, apperr.Conflict("请先解散家庭，再彻底删除")
		}
		now := clock.NowMS()
		if err := purgeFamilyTx(ctx, tx, fam, key.RequestID); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: familyID, Detail: map[string]any{"receiptAt": now}},
			map[string]any{"ok": true, "receipt": model.DeletionReceipt{Openid: openid, FamilyID: familyID, FamilyName: fam.Name, DeletedAt: now}}, nil
	})
}

// ownerFamily 读取家庭并确认调用者是创建者；家庭在回收站时仍允许其操作。
func (s *Service) ownerFamily(ctx context.Context, q store.DBTX, openid, familyID string) (*model.Family, error) {
	m, err := repository.GetMember(ctx, q, familyID, openid)
	if err != nil || m.Status != constant.MemberActive {
		return nil, apperr.Forbidden("成员资格无效")
	}
	fam, err := repository.GetFamily(ctx, q, familyID)
	if err != nil {
		return nil, apperr.Wrap(err, "查询家庭失败")
	}
	if fam.OwnerOpenid != openid {
		return nil, apperr.Forbidden("仅家庭创建者可执行该操作")
	}
	return fam, nil
}

// purgeFamilyTx 在事务内彻底删除家庭数据并写入回执；保留当前请求自己的操作日志行。
func purgeFamilyTx(ctx context.Context, tx *sql.Tx, fam *model.Family, keepRequestID string) error {
	if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO family_file_cleanup(family_id,created_at) VALUES(?,?)`, fam.ID, clock.NowMS()); err != nil {
		return err
	}
	if err := repository.PurgeFamily(ctx, tx, fam.ID, keepRequestID); err != nil {
		return err
	}
	return repository.InsertReceipt(ctx, tx, &model.DeletionReceipt{
		Openid: fam.OwnerOpenid, FamilyID: fam.ID, FamilyName: fam.Name, DeletedAt: clock.NowMS()})
}

// PurgeExpired 清理进入回收站超过 30 天的家庭（cron 每日执行，幂等）。
func (s *Service) PurgeExpired(ctx context.Context) error {
	fams, err := repository.ListExpiredDissolved(ctx, s.db, clock.NowMS()-constant.RecycleBinMS, 100)
	if err != nil {
		return err
	}
	for i := range fams {
		f := fams[i]
		key := store.IdemKey{RequestID: "cron-purge-" + f.ID, FamilyID: f.ID, Actor: "system", Action: "family.purge"}
		if _, _, err := s.idem.Run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
			if err := purgeFamilyTx(ctx, tx, &f, key.RequestID); err != nil {
				return store.Audit{}, nil, err
			}
			return store.Audit{FamilyID: f.ID, Target: f.ID}, nil, nil
		}); err != nil {
			return err
		}
		if s.log != nil {
			s.log.Info("family purged", "familyId", f.ID)
		}
	}
	return nil
}

// FamilyLogs 操作日志仅向管理员开放，防止只读成员绕过历史限制。
func (s *Service) FamilyLogs(ctx context.Context, openid, familyID string, before int64, limit int) ([]model.OpLog, error) {
	if _, err := s.requireMember(ctx, s.db, familyID, openid, constant.RoleAdmin); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	logs, err := repository.ListOpLogs(ctx, s.db, familyID, before, limit)
	if err != nil {
		return nil, apperr.Wrap(err, "查询操作日志失败")
	}
	names, _ := memberNames(ctx, s.db, familyID)
	for i := range logs {
		if logs[i].Actor == "system" {
			logs[i].ActorName = "系统"
		} else {
			logs[i].ActorName = names.of(logs[i].Actor)
		}
	}
	return logs, nil
}

// ListReceipts 当前用户收到的彻底删除回执。
func (s *Service) ListReceipts(ctx context.Context, openid string) ([]model.DeletionReceipt, error) {
	list, err := repository.ListReceipts(ctx, s.db, openid, 50)
	if err != nil {
		return nil, apperr.Wrap(err, "查询回执失败")
	}
	return list, nil
}

// DeleteAccount 注销账号：本人创建的家庭先解散再彻底删除并出具回执；在其它家庭中仅退出成员资格。
func (s *Service) DeleteAccount(ctx context.Context, openid string, key store.IdemKey) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		fams, err := repository.ListFamiliesByOpenid(ctx, tx, openid)
		if err != nil {
			return store.Audit{}, nil, err
		}
		purged := []string{}
		for _, f := range fams {
			if f.IsOwner {
				now := clock.NowMS()
				if f.Status == constant.FamilyActive {
					if err := repository.SetFamilyStatus(ctx, tx, f.ID, constant.FamilyDissolved, now); err != nil {
						return store.Audit{}, nil, err
					}
				}
				if err := purgeFamilyTx(ctx, tx, &f, key.RequestID); err != nil {
					return store.Audit{}, nil, err
				}
				purged = append(purged, f.Name)
				continue
			}
			if m, err := repository.GetMember(ctx, tx, f.ID, openid); err == nil {
				_ = repository.UpdateMemberStatus(ctx, tx, m.ID, constant.MemberRemoved, clock.NowMS())
			} else if !errors.Is(err, repository.ErrNotFound) {
				return store.Audit{}, nil, err
			}
		}
		if err := repository.DeleteUser(ctx, tx, openid); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{Detail: map[string]any{"purged": purged}}, map[string]any{"ok": true, "purgedFamilies": purged}, nil
	})
}

// CleanupFamilyFiles 只处理已提交的删除任务；文件系统失败时保留任务供下次重试。
func (s *Service) CleanupFamilyFiles(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT family_id FROM family_file_cleanup ORDER BY created_at LIMIT 100`)
	if err != nil {
		return err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = os.RemoveAll(filepath.Join(s.cfg.Upload.Dir, id)); err != nil {
			return err
		}
		if _, err = s.db.ExecContext(ctx, `DELETE FROM family_file_cleanup WHERE family_id=?`, id); err != nil {
			return err
		}
	}
	return nil
}
