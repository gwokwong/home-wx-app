// Package model 定义业务实体与接口 DTO；JSON 字段统一小驼峰，时间统一毫秒时间戳。
package model

import "encoding/json"

// User 登录用户（users 表）。session_key 不出现在任何可序列化结构里。
type User struct {
	Openid    string `json:"openid"`
	Nickname  string `json:"nickname,omitempty"`
	CreatedAt int64  `json:"createdAt"`
}

// Family 家庭
type Family struct {
	ID           string   `json:"id"`
	OwnerOpenid  string   `json:"-"`
	Name         string   `json:"name"`
	Status       string   `json:"status"`
	MemberLimit  int      `json:"memberLimit"`
	DissolveAt   int64    `json:"dissolveAt,omitempty"`
	CreatedAt    int64    `json:"createdAt"`
	Role         string   `json:"role,omitempty"`         // 调用者在该家庭的角色
	MemberStatus string   `json:"memberStatus,omitempty"` // 调用者的成员状态
	IsOwner      bool     `json:"isOwner,omitempty"`
	Babies       []Baby   `json:"babies,omitempty"`       // MyFamilies 接口附带
	Members      []Member `json:"members,omitempty"`      // MyFamilies 接口附带（有效成员）
	PendingCount int      `json:"pendingCount,omitempty"` // 待审批人数
}

// FamilyInput 创建家庭
type FamilyInput struct {
	Name     string     `json:"name"`
	Nickname string     `json:"nickname"`
	Baby     *BabyInput `json:"baby,omitempty"`
}

// BabyInput 新建/编辑宝宝
type BabyInput struct {
	Name      string `json:"name"`
	Birthday  string `json:"birthday"`
	AvatarURL string `json:"avatarUrl"`
}

// Baby 宝宝档案
type Baby struct {
	ID        string `json:"id"`
	FamilyID  string `json:"familyId"`
	Name      string `json:"name"`
	Birthday  string `json:"birthday"`
	AvatarURL string `json:"avatarUrl,omitempty"` // 数据库存路径，接口返回签名后的完整 URL
	IsDeleted bool   `json:"-"`
	CreatedAt int64  `json:"createdAt"`
	AgeMonths int    `json:"ageMonths"`
}

// Member 家庭成员
type Member struct {
	ID        string `json:"id"`
	FamilyID  string `json:"familyId"`
	Openid    string `json:"openid"`
	Nickname  string `json:"nickname"`
	Role      string `json:"role"`
	InvitedBy string `json:"invitedBy,omitempty"`
	Status    string `json:"status"`
	JoinedAt  int64  `json:"joinedAt"`
	IsOwner   bool   `json:"isOwner,omitempty"`
}

// Record 照护记录（params 结构随 type 变化，见 TDD 2.2）
type Record struct {
	ClientUpdatedAt int64           `json:"clientUpdatedAt,omitempty"`
	ID              string          `json:"id"`
	FamilyID        string          `json:"familyId"`
	BabyID          string          `json:"babyId"`
	Type            string          `json:"type"`
	Params          json.RawMessage `json:"params"`
	OccurredAt      int64           `json:"occurredAt"`
	CreatedBy       string          `json:"createdBy"`
	CreatedAt       int64           `json:"createdAt"`
	UpdatedAt       int64           `json:"updatedAt"`
	UpdatedBy       string          `json:"updatedBy,omitempty"`
	IsDeleted       bool            `json:"isDeleted"`
}

// RecordParams params 列的超集，按记录类型取用。
type RecordParams struct {
	Method     string  `json:"method"`     // feeding: breast|bottle；temp: ear|axillary|forehead|rectal
	Side       string  `json:"side"`       // feeding(母乳): L|R|LR
	Duration   int     `json:"duration"`   // feeding(母乳): 分钟；sleep: 秒
	Amount     float64 `json:"amount"`     // feeding(瓶喂): ml；food: g
	Start      int64   `json:"start"`      // sleep 开始（毫秒）
	End        int64   `json:"end"`        // sleep 结束（毫秒）
	AwakeCount int     `json:"awakeCount"` // sleep 夜醒次数
	Kind       string  `json:"kind"`       // diaper: wet|stool|mixed
	Value      float64 `json:"value"`      // temp: ℃
	Name       string  `json:"name"`       // food 名称
	Reaction   string  `json:"reaction"`   // food 备注（用户自填）
	Text       string  `json:"text"`       // other 文本
}

// RecordRevision 记录修改留痕：谁在何时改了哪个字段
type RecordRevision struct {
	RecordID      string          `json:"-"`
	FamilyID      string          `json:"-"`
	ChangedBy     string          `json:"changedBy"`
	ChangedByName string          `json:"changedByName,omitempty"`
	Diff          json.RawMessage `json:"diff"`
	At            int64           `json:"at"`
}

// PlanBrief 交班卡里的照护计划条目
type PlanBrief struct {
	Title     string `json:"title"`
	TimeOfDay string `json:"timeOfDay"`
	Status    string `json:"status"`
}

// SessionBrief 交班卡里的兴趣班接送安排
type SessionBrief struct {
	Name      string `json:"name"`
	StartTime string `json:"startTime"`
	Sender    string `json:"sender,omitempty"`
	Picker    string `json:"picker,omitempty"`
}

// Summary 交班卡/当日聚合结果（TDD 2.3）
type Summary struct {
	FeedingCount  int            `json:"feedingCount"`
	TotalAmount   float64        `json:"totalAmount"`
	SleepMinutes  int            `json:"sleepMinutes"`
	AwakeCount    int            `json:"awakeCount"`
	DiaperCount   int            `json:"diaperCount"`
	StoolCount    int            `json:"stoolCount"`
	FoodCount     int            `json:"foodCount"`
	TempAbnormal  bool           `json:"tempAbnormal"`
	TempMax       *float64       `json:"tempMax"`
	OpenTodos     int            `json:"openTodos"`
	RecordCount   int            `json:"recordCount"`
	CarePlanDone  int            `json:"carePlanDone"`
	CarePlanTotal int            `json:"carePlanTotal"`
	PlanItems     []PlanBrief    `json:"planItems"`
	Sessions      []SessionBrief `json:"sessions"`
}

// Risk 确定性规则产出的提示（仅提示不诊断）
type Risk struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// Handover 交班卡（summary 为聚合结果快照）
type Handover struct {
	ID            string   `json:"id"`
	FamilyID      string   `json:"familyId"`
	BabyID        string   `json:"babyId"`
	Shift         string   `json:"shift"`
	WindowStart   int64    `json:"windowStart"`
	WindowEnd     int64    `json:"windowEnd"`
	Summary       *Summary `json:"summary"`
	Risks         []Risk   `json:"risks"`
	CreatedBy     string   `json:"createdBy"`
	CreatedByName string   `json:"createdByName,omitempty"`
	CreatedAt     int64    `json:"createdAt"`
}

// HandoverDetail 交班卡详情（含卡内待办）
type HandoverDetail struct {
	Handover *Handover `json:"handover"`
	Todos    []Todo    `json:"todos"`
}

// Todo 一次性待办（责任闭环核心）
type Todo struct {
	ID             string `json:"id"`
	HandoverID     string `json:"handoverId,omitempty"`
	FamilyID       string `json:"familyId"`
	BabyID         string `json:"babyId"`
	AssigneeOpenid string `json:"assigneeOpenid"`
	AssigneeName   string `json:"assigneeName,omitempty"`
	Content        string `json:"content"`
	DueAt          int64  `json:"dueAt"`
	Status         string `json:"status"`
	CreatedBy      string `json:"createdBy"`
	CreatorName    string `json:"creatorName,omitempty"`
	DoneBy         string `json:"doneBy,omitempty"`
	DoneByName     string `json:"doneByName,omitempty"`
	DoneAt         int64  `json:"doneAt,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// RepeatRule 照护计划重复规则（TDD 2.4）
type RepeatRule struct {
	Type       string `json:"type"`                 // daily | weekly | interval
	Days       []int  `json:"days,omitempty"`       // weekly：1=周一 … 7=周日
	Every      int    `json:"every,omitempty"`      // interval：每隔 N 天
	AnchorDate string `json:"anchorDate,omitempty"` // interval：起算锚点日，默认取 startDate
}

// CarePlan 照护计划模板（内容全部由用户填写）
type CarePlan struct {
	ID             string          `json:"id"`
	FamilyID       string          `json:"familyId"`
	BabyID         string          `json:"babyId"`
	Title          string          `json:"title"`
	Note           string          `json:"note,omitempty"`
	TimeOfDay      string          `json:"timeOfDay"`
	RepeatRule     json.RawMessage `json:"repeatRule"`
	StartDate      string          `json:"startDate"`
	EndDate        string          `json:"endDate,omitempty"`
	AssigneeOpenid string          `json:"assigneeOpenid,omitempty"`
	AssigneeName   string          `json:"assigneeName,omitempty"`
	Enabled        bool            `json:"enabled"`
	CreatedBy      string          `json:"createdBy"`
	CreatedByName  string          `json:"createdByName,omitempty"`
	CreatedAt      int64           `json:"createdAt"`
	UpdatedAt      int64           `json:"updatedAt"`
	CanManage      bool            `json:"canManage"` // 调用者能否编辑/暂停/删除
}

// CarePlanLog 照护计划当日实例
type CarePlanLog struct {
	ID             string `json:"logId"`
	PlanID         string `json:"planId"`
	FamilyID       string `json:"-"`
	BabyID         string `json:"babyId"`
	DueDate        string `json:"dueDate"`
	DueAt          int64  `json:"dueAt"`
	Status         string `json:"status"`
	DoneBy         string `json:"doneBy,omitempty"`
	DoneByName     string `json:"doneByName,omitempty"`
	DoneAt         int64  `json:"doneAt,omitempty"`
	Note           string `json:"note,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
	RemindedAt     int64  `json:"-"`
	Title          string `json:"title"`
	PlanNote       string `json:"planNote,omitempty"`
	TimeOfDay      string `json:"timeOfDay"`
	AssigneeOpenid string `json:"assigneeOpenid,omitempty"`
	AssigneeName   string `json:"assigneeName,omitempty"`
}

// PlanStats 某日计划完成统计
type PlanStats struct {
	Total   int     `json:"total"`
	Done    int     `json:"done"`
	Skipped int     `json:"skipped"`
	Overdue int     `json:"overdue"`
	Pending int     `json:"pending"`
	Rate    float64 `json:"rate"` // (done + skipped) / total，0–100
}

// InterestClass 兴趣班课程（全部由用户自录）
type InterestClass struct {
	ID            string `json:"id"`
	FamilyID      string `json:"familyId"`
	BabyID        string `json:"babyId"`
	Name          string `json:"name"`
	Location      string `json:"location,omitempty"`
	Teacher       string `json:"teacher,omitempty"`
	Contact       string `json:"contact,omitempty"`
	Fee           int    `json:"fee,omitempty"` // 单位：分；0 表示未填
	FeeCycle      string `json:"feeCycle,omitempty"`
	NextPayDate   string `json:"nextPayDate,omitempty"`
	Weekday       int    `json:"weekday"` // 1=周一 … 7=周日
	StartTime     string `json:"startTime"`
	EndTime       string `json:"endTime"`
	StartDate     string `json:"startDate"`
	EndDate       string `json:"endDate,omitempty"`
	Enabled       bool   `json:"enabled"`
	CreatedBy     string `json:"createdBy"`
	CreatedByName string `json:"createdByName,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
	CanManage     bool   `json:"canManage"`
}

// FeeReminder 费用提醒（用户自填数据，仅提醒不代收）
type FeeReminder struct {
	ClassID     string `json:"classId"`
	Name        string `json:"name"`
	NextPayDate string `json:"nextPayDate"`
	Fee         int    `json:"fee"`
	DaysLeft    int    `json:"daysLeft"` // 距缴费日天数，负数表示已过
}

// ClassSession 课时实例（到课记录、接送认领、表现与作品图）
type ClassSession struct {
	ID           string   `json:"sessionId"`
	ClassID      string   `json:"classId"`
	FamilyID     string   `json:"-"`
	BabyID       string   `json:"babyId"`
	DueDate      string   `json:"dueDate"`
	DueAt        int64    `json:"dueAt"`
	Status       string   `json:"status"`
	SenderOpenid string   `json:"senderOpenid,omitempty"`
	SenderName   string   `json:"senderName,omitempty"`
	PickerOpenid string   `json:"pickerOpenid,omitempty"`
	PickerName   string   `json:"pickerName,omitempty"`
	Note         string   `json:"note,omitempty"`
	WorkImages   []string `json:"workImageUrls"` // 接口返回签名后的 URL
	DoneBy       string   `json:"doneBy,omitempty"`
	DoneByName   string   `json:"doneByName,omitempty"`
	DoneAt       int64    `json:"doneAt,omitempty"`
	CreatedAt    int64    `json:"createdAt"`
	RemindedAt   int64    `json:"-"`
	Name         string   `json:"name"`
	Location     string   `json:"location,omitempty"`
	Teacher      string   `json:"teacher,omitempty"`
	StartTime    string   `json:"startTime"`
	EndTime      string   `json:"endTime"`
}

// Invite 宝宝码
type Invite struct {
	ID        string `json:"-"`
	FamilyID  string `json:"familyId"`
	Code      string `json:"code"`
	Role      string `json:"role"`
	Status    string `json:"-"`
	CreatedBy string `json:"-"`
	ExpireAt  int64  `json:"expireAt"`
	CreatedAt int64  `json:"createdAt"`
}

// OpLog 操作日志
type OpLog struct {
	ID        int64           `json:"id"`
	FamilyID  string          `json:"familyId"`
	Actor     string          `json:"actor"`
	ActorName string          `json:"actorName,omitempty"`
	Action    string          `json:"action"`
	Target    string          `json:"target"`
	Detail    json.RawMessage `json:"detail,omitempty"`
	At        int64           `json:"at"`
}

// PayOrder 虚拟支付订单
type PayOrder struct {
	ID          string `json:"outTradeNo"`
	WxOrderID   string `json:"wxOrderId,omitempty"`
	Openid      string `json:"openid"`
	FamilyID    string `json:"familyId"`
	ProductID   string `json:"productId"`
	Quantity    int    `json:"quantity"`
	Status      string `json:"status"`
	CreatedAt   int64  `json:"createdAt"`
	DeliveredAt int64  `json:"deliveredAt,omitempty"`
}

// Quota 一次性订阅额度
type Quota struct {
	TmplID    string `json:"tmplId"`
	Kind      string `json:"kind,omitempty"`
	Remain    int    `json:"remain"`
	UpdatedAt int64  `json:"updatedAt"`
}

// Entitlement 家庭已购权益（次数型）
type Entitlement struct {
	Key    string `json:"key"`
	Remain int    `json:"remain"`
}

// DeletionReceipt 彻底删除回执
type DeletionReceipt struct {
	ID         int64  `json:"id"`
	Openid     string `json:"-"`
	FamilyID   string `json:"familyId"`
	FamilyName string `json:"familyName"`
	DeletedAt  int64  `json:"deletedAt"`
}

// DueItem 到点提醒用的待办/课时实例
type DueItem struct {
	ID        string
	FamilyID  string
	BabyID    string
	BabyName  string
	Title     string
	Assignee  string
	DueAt     int64
	Kind      string // plan | class
	Extra     string // class：上课时间 HH:mm
	CreatedAt int64
}

// ---------- 接口 DTO ----------

// LoginResult 登录结果
type LoginResult struct {
	Token     string   `json:"token"`
	ExpiresAt int64    `json:"expiresAt"`
	Me        User     `json:"me"`
	Families  []Family `json:"families"`
	Pending   []Family `json:"pending"`
	HasFamily bool     `json:"hasFamily"`
}

// Ack 无业务数据的通用响应；duplicate=true 表示命中幂等（相同 requestId 已成功执行过）
type Ack struct {
	OK        bool `json:"ok"`
	Duplicate bool `json:"duplicate,omitempty"`
}

// BatchResult 批量写入结果
type BatchResult struct {
	SuccessCount int      `json:"successCount"`
	SkippedIDs   []string `json:"skippedIds"`  // 命中 2 分钟去重窗口而合并
	RejectedIDs  []string `json:"rejectedIds"` // 无权限 / LWW 落败 / 已删除
	ServerTime   int64    `json:"serverTime"`
}

// PullResult 增量拉取结果
type PullResult struct {
	Records    []Record `json:"records"`
	NextCursor string   `json:"nextCursor"`
	HasMore    bool     `json:"hasMore"`
	ServerTime int64    `json:"serverTime"`
}

// ShiftInfo 班次及其时间窗
type ShiftInfo struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	WindowStart int64  `json:"windowStart"`
	WindowEnd   int64  `json:"windowEnd"`
}

// BabyToday 某宝宝当日首页数据
type BabyToday struct {
	PlanItems    []CarePlanLog  `json:"planItems"`
	PlanStats    PlanStats      `json:"planStats"`
	Sessions     []ClassSession `json:"sessions"`
	FeeReminders []FeeReminder  `json:"feeReminders"`
	Todos        []Todo         `json:"todos"`
	Summary      *Summary       `json:"summary"`
}

// Bootstrap 首页首屏聚合数据
type Bootstrap struct {
	Family             *Family               `json:"family"`
	Babies             []Baby                `json:"babies"`
	Members            []Member              `json:"members"`
	PendingMembers     []Member              `json:"pendingMembers"`
	Date               string                `json:"date"`
	Today              map[string]*BabyToday `json:"today"`
	Shift              ShiftInfo             `json:"shift"`
	CanWrite           bool                  `json:"canWrite"`
	SubscribeTemplates map[string]string     `json:"subscribeTemplates"`
	Openid             string                `json:"openid"`
}

// DayPlanItems 某日照护清单
type DayPlanItems struct {
	Items []CarePlanLog `json:"items"`
	Stats PlanStats     `json:"stats"`
}

// DaySessions 某日课时与费用提醒
type DaySessions struct {
	Items        []ClassSession `json:"items"`
	FeeReminders []FeeReminder  `json:"feeReminders"`
}

// DaySummary 某日聚合摘要
type DaySummary struct {
	Date    string   `json:"date"`
	Summary *Summary `json:"summary"`
}

// HandoverResult 生成交班卡的结果
type HandoverResult struct {
	HandoverID string   `json:"handoverId"`
	Summary    *Summary `json:"summary"`
	Risks      []Risk   `json:"risks"`
}

// FamilyCreated 创建家庭结果
type FamilyCreated struct {
	FamilyID string `json:"familyId"`
	BabyID   string `json:"babyId,omitempty"`
}

// JoinResult 申请加入结果
type JoinResult struct {
	MemberID string `json:"memberId"`
	Status   string `json:"status"`
	Role     string `json:"role"`
}

// InvitePreview 宝宝码对应的家庭预览
type InvitePreview struct {
	FamilyID   string `json:"familyId"`
	FamilyName string `json:"familyName"`
	BabyName   string `json:"babyName,omitempty"`
	Role       string `json:"role"`
}

// ExportTable 导出表格
type ExportTable struct {
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
}

// ExportSection 导出文档的一节
type ExportSection struct {
	Heading    string       `json:"heading"`
	Paragraphs []string     `json:"paragraphs,omitempty"`
	Notes      []string     `json:"notes,omitempty"`
	Table      *ExportTable `json:"table,omitempty"`
	Images     []string     `json:"images,omitempty"`
}

// ExportDoc 导出文档（就医摘要 / 完整档案 / 兴趣班成长册）
type ExportDoc struct {
	Type        string          `json:"type"`
	Title       string          `json:"title"`
	Subtitle    string          `json:"subtitle"`
	GeneratedAt int64           `json:"generatedAt"`
	Sections    []ExportSection `json:"sections"`
	Plain       string          `json:"plain"`
	CSV         string          `json:"csv,omitempty"`
}

// WeeklyReport 近 7 天完成率统计（仅统计，不给建议）
type WeeklyReport struct {
	From         string         `json:"from"`
	To           string         `json:"to"`
	CarePlan     map[string]int `json:"carePlan"`     // total/done/skipped/overdue
	CarePlanRate float64        `json:"carePlanRate"` // %
	Sessions     map[string]int `json:"sessions"`     // total/attended/leave/absent/pending
	SessionRate  float64        `json:"sessionRate"`  // 到课记录率 %
	Pickup       map[string]int `json:"pickup"`       // total/claimed
	PickupRate   float64        `json:"pickupRate"`   // 接送认领率 %
	Todos        map[string]int `json:"todos"`        // total/done/onTime
	TodoRate     float64        `json:"todoRate"`     // 按时闭环率 %
	Records      map[string]int `json:"records"`      // 按类型计数
	RecordTotal  int            `json:"recordTotal"`
	Daily        []DailyStat    `json:"daily"`
}

// DailyStat 单日统计
type DailyStat struct {
	Date        string `json:"date"`
	RecordCount int    `json:"recordCount"`
	PlanTotal   int    `json:"planTotal"`
	PlanDone    int    `json:"planDone"`
}

// TrackEvent 埋点事件（入库行）
type TrackEvent struct {
	FamilyID string
	Openid   string
	Name     string
	Params   json.RawMessage
	At       int64
}

// AppConfig 下发给小程序的运行配置
type AppConfig struct {
	SubscribeTemplates map[string]string `json:"subscribeTemplates"`
	PayEnabled         bool              `json:"payEnabled"`
	Goods              []GoodView        `json:"goods"`
	MemberLimitFree    int               `json:"memberLimitFree"`
	UploadMaxMB        int               `json:"uploadMaxMb"`
	ServerTime         int64             `json:"serverTime"`
}

// GoodView 商品展示
type GoodView struct {
	ProductID string `json:"productId"`
	Name      string `json:"name"`
	Price     int    `json:"price"`
}

// OrderCreated 下单结果：signData 为待签名的原始 JSON 字符串，前端原样传给 wx.requestVirtualPayment
type OrderCreated struct {
	OutTradeNo string `json:"outTradeNo"`
	SignData   string `json:"signData"`
	PaySig     string `json:"paySig"`
	Signature  string `json:"signature"`
	Mode       string `json:"mode"`
}

// EntitlementView 家庭权益视图
type EntitlementView struct {
	MemberLimit  int           `json:"memberLimit"`
	Entitlements []Entitlement `json:"entitlements"`
}
