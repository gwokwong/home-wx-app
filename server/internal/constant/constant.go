// Package constant 是后端业务常量的单一来源（TDD 1.3「单一数据源」）。
package constant

import "time"

// 角色（members.role）
const (
	RoleAdmin    = "admin"    // 管理员：全部权限
	RoleRecorder = "recorder" // 记录者：记录、认领、管理自己负责的计划与课程
	RoleViewer   = "viewer"   // 只读者：仅查看今日清单、当日摘要、被指派的待办
)

// Roles 合法角色集合
var Roles = map[string]bool{RoleAdmin: true, RoleRecorder: true, RoleViewer: true}

// 成员状态（members.status）
const (
	MemberPending = "pending"
	MemberActive  = "active"
	MemberRemoved = "removed"
)

// 家庭状态（families.status）
const (
	FamilyActive    = "active"
	FamilyDissolved = "dissolved" // 回收站中，30 天后清理
)

// 宝宝码状态（invites.status）
const (
	InviteActive  = "active"
	InviteRevoked = "revoked"
	InviteExpired = "expired"
)

// 记录类型（records.type）
const (
	TypeFeeding = "feeding"
	TypeSleep   = "sleep"
	TypeDiaper  = "diaper"
	TypeTemp    = "temp"
	TypeFood    = "food"
	TypeOther   = "other"
)

// RecordTypes 合法记录类型集合
var RecordTypes = map[string]bool{
	TypeFeeding: true, TypeSleep: true, TypeDiaper: true, TypeTemp: true, TypeFood: true, TypeOther: true,
}

// 班次（handovers.shift）
const (
	ShiftMorning = "morning"
	ShiftNoon    = "noon"
	ShiftEvening = "evening"
	ShiftNight   = "night"
	ShiftCustom  = "custom"
)

// Shift 班次定义：早 06–12 / 中 12–18 / 晚 18–24 / 夜 00–06（Asia/Shanghai）
type Shift struct {
	Key   string
	Label string
	Start string
	End   string
}

// Shifts 四个固定班次，按时间顺序（夜班在最前）
var Shifts = []Shift{
	{ShiftNight, "夜班", "00:00", "06:00"},
	{ShiftMorning, "早班", "06:00", "12:00"},
	{ShiftNoon, "中班", "12:00", "18:00"},
	{ShiftEvening, "晚班", "18:00", "24:00"},
}

// ShiftKeys 合法班次键
var ShiftKeys = map[string]bool{
	ShiftMorning: true, ShiftNoon: true, ShiftEvening: true, ShiftNight: true, ShiftCustom: true,
}

// 待办状态（todos.status）：待认领 → 进行中 → 已完成，逾期自动标记
const (
	TodoPending = "pending"
	TodoDoing   = "doing"
	TodoDone    = "done"
	TodoOverdue = "overdue"
)

// 照护计划实例状态（care_plan_logs.status）
const (
	LogPending = "pending"
	LogDone    = "done"
	LogSkipped = "skipped"
	LogOverdue = "overdue"
)

// 课时状态（class_sessions.status）
const (
	SessionPending  = "pending"
	SessionAttended = "attended"
	SessionLeave    = "leave"
	SessionAbsent   = "absent"
)

// 接送认领类型
const (
	PickupSend = "send"
	PickupPick = "pick"
)

// 缴费周期（interest_classes.fee_cycle）
const (
	FeeMonth = "month"
	FeeTerm  = "term"
	FeeOnce  = "once"
)

// FeeCycles 合法缴费周期
var FeeCycles = map[string]bool{FeeMonth: true, FeeTerm: true, FeeOnce: true}

// 重复规则类型（care_plans.repeat_rule.type）
const (
	RepeatDaily    = "daily"
	RepeatWeekly   = "weekly"
	RepeatInterval = "interval"
)

// 交班卡风险码（确定性规则，仅提示不诊断）
const (
	RiskAwake       = "awake"        // 夜醒 ≥ 4 次
	RiskFeedingDrop = "feeding_drop" // 奶量环比下降 > 20%
	RiskTemp        = "temp"         // 出现体温异常记录
	RiskNoStool     = "no_stool"     // 超过 3 小时未记录排便
)

// 业务阈值与限额
const (
	DedupeWindowMS       = 2 * 60 * 1000 // 同宝宝同类型记录去重窗口
	AwakeRiskThreshold   = 4             // 夜醒次数阈值
	FeedingDropRatio     = 0.20          // 奶量环比下降比例阈值（严格大于才提示）
	TempAbnormalC        = 37.3          // 体温异常记录阈值（℃）
	NoStoolMS            = 3 * 60 * 60 * 1000
	TodoEscalateMS       = 30 * 60 * 1000 // 待办逾期多久通知管理员
	LogOverdueGraceMS    = 30 * 60 * 1000 // 计划实例到期后多久标记逾期
	LogCreateToleranceMS = 10 * 60 * 1000 // 实例晚于到期时间生成时不再自动判逾期
	InviteTTLMS          = 24 * 60 * 60 * 1000
	RecycleBinDays       = 30
	MaxBatchSize         = 50
	MaxPullLimit         = 200
	MaxCreateFamilies    = 5
	MaxWorkImages        = 9
	MaxExportDays        = 30
	FeeRemindAheadDays   = 3
	RemindWindowMS       = 2 * 60 * 60 * 1000 // 到点提醒只补发最近 2 小时内的实例
	DefaultTokenTTL      = 24 * time.Hour
	RecycleBinMS         = RecycleBinDays * 24 * 60 * 60 * 1000
)

// 支付商品发货类型
const (
	DeliverMemberLimit = "member_limit" // 提升家庭成员上限（永久）
	DeliverCount       = "count"        // 增加某项权益的剩余次数
)

// ExportMedical / ExportArchive / ExportGrowth 导出类型
const (
	ExportMedical = "medical" // 就医摘要
	ExportArchive = "archive" // 完整档案
	ExportGrowth  = "growth"  // 兴趣班成长册
)

// SubscribeKinds 订阅消息业务类型
var SubscribeKinds = []string{"record", "handover", "plan", "class", "todo", "join_request", "join_result"}

// 埋点事件名白名单（TDD 第 11 章）
var EventNames = map[string]bool{
	"record_save": true, "handover_view": true, "todo_complete": true,
	"care_plan_create": true, "care_plan_complete": true, "care_plan_skip": true,
	"class_create": true, "class_pickup_claim": true, "class_session_record": true,
	"member_invite": true, "subscribe_grant": true, "pay_success": true,
	"app_launch": true, "family_join": true, "export_build": true,
}

// 响应业务码（HTTP 状态码同步返回）
const (
	CodeOK           = 0
	CodeInvalid      = 40001
	CodeUnauthorized = 40101
	CodeTokenExpired = 40102
	CodePayRequired  = 40201
	CodeForbidden    = 40301
	CodeNotFound     = 40401
	CodeConflict     = 40901
	CodeLimit        = 42901
	CodeSecCheck     = 42201
	CodeInternal     = 50000
	CodeUnavailable  = 50301
)
