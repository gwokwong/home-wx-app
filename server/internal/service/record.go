package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/constant"
	"familyhandover/internal/model"
	"familyhandover/internal/repository"
	"familyhandover/internal/store"
)

const (
	maxParamsBytes  = 2048
	dayMS           = int64(24 * 60 * 60 * 1000) // 一天的毫秒数
	recordsLookback = 3 * 365 * dayMS
	revisionsToKeep = 10
)

// RecordUpdate 在线编辑记录：params / occurredAt 可改；isDeleted=true 为删除（墓碑）。
type RecordUpdate struct {
	Params     json.RawMessage `json:"params,omitempty"`
	OccurredAt int64           `json:"occurredAt,omitempty"`
	UpdatedAt  int64           `json:"updatedAt"`
	IsDeleted  bool            `json:"isDeleted"`
}

// isDuplicateTime 两条同类型记录的发生时间是否落在去重窗口内（开区间：恰好相差 2 分钟不算重复）。
func isDuplicateTime(a, b int64) bool {
	d := a - b
	return d > -constant.DedupeWindowMS && d < constant.DedupeWindowMS
}

// validateParams 按类型校验取值范围，只做范围检查、不补默认值。
func validateParams(typ string, p *model.RecordParams) error {
	switch typ {
	case constant.TypeFeeding:
		if p.Method != "breast" && p.Method != "bottle" {
			return apperr.Invalid("喂养方式无效")
		}
		if p.Method == "breast" && p.Side != "" && p.Side != "L" && p.Side != "R" && p.Side != "LR" {
			return apperr.Invalid("哺乳侧无效")
		}
		if p.Duration < 0 || p.Duration > 600 {
			return apperr.Invalid("哺乳时长需在 0–600 分钟之间")
		}
		if p.Amount < 0 || p.Amount > 2000 {
			return apperr.Invalid("奶量需在 0–2000 ml 之间")
		}
	case constant.TypeSleep:
		if p.Duration < 0 || p.Duration > 86400 {
			return apperr.Invalid("睡眠时长需在 24 小时以内（单位秒）")
		}
		if p.AwakeCount < 0 || p.AwakeCount > 50 {
			return apperr.Invalid("夜醒次数需在 0–50 之间")
		}
		if p.Start != 0 || p.End != 0 {
			if p.Start <= 0 || p.End <= p.Start || p.End-p.Start > dayMS {
				return apperr.Invalid("睡眠起止时间需有效且不超过 24 小时")
			}
		}
	case constant.TypeDiaper:
		if p.Kind != "wet" && p.Kind != "stool" && p.Kind != "mixed" {
			return apperr.Invalid("尿布类型无效")
		}
	case constant.TypeTemp:
		if p.Value < 30 || p.Value > 45 {
			return apperr.Invalid("体温需在 30–45℃ 之间")
		}
	case constant.TypeFood:
		if p.Amount < 0 || p.Amount > 2000 {
			return apperr.Invalid("辅食量需在 0–2000 g 之间")
		}
		if utf8.RuneCountInString(p.Name) > 64 || utf8.RuneCountInString(p.Reaction) > 200 {
			return apperr.Invalid("辅食信息过长")
		}
	case constant.TypeOther:
		if utf8.RuneCountInString(p.Text) > 500 {
			return apperr.Invalid("备注不能超过 500 字")
		}
	}
	return nil
}

// validateRecord 校验并规范化一条待写入的记录；归属与操作人以服务端为准。
func validateRecord(r *model.Record, familyID, babyID, openid string, now int64) error {
	r.ID = strings.TrimSpace(r.ID)
	if !recordIDRe.MatchString(r.ID) {
		return apperr.Invalid("记录 id 无效")
	}
	if !constant.RecordTypes[r.Type] {
		return apperr.Invalid("记录类型无效")
	}
	r.Params = bytes.TrimSpace(r.Params)
	if len(r.Params) == 0 || r.Params[0] != '{' || !json.Valid(r.Params) || len(r.Params) > maxParamsBytes {
		return apperr.Invalid("params 必须是不超过 2KB 的 JSON 对象")
	}
	var p model.RecordParams
	if err := json.Unmarshal(r.Params, &p); err != nil {
		return apperr.Invalid("params 解析失败")
	}
	if err := validateParams(r.Type, &p); err != nil {
		return err
	}
	if r.Type == constant.TypeSleep && p.End > now+60000 {
		return apperr.Invalid("睡眠结束时间不能晚于当前时间")
	}
	if r.OccurredAt <= 0 {
		return apperr.Invalid("缺少发生时间 occurredAt")
	}
	if r.OccurredAt > now+60000 {
		return apperr.Invalid("发生时间不能晚于当前时间")
	}
	if r.OccurredAt < now-recordsLookback {
		return apperr.Invalid("发生时间过早")
	}
	if r.CreatedAt <= 0 {
		r.CreatedAt = now
	}
	if r.UpdatedAt <= 0 {
		r.UpdatedAt = now
	}
	// 设备时钟过快时收敛到服务端时间，避免该版本永久压过后续修改
	if r.UpdatedAt > now+dayMS {
		r.UpdatedAt = now
	}
	r.ClientUpdatedAt = r.UpdatedAt
	r.FamilyID, r.BabyID, r.CreatedBy, r.UpdatedBy = familyID, babyID, openid, openid
	return nil
}

// jsonEqual 语义级比较两个 JSON（忽略空白与数字写法）。
func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(bytes.TrimSpace(a), bytes.TrimSpace(b))
	}
	return reflect.DeepEqual(x, y)
}

// recordDiff 计算修改了哪些字段，用于修改留痕。
func recordDiff(old, cur *model.Record) map[string]any {
	diff := map[string]any{}
	if !jsonEqual(old.Params, cur.Params) {
		diff["params"] = map[string]json.RawMessage{"from": old.Params, "to": cur.Params}
	}
	if old.OccurredAt != cur.OccurredAt {
		diff["occurredAt"] = map[string]int64{"from": old.OccurredAt, "to": cur.OccurredAt}
	}
	if len(diff) == 0 {
		return nil
	}
	return diff
}

func revision(recordID, familyID, by string, diff map[string]any, at int64) *model.RecordRevision {
	raw, _ := json.Marshal(diff)
	return &model.RecordRevision{RecordID: recordID, FamilyID: familyID, ChangedBy: by, Diff: raw, At: at}
}

// RecordsBatch 批量写入（离线队列推送）：
//  1. 幂等：requestId 占用 op_logs 唯一键；
//  2. 去重：同宝宝同类型、发生时间相差 2 分钟以内的另一条记录会被合并（跳过）；
//  3. 冲突：按 updated_at LWW；已删除的记录不可复活；记录者只能改自己创建的记录。
func (s *Service) RecordsBatch(ctx context.Context, openid, familyID, babyID string, recs []model.Record, key store.IdemKey) (any, error) {
	if len(recs) == 0 {
		return nil, apperr.Invalid("records 不能为空")
	}
	if len(recs) > constant.MaxBatchSize {
		return nil, apperr.Limit("单批最多 %d 条记录", constant.MaxBatchSize)
	}
	now := clock.NowMS()
	for i := range recs {
		if err := validateRecord(&recs[i], familyID, babyID, openid, now); err != nil {
			return nil, err
		}
		var p model.RecordParams
		json.Unmarshal(recs[i].Params, &p)
		if err := s.secCheck(ctx, openid, p.Text, p.Name, p.Reaction); err != nil {
			return nil, err
		}
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if _, err := requireBaby(ctx, tx, familyID, babyID); err != nil {
			return store.Audit{}, nil, err
		}
		if err := lockRecords(ctx, tx, familyID); err != nil {
			return store.Audit{}, nil, err
		}
		res := &model.BatchResult{SkippedIDs: []string{}, RejectedIDs: []string{}}
		for i := range recs {
			r := recs[i]
			existing, err := repository.GetRecord(ctx, tx, r.ID)
			switch {
			case errors.Is(err, repository.ErrNotFound):
				near, err := repository.FindNearbyID(ctx, tx, babyID, r.Type, r.OccurredAt, constant.DedupeWindowMS, r.ID)
				if err != nil {
					return store.Audit{}, nil, err
				}
				if near != "" && !r.IsDeleted {
					res.SkippedIDs = append(res.SkippedIDs, r.ID)
					continue
				}
				r.UpdatedAt, err = nextRecordTime(ctx, tx, familyID)
				if err != nil {
					return store.Audit{}, nil, err
				}
				if err := repository.InsertRecord(ctx, tx, &r); err != nil {
					if repository.IsDuplicate(err) {
						res.RejectedIDs = append(res.RejectedIDs, r.ID) // 并发下已被写入：交给增量拉取对齐
						continue
					}
					return store.Audit{}, nil, err
				}
				res.SuccessCount++
			case err != nil:
				return store.Audit{}, nil, err
			default:
				if existing.FamilyID != familyID || existing.BabyID != babyID {
					res.RejectedIDs = append(res.RejectedIDs, r.ID)
					continue
				}
				if m.Role == constant.RoleRecorder && existing.CreatedBy != openid {
					res.RejectedIDs = append(res.RejectedIDs, r.ID)
					continue
				}
				if existing.IsDeleted { // 墓碑不复活
					res.RejectedIDs = append(res.RejectedIDs, r.ID)
					continue
				}
				if existing.ClientUpdatedAt == r.ClientUpdatedAt && !r.IsDeleted { // 重试：该版本已生效
					res.SuccessCount++
					continue
				}
				if existing.ClientUpdatedAt > r.ClientUpdatedAt && !r.IsDeleted { // LWW 落败
					res.RejectedIDs = append(res.RejectedIDs, r.ID)
					continue
				}
				r.UpdatedAt, err = nextRecordTime(ctx, tx, familyID)
				if err != nil {
					return store.Audit{}, nil, err
				}
				diff := recordDiff(existing, &r)
				ok, err := repository.UpdateRecordLWW(ctx, tx, &r)
				if err != nil {
					return store.Audit{}, nil, err
				}
				if !ok {
					res.RejectedIDs = append(res.RejectedIDs, r.ID)
					continue
				}
				res.SuccessCount++
				if !r.IsDeleted && diff != nil {
					if err := repository.InsertRevision(ctx, tx, revision(r.ID, familyID, openid, diff, r.UpdatedAt)); err != nil {
						return store.Audit{}, nil, err
					}
				}
			}
		}
		res.ServerTime = clock.NowMS()
		return store.Audit{FamilyID: familyID, Detail: map[string]any{
			"success": res.SuccessCount, "skipped": len(res.SkippedIDs), "rejected": len(res.RejectedIDs),
		}}, res, nil
	})
}

// UpdateRecord 在线编辑/删除单条记录，写修改留痕。
func (s *Service) UpdateRecord(ctx context.Context, openid string, key store.IdemKey, familyID, id string, in RecordUpdate) (any, error) {
	if len(in.Params) > 0 {
		var p model.RecordParams
		if json.Unmarshal(in.Params, &p) != nil {
			return nil, apperr.Invalid("参数格式无效")
		}
		if err := s.secCheck(ctx, openid, p.Text, p.Name, p.Reaction); err != nil {
			return nil, err
		}
	}
	return s.run(ctx, key, func(tx *sql.Tx) (store.Audit, any, error) {
		m, err := s.requireMember(ctx, tx, familyID, openid, constant.RoleAdmin, constant.RoleRecorder)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if err := lockRecords(ctx, tx, familyID); err != nil {
			return store.Audit{}, nil, err
		}
		existing, err := repository.GetRecord(ctx, tx, id)
		if errors.Is(err, repository.ErrNotFound) {
			return store.Audit{}, nil, apperr.NotFound("记录不存在")
		}
		if err != nil {
			return store.Audit{}, nil, err
		}
		if existing.FamilyID != familyID {
			return store.Audit{}, nil, apperr.NotFound("记录不存在")
		}
		if m.Role == constant.RoleRecorder && existing.CreatedBy != openid {
			return store.Audit{}, nil, apperr.Forbidden("只能修改自己记录的内容")
		}
		if existing.IsDeleted {
			return store.Audit{}, nil, apperr.Conflict("该记录已删除")
		}
		if in.UpdatedAt <= 0 {
			in.UpdatedAt = clock.NowMS()
		}
		if existing.ClientUpdatedAt >= in.UpdatedAt && !in.IsDeleted {
			return store.Audit{}, nil, apperr.Conflict("记录已被更新，请刷新后重试")
		}
		cur := *existing
		if len(in.Params) > 0 {
			cur.Params = in.Params
		}
		if in.OccurredAt > 0 {
			cur.OccurredAt = in.OccurredAt
		}
		cur.UpdatedAt, cur.UpdatedBy, cur.IsDeleted = in.UpdatedAt, openid, in.IsDeleted
		now := clock.NowMS()
		if err := validateRecord(&cur, familyID, existing.BabyID, openid, now); err != nil {
			return store.Audit{}, nil, err
		}
		cur.CreatedBy = existing.CreatedBy
		cur.UpdatedAt, err = nextRecordTime(ctx, tx, familyID)
		if err != nil {
			return store.Audit{}, nil, err
		}
		ok, err := repository.UpdateRecordLWW(ctx, tx, &cur)
		if err != nil {
			return store.Audit{}, nil, err
		}
		if !ok {
			return store.Audit{}, nil, apperr.Conflict("记录已被更新，请刷新后重试")
		}
		diff := recordDiff(existing, &cur)
		if diff != nil {
			if err := repository.InsertRevision(ctx, tx, revision(cur.ID, familyID, openid, diff, cur.UpdatedAt)); err != nil {
				return store.Audit{}, nil, err
			}
		}
		action := map[string]any{"deleted": cur.IsDeleted}
		return store.Audit{FamilyID: familyID, Target: cur.ID, Detail: action}, &cur, nil
	})
}

// PullRecords 按 (updated_at, id) 游标增量拉取，返回记录与墓碑。只读者不能查看历史。
func (s *Service) PullRecords(ctx context.Context, openid, familyID, cursor string, since int64, limit int) (*model.PullResult, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	if m.Role == constant.RoleViewer {
		return nil, apperr.Forbidden("只读成员不能查看历史记录")
	}
	now := clock.NowMS()
	if since < 0 {
		since = 0
	}
	cursorT, cursorID := int64(0), ""
	if cursor != "" {
		i := strings.LastIndex(cursor, ":")
		if i < 1 {
			return nil, apperr.Invalid("同步游标无效")
		}
		var err error
		cursorT, err = strconv.ParseInt(cursor[:i], 10, 64)
		cursorID = cursor[i+1:]
		if err != nil || cursorT < 0 || !recordIDRe.MatchString(cursorID) {
			return nil, apperr.Invalid("同步游标无效")
		}
	}
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, constant.MaxPullLimit)
	rows, err := repository.PullRecords(ctx, s.db, familyID, since, cursorT, cursorID, now, limit)
	if err != nil {
		return nil, apperr.Wrap(err, "拉取记录失败")
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	next := cursor
	if n := len(rows); n > 0 {
		next = fmt.Sprintf("%d:%s", rows[n-1].UpdatedAt, rows[n-1].ID)
	}
	return &model.PullResult{Records: rows, NextCursor: next, HasMore: hasMore, ServerTime: now}, nil
}

// RecordRevisions 某记录最近的修改留痕。
func (s *Service) RecordRevisions(ctx context.Context, openid, familyID, recordID string) ([]model.RecordRevision, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	if m.Role == constant.RoleViewer {
		return nil, apperr.Forbidden("只读成员不能查看历史记录")
	}
	rec, err := repository.GetRecord(ctx, s.db, recordID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && rec.FamilyID != familyID) {
		return nil, apperr.NotFound("记录不存在")
	}
	if err != nil {
		return nil, apperr.Wrap(err, "查询记录失败")
	}
	list, err := repository.ListRevisions(ctx, s.db, recordID, revisionsToKeep)
	if err != nil {
		return nil, apperr.Wrap(err, "查询修改记录失败")
	}
	names, _ := memberNames(ctx, s.db, familyID)
	for i := range list {
		list[i].ChangedByName = names.of(list[i].ChangedBy)
	}
	return list, nil
}

// ---------- 聚合 ----------

// AggregateOpts 聚合所需的上下文。
type AggregateOpts struct {
	From, To      int64 // 时间窗 [From, To)；From 为 0 表示不按发生时间过滤
	OpenTodos     int
	CarePlanDone  int
	CarePlanTotal int
	PrevAmount    float64 // 上一时段奶量，用于环比
	NightOverlap  bool    // 时间窗是否覆盖 00:00–06:00
	PlanItems     []model.PlanBrief
	Sessions      []model.SessionBrief
}

// WindowMS 时间窗长度（毫秒）。
func (o AggregateOpts) WindowMS() int64 { return max(o.To-o.From, 0) }

// Aggregate 计算交班卡 / 当日摘要。睡眠按与时间窗重叠的实际时长计入，跨班次不会整段重复。
func Aggregate(recs []model.Record, opt AggregateOpts) (*model.Summary, []model.Risk) {
	s := &model.Summary{
		OpenTodos: opt.OpenTodos, CarePlanDone: opt.CarePlanDone, CarePlanTotal: opt.CarePlanTotal,
		PlanItems: append([]model.PlanBrief{}, opt.PlanItems...),
		Sessions:  append([]model.SessionBrief{}, opt.Sessions...),
	}
	for _, r := range recs {
		if r.IsDeleted {
			continue
		}
		var p model.RecordParams
		if json.Unmarshal(r.Params, &p) != nil {
			continue
		}
		if r.Type == constant.TypeSleep && p.Start > 0 && p.End > p.Start {
			a, b := max(p.Start, opt.From), min(p.End, opt.To)
			if b > a {
				s.SleepMinutes += int((b - a) / 60000)
			}
		}
		if opt.From > 0 && (r.OccurredAt < opt.From || r.OccurredAt >= opt.To) {
			continue
		}
		s.RecordCount++
		switch r.Type {
		case constant.TypeFeeding:
			s.FeedingCount++
			s.TotalAmount += p.Amount
		case constant.TypeSleep:
			if p.Start == 0 || p.End <= p.Start {
				s.SleepMinutes += p.Duration / 60
			}
			s.AwakeCount += p.AwakeCount
		case constant.TypeDiaper:
			s.DiaperCount++
			if p.Kind == "stool" || p.Kind == "mixed" {
				s.StoolCount++
			}
		case constant.TypeTemp:
			if s.TempMax == nil || p.Value > *s.TempMax {
				v := math.Round(p.Value*10) / 10
				s.TempMax = &v
			}
			if p.Value >= constant.TempAbnormalC {
				s.TempAbnormal = true
			}
		case constant.TypeFood:
			s.FoodCount++
		}
	}
	s.TotalAmount = math.Round(s.TotalAmount*10) / 10
	return s, buildRisks(s, opt)
}

// buildRisks 用确定性规则生成提示（不诊断、不给建议）。
func buildRisks(s *model.Summary, opt AggregateOpts) []model.Risk {
	risks := []model.Risk{}
	if opt.NightOverlap && s.AwakeCount >= constant.AwakeRiskThreshold {
		risks = append(risks, model.Risk{Code: constant.RiskAwake, Text: fmt.Sprintf("夜醒 %d 次", s.AwakeCount)})
	}
	if opt.PrevAmount > 0 {
		drop := (opt.PrevAmount - s.TotalAmount) / opt.PrevAmount
		if drop > constant.FeedingDropRatio+1e-9 {
			risks = append(risks, model.Risk{Code: constant.RiskFeedingDrop,
				Text: fmt.Sprintf("奶量较上一时段下降 %.0f%%", math.Round(drop*100))})
		}
	}
	if s.TempAbnormal && s.TempMax != nil {
		risks = append(risks, model.Risk{Code: constant.RiskTemp, Text: fmt.Sprintf("有体温异常记录（最高 %.1f℃）", *s.TempMax)})
	}
	if opt.WindowMS() >= constant.NoStoolMS && s.StoolCount == 0 {
		risks = append(risks, model.Risk{Code: constant.RiskNoStool, Text: "超过 3 小时未记录排便"})
	}
	return risks
}

// DaySummary 某日聚合摘要（所有角色可读）。
func (s *Service) DaySummary(ctx context.Context, openid, familyID, babyID, date string) (*model.DaySummary, error) {
	m, err := s.requireMember(ctx, s.db, familyID, openid)
	if err != nil {
		return nil, err
	}
	if m.Role == constant.RoleViewer && date != clock.Today() {
		return nil, apperr.Forbidden("只读成员仅可查看今日摘要")
	}
	if _, err := requireBaby(ctx, s.db, familyID, babyID); err != nil {
		return nil, err
	}
	from, err := clock.DateMS(date)
	if err != nil {
		return nil, apperr.Invalid("日期格式应为 YYYY-MM-DD")
	}
	to, err := clock.EndOfDateMS(date)
	if err != nil {
		return nil, apperr.Invalid("日期格式无效")
	}
	recs, err := repository.ListRecordsInRange(ctx, s.db, babyID, from-dayMS, to)
	if err != nil {
		return nil, apperr.Wrap(err, "查询记录失败")
	}
	open, err := repository.CountOpenTodos(ctx, s.db, babyID)
	if err != nil {
		return nil, apperr.Wrap(err, "查询待办失败")
	}
	logs, err := repository.ListLogsForRange(ctx, s.db, babyID, date, date)
	if err != nil {
		return nil, apperr.Wrap(err, "查询照护计划失败")
	}
	summary, _ := Aggregate(recs, AggregateOpts{From: from, To: to, OpenTodos: open,
		CarePlanDone: countLogs(logs, constant.LogDone, constant.LogSkipped), CarePlanTotal: len(logs)})
	return &model.DaySummary{Date: date, Summary: summary}, nil
}

func countLogs(logs []model.CarePlanLog, statuses ...string) int {
	n := 0
	for _, l := range logs {
		for _, st := range statuses {
			if l.Status == st {
				n++
			}
		}
	}
	return n
}

// 每个家庭的记录写入串行化，服务端游标在提交顺序上严格递增。
func lockRecords(ctx context.Context, tx *sql.Tx, family string) error {
	if _, e := tx.ExecContext(ctx, `INSERT IGNORE INTO record_clocks(family_id,version) VALUES(?,0)`, family); e != nil {
		return e
	}
	var n int64
	return tx.QueryRowContext(ctx, `SELECT version FROM record_clocks WHERE family_id=? FOR UPDATE`, family).Scan(&n)
}
func nextRecordTime(ctx context.Context, tx *sql.Tx, family string) (int64, error) {
	var previous int64
	if e := tx.QueryRowContext(ctx, `SELECT version FROM record_clocks WHERE family_id=? FOR UPDATE`, family).Scan(&previous); e != nil {
		return 0, e
	}
	version := max(clock.NowMS(), previous+1)
	_, e := tx.ExecContext(ctx, `UPDATE record_clocks SET version=? WHERE family_id=?`, version, family)
	return version, e
}
