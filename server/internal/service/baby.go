package service

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/constant"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
)

// buildBaby 校验宝宝输入。familyID 为空时不接受头像（创建家庭时家庭 ID 尚未生成）。
func buildBaby(in *model.BabyInput, familyID string) (*model.Baby, error) {
	name, err := checkText(in.Name, "宝宝姓名", 1, 32)
	if err != nil {
		return nil, err
	}
	birthday := strings.TrimSpace(in.Birthday)
	if _, err := clock.ParseDate(birthday); err != nil {
		return nil, apperr.Invalid("生日格式应为 YYYY-MM-DD")
	}
	today := clock.Today()
	if birthday > today {
		return nil, apperr.Invalid("生日不能晚于今天")
	}
	if birthday < clock.AddDays(today, -30*365) {
		return nil, apperr.Invalid("生日超出合理范围")
	}
	avatar, err := normalizeFile(familyID, in.AvatarURL)
	if err != nil {
		return nil, err
	}
	return &model.Baby{Name: name, Birthday: birthday, AvatarURL: avatar}, nil
}

// CreateBaby 新增宝宝（管理员 / 记录者）。宝宝姓名、生日、照片均由用户主动填写，不设默认值。
func (s *Service) CreateBaby(ctx context.Context, openid string, key store.IdemKey, familyID string, in model.BabyInput) (any, error) {
	baby, err := buildBaby(&in, familyID)
	if err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, baby.Name); err != nil {
		return nil, err
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder); err != nil {
			return store.Audit{}, nil, err
		}
		if _, err := requireFamilyActive(ctx, tx, familyID); err != nil {
			return store.Audit{}, nil, err
		}
		baby.ID, baby.FamilyID, baby.CreatedAt = clock.UUID(), familyID, clock.NowMS()
		if err := repository.InsertBaby(ctx, tx, baby); err != nil {
			return store.Audit{}, nil, err
		}
		out := *baby
		s.decorateBaby(&out)
		return store.Audit{FamilyID: familyID, Target: baby.ID, Detail: map[string]any{"name": baby.Name}}, &out, nil
	})
}

// UpdateBaby 编辑宝宝（管理员 / 记录者）。
func (s *Service) UpdateBaby(ctx context.Context, openid string, key store.IdemKey, familyID, babyID string, in model.BabyInput) (any, error) {
	baby, err := buildBaby(&in, familyID)
	if err != nil {
		return nil, err
	}
	if err := s.secCheck(ctx, openid, baby.Name); err != nil {
		return nil, err
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder); err != nil {
			return store.Audit{}, nil, err
		}
		existing, err := requireBaby(ctx, tx, familyID, babyID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		baby.ID, baby.FamilyID, baby.CreatedAt = existing.ID, familyID, existing.CreatedAt
		if err := repository.UpdateBaby(ctx, tx, baby); err != nil {
			return store.Audit{}, nil, err
		}
		out := *baby
		s.decorateBaby(&out)
		return store.Audit{FamilyID: familyID, Target: baby.ID, Detail: map[string]any{"name": baby.Name}}, &out, nil
	})
}

// DeleteBaby 删除宝宝：进入 30 天回收站（仅管理员）。
func (s *Service) DeleteBaby(ctx context.Context, openid string, key store.IdemKey, familyID, babyID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin); err != nil {
			return store.Audit{}, nil, err
		}
		b, err := requireBaby(ctx, tx, familyID, babyID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		now := clock.NowMS()
		if err := repository.SetBabyDeleted(ctx, tx, b.ID, true, now); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: b.ID, Detail: map[string]any{"name": b.Name}},
			map[string]any{"ok": true, "purgeAt": now + constant.RecycleBinMS}, nil
	})
}

// RestoreBaby 从回收站恢复宝宝（仅管理员，30 天内）。
func (s *Service) RestoreBaby(ctx context.Context, openid string, key store.IdemKey, familyID, babyID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin); err != nil {
			return store.Audit{}, nil, err
		}
		b, err := repository.GetBabyByID(ctx, tx, babyID)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && b.FamilyID != familyID) {
			return store.Audit{}, nil, apperr.NotFound("宝宝不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !b.IsDeleted {
			return store.Audit{}, nil, apperr.Conflict("宝宝不在回收站中")
		}
		var deletedAt sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT deleted_at FROM babies WHERE id=?`, b.ID).Scan(&deletedAt); err != nil {
			return store.Audit{}, nil, err
		}
		if !deletedAt.Valid || deletedAt.Int64+constant.RecycleBinMS < clock.NowMS() {
			return store.Audit{}, nil, apperr.NotFound("宝宝恢复期限已过")
		}
		if err := repository.SetBabyDeleted(ctx, tx, b.ID, false, 0); err != nil {
			return store.Audit{}, nil, err
		}
		out := *b
		out.IsDeleted = false
		s.decorateBaby(&out)
		return store.Audit{FamilyID: familyID, Target: b.ID}, &out, nil
	})
}

// PurgeDeletedBabies 彻底清理回收站中超过 30 天的宝宝及其全部数据（cron 每日执行，幂等）。
func (s *Service) PurgeDeletedBabies(ctx context.Context) error {
	ids, err := repository.ListExpiredDeletedBabies(ctx, s.db, clock.NowMS()-constant.RecycleBinMS, 100)
	if err != nil {
		return err
	}
	for _, id := range ids {
		key := store.IdemKey{RequestID: "cron-baby-purge-" + id, Actor: "system", Action: "baby.purge"}
		if _, _, err := s.idem.Run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
			familyID, err := repository.PurgeBaby(ctx, tx, id)
			if err != nil {
				return store.Audit{}, nil, err
			}
			return store.Audit{FamilyID: familyID, Target: id}, nil, nil
		}); err != nil {
			return err
		}
	}
	return nil
}
