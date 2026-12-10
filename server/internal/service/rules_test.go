package service

import (
	"encoding/json"
	"testing"
	"time"

	"familyhandover/internal/clock"
	"familyhandover/internal/model"
)

func TestRepeatAndShanghaiBoundaries(t *testing.T) {
	if e := clock.Init(); e != nil {
		t.Fatal(e)
	}
	cases := []struct {
		name        string
		r           model.RepeatRule
		start, date string
		want        bool
	}{{"daily month boundary", model.RepeatRule{Type: "daily"}, "2026-11-30", "2026-12-01", true}, {"before start", model.RepeatRule{Type: "daily"}, "2026-12-01", "2026-11-30", false}, {"Sunday ISO7", model.RepeatRule{Type: "weekly", Days: []int{7}}, "2026-11-01", "2026-12-06", true}, {"wrong weekday", model.RepeatRule{Type: "weekly", Days: []int{7}}, "2026-11-01", "2026-12-07", false}, {"interval across month", model.RepeatRule{Type: "interval", Every: 2}, "2026-11-30", "2026-12-02", true}, {"interval missed", model.RepeatRule{Type: "interval", Every: 2}, "2026-11-30", "2026-12-01", false}, {"anchor overrides start", model.RepeatRule{Type: "interval", Every: 3, AnchorDate: "2026-11-29"}, "2026-12-01", "2026-12-02", true}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := repeatHits(tc.r, tc.start, tc.date); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
	for _, r := range []model.RepeatRule{{Type: "interval", Every: 0}, {Type: "weekly"}, {Type: "weekly", Days: []int{0}}, {Type: "unknown"}} {
		if validateRepeat(&r) == nil {
			t.Fatalf("accepted invalid rule %+v", r)
		}
	}
	ms, e := clock.DueAt("2026-12-08", "00:05")
	if e != nil {
		t.Fatal(e)
	}
	if got := time.UnixMilli(ms).UTC().Format(time.RFC3339); got != "2026-12-07T16:05:00Z" {
		t.Fatal(got)
	}
}
func TestAggregateSleepAndRiskBoundaries(t *testing.T) {
	clock.Init()
	from, _ := clock.DueAt("2026-12-08", "00:00")
	to := from + 6*time.Hour.Milliseconds()
	params := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	rows := []model.Record{{Type: "feeding", OccurredAt: from, Params: params(model.RecordParams{Amount: 80})}, {Type: "sleep", OccurredAt: from + time.Hour.Milliseconds(), Params: params(model.RecordParams{Start: from - time.Hour.Milliseconds(), End: from + time.Hour.Milliseconds(), AwakeCount: 4})}, {Type: "feeding", OccurredAt: to, Params: params(model.RecordParams{Amount: 999})}, {Type: "diaper", OccurredAt: from, Params: params(model.RecordParams{Kind: "mixed"})}, {Type: "feeding", OccurredAt: from, IsDeleted: true, Params: params(model.RecordParams{Amount: 999})}}
	s, risks := Aggregate(rows, AggregateOpts{From: from, To: to, PrevAmount: 100, NightOverlap: true})
	if s.TotalAmount != 80 || s.SleepMinutes != 60 || s.DiaperCount != 1 || s.StoolCount != 1 || s.RecordCount != 3 {
		t.Fatalf("summary %+v", s)
	}
	if len(risks) != 1 || risks[0].Code != "awake" {
		t.Fatalf("20%% exactly must not trigger milk alert: %+v", risks)
	}
	rows[0].Params = params(model.RecordParams{Amount: 79})
	_, risks = Aggregate(rows, AggregateOpts{From: from, To: to, PrevAmount: 100, NightOverlap: true})
	if len(risks) != 2 {
		t.Fatalf("21%% must trigger milk alert %+v", risks)
	}
}
func TestDedupeBoundary(t *testing.T) {
	for _, c := range []struct {
		a, b int64
		want bool
	}{{1, 120000, true}, {1, 120001, false}, {120001, 1, false}, {100, 100, true}} {
		if got := isDuplicateTime(c.a, c.b); got != c.want {
			t.Fatal(c, got)
		}
	}
}
func TestClassTimeValidation(t *testing.T) {
	valid := ClassInput{BabyID: "baby", Name: "家庭填写的课程", Weekday: 7, StartTime: "10:00", EndTime: "11:00", StartDate: "2026-12-01"}
	if e := validateClassInput(&valid); e != nil {
		t.Fatal(e)
	}
	invalid := valid
	invalid.EndTime = "09:00"
	if validateClassInput(&invalid) == nil {
		t.Fatal("accepted reversed time")
	}
	invalid = valid
	invalid.Weekday = 8
	if validateClassInput(&invalid) == nil {
		t.Fatal("accepted weekday 8")
	}
}

func TestSleepWindowValidation(t *testing.T) {
	now := time.Now().UnixMilli()
	for _, params := range []model.RecordParams{
		{Start: now}, {End: now}, {Start: now, End: now - 1},
		{Start: now - dayMS - 1, End: now},
		{Start: now, End: now + 120000},
	} {
		raw, _ := json.Marshal(params)
		r := model.Record{ID: "sleep", Type: "sleep", Params: raw, OccurredAt: now}
		if validateRecord(&r, "family", "baby", "user", now) == nil {
			t.Fatalf("accepted invalid sleep window: %+v", params)
		}
	}
	for _, params := range []model.RecordParams{{Duration: 300}, {Start: now - dayMS, End: now, Duration: 86400}} {
		raw, _ := json.Marshal(params)
		r := model.Record{ID: "sleep", Type: "sleep", Params: raw, OccurredAt: now}
		if err := validateRecord(&r, "family", "baby", "user", now); err != nil {
			t.Fatal(err)
		}
	}
}
