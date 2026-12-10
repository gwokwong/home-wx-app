package service

import (
	"context"
	"database/sql"
	"errors"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/constant"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
)

// TodoInput 指派/修改一次性待办：必须指定责任人与截止时间。
type TodoInput struct {
	HandoverID     string `json:"handoverId"`
	BabyID         string `json:"babyId"`
	AssigneeOpenid string `json:"assigneeOpenid"`
	Content        string `json:"content"`
	DueAt          int64  `json:"dueAt"`
}

const (
	maxTodoContent  = 200
	maxTodoAheadMS  = int64(365 * 24 * 60 * 60 * 1000)
	todoListDefault = 50
	todoListMax     = 200
)

// validateTodo 校验待办输入。
func (s *Service) validateTodo(ctx context.Context, q store.DBTX, familyID string, in *TodoInput) error {
	var err error
	if in.Content, err = checkText(in.Content, "待办内容", 1, maxTodoContent); err != nil {
		return err
	}
	if in.DueAt <= 0 {
		return apperr.Invalid("请选择截止时间")
	}
	if now := clock.NowMS(); in.DueAt > now+maxTodoAheadMS {
		return apperr.Invalid("截止时间不能超过一年")
	}
	if in.AssigneeOpenid == "" {
		return apperr.Invalid("请指定责任人")
	}
	return s.requireActiveMember(ctx, q, familyID, in.AssigneeOpenid)
}

// AssignTodo 指派待办（管理员 / 记录者）：可在交班卡内添加，也可手动添加。
func (s *Service) AssignTodo(ctx context.Context, openid string, key store.IdemKey, familyID string, in TodoInput) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder); err != nil {
			return store.Audit{}, nil, err
		}
		if err := s.secCheck(ctx, openid, in.Content); err != nil {
			return store.Audit{}, nil, err
		}
		if err := s.validateTodo(ctx, tx, familyID, &in); err != nil {
			return store.Audit{}, nil, err
		}
		babyID := in.BabyID
		if in.HandoverID != "" {
			h, err := repository.GetHandover(ctx, tx, in.HandoverID)
			if errors.Is(err, repository.ErrNotFound) || (err == nil && h.FamilyID != familyID) {
				return store.Audit{}, nil, apperr.NotFound("交班卡不存在")
			}
			if err != nil {
				return store.Audit{}, nil, err
			}
			babyID = h.BabyID
		}
		if _, err := requireBaby(ctx, tx, familyID, babyID); err != nil {
			return store.Audit{}, nil, err
		}
		now := clock.NowMS()
		t := &model.Todo{ID: clock.UUID(), HandoverID: in.HandoverID, FamilyID: familyID, BabyID: babyID,
			AssigneeOpenid: in.AssigneeOpenid, Content: in.Content, DueAt: in.DueAt,
			Status: constant.TodoPending, CreatedBy: openid, CreatedAt: now, UpdatedAt: now}
		if err := repository.InsertTodo(ctx, tx, t); err != nil {
			return store.Audit{}, nil, err
		}
		names, _ := memberNames(ctx, tx, familyID)
		out := []model.Todo{*t}
		s.decorateTodos(out, names)
		return store.Audit{FamilyID: familyID, Target: t.ID, Detail: map[string]any{"assignee": in.AssigneeOpenid, "dueAt": in.DueAt}}, &out[0], nil
	})
}

// decorateTodos 补全责任人、创建人、完成人的称呼。
func (s *Service) decorateTodos(list []model.Todo, names nameMap) {
	for i := range list {
		list[i].AssigneeName = names.of(list[i].AssigneeOpenid)
		list[i].CreatorName = names.of(list[i].CreatedBy)
		list[i].DoneByName = names.of(list[i].DoneBy)
	}
}

// ListTodos 待办列表。只读者只能看到指派给自己的未闭环待办。
func (s *Service) ListTodos(ctx context.Context, openid, familyID, babyID string, openOnly bool, limit int) ([]model.Todo, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = todoListDefault
	}
	limit = min(limit, todoListMax)
	assignee := ""
	if m.Role == constant.RoleViewer {
		assignee, openOnly = openid, true
	}
	list, err := repository.ListTodos(ctx, s.db, familyID, babyID, assignee, openOnly, limit)
	if err != nil {
		return nil, apperr.Wrap(err, "查询待办失败")
	}
	names, _ := memberNames(ctx, s.db, familyID)
	s.decorateTodos(list, names)
	return list, nil
}

// todoFor 取待办并校验归属；roles 限制可操作的角色。
func (s *Service) todoFor(ctx context.Context, q store.DBTX, openid, familyID, todoID string, roles ...string) (*model.Member, *model.Todo, error) {
	m, err := s.requireMember(ctx, q, familyID, openid, roles...)
	if err != nil {
		return nil, nil, err
	}
	t, err := repository.GetTodo(ctx, q, todoID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && t.FamilyID != familyID) {
		return nil, nil, apperr.NotFound("待办不存在")
	}
	if err != nil {
		return nil, nil, apperr.Wrap(err, "查询待办失败")
	}
	return m, t, nil
}

// StartTodo 认领并开始处理待办：待认领 / 已逾期 → 进行中（责任人本人或管理员）。
func (s *Service) StartTodo(ctx context.Context, openid string, key store.IdemKey, familyID, todoID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, t, err := s.todoFor(ctx, tx, openid, familyID, todoID, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if m.Role != constant.RoleAdmin && t.AssigneeOpenid != openid {
			return store.Audit{}, nil, apperr.Forbidden("只有责任人可以开始处理")
		}
		if t.Status == constant.TodoDoing {
			return store.Audit{FamilyID: familyID, Target: t.ID}, &model.Ack{OK: true}, nil
		}
		ok, err := repository.UpdateTodoStatus(ctx, tx, t.ID, constant.TodoDoing, "", 0, clock.NowMS(), constant.TodoPending, constant.TodoOverdue)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !ok {
			return store.Audit{}, nil, apperr.Conflict("待办已闭环，不能开始处理")
		}
		return store.Audit{FamilyID: familyID, Target: t.ID, Detail: map[string]any{"status": constant.TodoDoing}}, &model.Ack{OK: true}, nil
	})
}

// CompleteTodo 完成待办并留痕（管理员 / 记录者）。
func (s *Service) CompleteTodo(ctx context.Context, openid string, key store.IdemKey, familyID, todoID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		t, err := repository.GetTodo(ctx, tx, todoID)
		if errors.Is(err, repository.ErrNotFound) || (err == nil && t.FamilyID != familyID) {
			return store.Audit{}, nil, apperr.NotFound("待办不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if m.Role != constant.RoleAdmin && t.AssigneeOpenid != openid {
			return store.Audit{}, nil, apperr.Forbidden("仅责任人或管理员可完成待办")
		}
		now := clock.NowMS()
		ok, err := repository.UpdateTodoStatus(ctx, tx, t.ID, constant.TodoDone, openid, now, now, constant.TodoPending, constant.TodoDoing, constant.TodoOverdue)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !ok {
			return store.Audit{FamilyID: familyID, Target: t.ID}, &model.Ack{OK: true}, nil // 已完成：幂等返回
		}
		onTime := now <= t.DueAt
		return store.Audit{FamilyID: familyID, Target: t.ID, Detail: map[string]any{"doneBy": openid, "onTime": onTime}},
			map[string]any{"ok": true, "doneAt": now, "onTime": onTime}, nil
	})
}

// UpdateTodo 修改待办内容、截止时间或责任人（管理员或创建人）。
func (s *Service) UpdateTodo(ctx context.Context, openid string, key store.IdemKey, familyID, todoID string, in TodoInput) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		_, t, err := s.todoFor(ctx, tx, openid, familyID, todoID, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin); err != nil && t.CreatedBy != openid {
			return store.Audit{}, nil, apperr.Forbidden("只有创建人或管理员可以修改待办")
		}
		if t.Status == constant.TodoDone {
			return store.Audit{}, nil, apperr.Conflict("待办已完成，不能修改")
		}
		if err := s.secCheck(ctx, openid, in.Content); err != nil {
			return store.Audit{}, nil, err
		}
		if err := s.validateTodo(ctx, tx, familyID, &in); err != nil {
			return store.Audit{}, nil, err
		}
		if err := repository.UpdateTodoFields(ctx, tx, t.ID, in.Content, in.AssigneeOpenid, in.DueAt, clock.NowMS()); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: t.ID, Detail: map[string]any{"assignee": in.AssigneeOpenid, "dueAt": in.DueAt}}, &model.Ack{OK: true}, nil
	})
}

// CancelTodo 取消待办（管理员或创建人）：直接删除并留痕。
func (s *Service) CancelTodo(ctx context.Context, openid string, key store.IdemKey, familyID, todoID string) (any, error) {
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		_, t, err := s.todoFor(ctx, tx, openid, familyID, todoID, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if t.CreatedBy != openid {
			if _, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin); err != nil {
				return store.Audit{}, nil, apperr.Forbidden("只有创建人或管理员可以取消待办")
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM todos WHERE id=?`, t.ID); err != nil {
			return store.Audit{}, nil, err
		}
		return store.Audit{FamilyID: familyID, Target: t.ID, Detail: map[string]any{"cancelled": true}}, &model.Ack{OK: true}, nil
	})
}

// ScanTodos 逾期扫描（cron，每 5 分钟）：超过截止时间 30 分钟仍未闭环的待办标记为逾期，并通知管理员。
func (s *Service) ScanTodos(ctx context.Context) error {
	now := clock.NowMS()
	list, err := repository.ListOverdueTodos(ctx, s.db, now, constant.TodoEscalateMS)
	if err != nil {
		return err
	}
	for _, t := range list {
		if err := repository.MarkTodoOverdue(ctx, s.db, t.ID, now); err != nil {
			return err
		}
		admins, _ := adminOpenids(ctx, s.db, t.FamilyID)
		s.notify(ctx, "todo", admins, map[string]string{"baby": "", "content": t.Content, "time": formatClock(t.DueAt)},
			"pages/handover/index")
	}
	return nil
}

// TodoReceipts 待办回执留痕：某待办的全部状态变更记录。
func (s *Service) TodoReceipts(ctx context.Context, openid, familyID, todoID string) ([]model.OpLog, error) {
	if _, err := s.requireMember(ctx, s.db, familyID, openid); err != nil {
		return nil, err
	}
	logs, err := repository.ListOpLogs(ctx, s.db, familyID, 0, 500)
	if err != nil {
		return nil, apperr.Wrap(err, "查询操作日志失败")
	}
	out := []model.OpLog{}
	for _, l := range logs {
		if l.Target == todoID {
			out = append(out, l)
		}
	}
	names, _ := memberNames(ctx, s.db, familyID)
	for i := range out {
		out[i].ActorName = names.of(out[i].Actor)
	}
	return out, nil
}
