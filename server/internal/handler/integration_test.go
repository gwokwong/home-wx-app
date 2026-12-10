package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"familyhandover/internal/repository"
	"image"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"familyhandover/internal/clock"
	"familyhandover/internal/config"
	"familyhandover/internal/service"
	"familyhandover/internal/store"
	"familyhandover/internal/wechat"
)

func TestFamilyWorkflowMySQL(t *testing.T) {
	dsn := os.Getenv("FH_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set FH_TEST_MYSQL_DSN to run real MySQL integration")
	}
	clock.Init()
	t.Setenv("FH_DEMO_MODE", "true")
	t.Setenv("FH_ENV", "test")
	t.Setenv("WX_APPID", "")
	t.Setenv("WX_SECRET", "")
	t.Setenv("FH_MYSQL_DSN", dsn)
	cfg, e := config.Load()
	if e != nil {
		t.Fatal(e)
	}
	cfg.Auth.JWTSecret = "integration-only-secret-never-for-production"
	cfg.Limits.JoinPerMinute = 1000
	cfg.Limits.PerMinute = 10000
	cfg.Upload.Dir = t.TempDir()
	ctx := context.Background()
	db, e := store.Open(ctx, dsn, 10, 5, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if e = store.Migrate(ctx, db, log); e != nil {
		t.Fatal(e)
	}
	idem := store.NewIdem(db)
	svc := service.New(cfg, db, wechat.New(cfg, db, log), idem, log)
	server := httptest.NewServer(New(svc, cfg, db, log))
	defer server.Close()
	cfg.HTTP.PublicBase = server.URL
	type response struct {
		Code    int
		Data    json.RawMessage
		Message string
	}
	call := func(method, path, token string, payload any, want int) map[string]any {
		t.Helper()
		var raw []byte
		if payload != nil {
			raw, _ = json.Marshal(payload)
		}
		r, _ := http.NewRequest(method, server.URL+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out response
		if err = json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s %s: status %d want %d: %s", method, path, res.StatusCode, want, out.Message)
		}
		var data map[string]any
		json.Unmarshal(out.Data, &data)
		return data
	}
	post := func(path, token string, data map[string]any, want int) map[string]any {
		t.Helper()
		if data == nil {
			data = map[string]any{}
		}
		if _, ok := data["requestId"]; !ok {
			data["requestId"] = clock.UUID()
		}
		return call("POST", "/api"+path, token, data, want)
	}
	users := []string{}
	login := func() string {
		t.Helper()
		u := "test_" + strings.ReplaceAll(clock.UUID(), "-", "")[:15]
		users = append(users, "dev_"+u)
		v := post("/auth/login", "", map[string]any{"code": "dev:" + u}, 200)
		return v["token"].(string)
	}
	owner, viewer, recorder, outsider := login(), login(), login(), login()
	family := ""
	defer func() {
		if family != "" {
			tx, err := db.BeginTx(ctx, nil)
			if err == nil {
				if err = purgeTestFamily(ctx, tx, family); err == nil {
					tx.Commit()
				} else {
					tx.Rollback()
				}
			}
		}
		for _, u := range users {
			db.ExecContext(ctx, `DELETE FROM quotas WHERE openid=?`, u)
			db.ExecContext(ctx, `DELETE FROM member_notifications WHERE recipient=?`, u)
			db.ExecContext(ctx, `DELETE FROM api_responses WHERE actor=?`, u)
			db.ExecContext(ctx, `DELETE FROM op_logs WHERE actor=?`, u)
			db.ExecContext(ctx, `DELETE FROM web_codes WHERE openid=?`, u)
			db.ExecContext(ctx, `DELETE FROM deletion_receipts WHERE openid=?`, u)
			db.ExecContext(ctx, `DELETE FROM users WHERE openid=?`, u)
		}
	}()
	// 创建家庭支持不带宝宝，宝宝资料必须明确授权。
	f := post("/families", owner, map[string]any{"name": "集成测试家庭", "nickname": "创建者"}, 200)
	family = f["familyId"].(string)
	post("/babies", owner, map[string]any{"familyId": family, "name": "测试宝宝", "birthday": "2025-01-01", "consent": false}, 400)
	baby := post("/babies", owner, map[string]any{"familyId": family, "name": "测试宝宝", "birthday": "2025-01-01", "consent": true}, 200)["id"].(string)
	scope := map[string]any{"familyId": family, "babyId": baby}
	copyScope := func() map[string]any {
		m := map[string]any{}
		for k, v := range scope {
			m[k] = v
		}
		return m
	}
	qs := "?" + url.Values{"familyId": {family}, "babyId": {baby}}.Encode()
	call("GET", "/api/bootstrap"+qs, outsider, nil, 403)
	plan := copyScope()
	plan["title"] = "家庭填写的提醒"
	plan["timeOfDay"] = "09:00"
	plan["startDate"] = clock.Today()
	plan["repeatRule"] = map[string]any{"type": "daily"}
	plan["requestId"] = clock.UUID()
	p1 := post("/care-plans", owner, plan, 200)
	p2 := post("/care-plans", owner, plan, 200)
	if string(mustJSON(p1)) != string(mustJSON(p2)) {
		t.Fatal("idempotent response changed")
	}
	plan["title"] = "不应被重复键写入"
	post("/care-plans", owner, plan, 409)
	plans := call("GET", "/api/care-plans"+qs, owner, nil, 200)["items"].([]any)
	if len(plans) != 1 {
		t.Fatal("duplicate plan")
	}
	logs := call("GET", "/api/care-plan-logs/today"+qs, owner, nil, 200)["items"].([]any)
	if len(logs) != 1 {
		t.Fatal("missing same-day plan instance")
	}
	logID := logs[0].(map[string]any)["logId"].(string)
	addMember := func(token, role string) {
		t.Helper()
		inv := post("/families/"+family+"/invite", owner, map[string]any{"familyId": family, "role": role}, 200)
		post("/families/join", token, map[string]any{"familyId": family, "code": inv["code"], "nickname": "测试成员"}, 200)
		call("GET", "/api/bootstrap"+qs, token, nil, 403)
		boot := call("GET", "/api/bootstrap"+qs, owner, nil, 200)
		pending := boot["pendingMembers"].([]any)
		if len(pending) != 1 {
			t.Fatal("missing pending approval")
		}
		post("/members/"+pending[0].(map[string]any)["id"].(string)+"/approve", owner, map[string]any{"familyId": family, "approve": true, "role": role}, 200)
	}
	addMember(viewer, "viewer")
	addMember(recorder, "recorder")
	call("GET", "/api/op-logs"+qs, viewer, nil, 403)
	call("GET", "/api/op-logs"+qs, recorder, nil, 403)
	post("/care-plan-logs/"+logID+"/complete", viewer, copyScope(), 403)
	call("GET", "/api/records/pull"+qs, viewer, nil, 403)
	call("GET", "/api/care-plans"+qs, viewer, nil, 403)
	call("GET", "/api/summary"+qs+"&date="+clock.AddDays(clock.Today(), -1), viewer, nil, 403)
	post("/care-plan-logs/"+logID+"/complete", recorder, copyScope(), 200)
	cls := copyScope()
	cls["name"] = "家庭填写的课程"
	cls["weekday"] = clock.ISOWeekday(clock.Now())
	cls["startTime"] = "10:00"
	cls["endTime"] = "11:00"
	cls["startDate"] = clock.Today()
	post("/interest-classes", owner, cls, 200)
	s1 := call("GET", "/api/class-sessions/today"+qs, owner, nil, 200)["items"].([]any)
	s2 := call("GET", "/api/class-sessions/today"+qs, owner, nil, 200)["items"].([]any)
	if len(s1) != 1 || len(s2) != 1 {
		t.Fatal("session generation not idempotent")
	}
	sid := s1[0].(map[string]any)["sessionId"].(string)
	pk := copyScope()
	pk["type"] = "send"
	post("/class-sessions/"+sid+"/pickup", owner, pk, 200)
	delete(pk, "requestId")
	post("/class-sessions/"+sid+"/pickup", recorder, pk, 409)
	pk["type"] = "pick"
	pk["requestId"] = clock.UUID()
	post("/class-sessions/"+sid+"/pickup", recorder, pk, 200)
	sr := copyScope()
	sr["status"] = "attended"
	sr["note"] = "记录了本节课堂内容"
	sr["workImageUrls"] = []string{"/files/foreign-family/other.jpg"}
	post("/class-sessions/"+sid+"/record", recorder, sr, 400)
	sr["workImageUrls"] = []string{}
	sr["requestId"] = clock.UUID()
	post("/class-sessions/"+sid+"/record", recorder, sr, 200)
	post("/class-sessions/"+sid+"/record", viewer, sr, 403)
	// 待办责任只能由本人或管理员闭环，卡片详情不向只读者泄露他人待办。
	td := copyScope()
	td["content"] = "仅创建者负责的待办"
	td["assigneeOpenid"] = users[0]
	td["dueAt"] = clock.NowMS() + 3600000
	todo := post("/todos/assign", owner, td, 200)
	todoID := todo["id"].(string)
	post("/todos/"+todoID+"/complete", recorder, copyScope(), 403)
	post("/todos/"+todoID+"/complete", viewer, copyScope(), 403)
	post("/todos/"+todoID+"/complete", owner, copyScope(), 200)
	// 支付接口不开放，配置只包含微信流量主广告位。
	configView := call("GET", "/api/config", "", nil, 200)
	if configView["monetization"] != "wechat_ads" {
		t.Fatal("unexpected monetization mode")
	}
	payRequest, _ := http.NewRequest("POST", server.URL+"/api/pay/virtual/callback", strings.NewReader(`<xml/>`))
	payResponse, err := http.DefaultClient.Do(payRequest)
	if err != nil {
		t.Fatal(err)
	}
	payResponse.Body.Close()
	if payResponse.StatusCode != 404 && payResponse.StatusCode != 405 {
		t.Fatal("payment route should not be active")
	}
	// 真实图片上传与私有签名链接，未授权的用户不能上传或直接读取路径。
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	uploadImage := func(token string, want int) map[string]any {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		writer.WriteField("familyId", family)
		part, _ := writer.CreateFormFile("file", "test.png")
		part.Write(pngData.Bytes())
		writer.Close()
		req, _ := http.NewRequest("POST", server.URL+"/api/uploads", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out response
		if err = json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("upload: status %d want %d", res.StatusCode, want)
		}
		var data map[string]any
		json.Unmarshal(out.Data, &data)
		return data
	}
	uploadImage(viewer, 403)
	uploadImage(outsider, 403)
	uploaded := uploadImage(owner, 200)
	fileURL := uploaded["url"].(string)
	res, err := http.Get(fileURL)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal("valid private file signature rejected")
	}
	res, err = http.Get(server.URL + uploaded["path"].(string))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal("unsigned private file should be inaccessible")
	}
	photoSession := copyScope()
	photoSession["status"] = "attended"
	photoSession["workImageUrls"] = []string{fileURL}
	post("/class-sessions/"+sid+"/record", owner, photoSession, 200)
	// 相同类型的并发记录在真实数据库上仍只生成一条。
	now := clock.NowMS()
	var wg sync.WaitGroup
	statuses := make(chan int, 2)
	for _, token := range []string{owner, recorder} {
		wg.Add(1)
		go func(token string) {
			defer wg.Done()
			r := map[string]any{"id": clock.UUID(), "type": "temp", "params": map[string]any{"value": 36.7}, "occurredAt": now, "updatedAt": now - 86400000}
			m := copyScope()
			m["records"] = []any{r}
			m["requestId"] = clock.UUID()
			raw, _ := json.Marshal(m)
			req, _ := http.NewRequest("POST", server.URL+"/api/records/batch", bytes.NewReader(raw))
			req.Header.Set("Authorization", "Bearer "+token)
			res, e := http.DefaultClient.Do(req)
			if e != nil {
				statuses <- 0
				return
			}
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			statuses <- res.StatusCode
		}(token)
	}
	wg.Wait()
	close(statuses)
	for status := range statuses {
		if status != 200 {
			t.Fatalf("concurrent write %d", status)
		}
	}
	pulled := call("GET", "/api/records/pull"+qs, owner, nil, 200)
	records := pulled["records"].([]any)
	if len(records) != 1 {
		t.Fatalf("concurrent dedup failed: %d", len(records))
	}
	rec := records[0].(map[string]any)
	cursor := pulled["nextCursor"].(string)
	empty := call("GET", "/api/records/pull"+qs+"&cursor="+url.QueryEscape(cursor), owner, nil, 200)
	if empty["nextCursor"] != cursor {
		t.Fatal("empty pull lost cursor")
	}
	// 删除优先于旧编辑版本，并向已推进的同步游标返回墓碑。
	deletion := copyScope()
	deletion["records"] = []any{map[string]any{"id": rec["id"], "type": "temp", "params": map[string]any{"value": 36.7}, "occurredAt": now, "updatedAt": now - 2*86400000, "isDeleted": true}}
	post("/records/batch", owner, deletion, 200)
	pulled = call("GET", "/api/records/pull"+qs+"&cursor="+url.QueryEscape(cursor), owner, nil, 200)
	if len(pulled["records"].([]any)) != 1 || pulled["records"].([]any)[0].(map[string]any)["isDeleted"] != true {
		t.Fatal("tombstone not synchronized")
	}
	// 超过原有 90 天窗口的补记仍会进入增量同步。
	oldRecord := copyScope()
	oldID := clock.UUID()
	oldRecord["records"] = []any{map[string]any{"id": oldID, "type": "other", "params": map[string]any{"text": "旧日期的补记"}, "occurredAt": now - 120*86400000, "updatedAt": now - 120*86400000}}
	post("/records/batch", owner, oldRecord, 200)
	oldPull := call("GET", "/api/records/pull"+qs, owner, nil, 200)["records"].([]any)
	foundOld := false
	for _, row := range oldPull {
		if row.(map[string]any)["id"] == oldID {
			foundOld = true
		}
	}
	if !foundOld {
		t.Fatal("old-dated record was lost from incremental sync")
	}
	call("GET", "/api/records/pull"+qs+"&cursor=invalid", owner, nil, 400)
	h := copyScope()
	h["windowStart"] = now - 3600000
	h["windowEnd"] = now
	h["shift"] = "custom"
	handover := post("/handovers/generate", owner, h, 200)
	assigned := copyScope()
	assigned["handoverId"] = handover["handoverId"]
	assigned["content"] = "卡片中的私有责任待办"
	assigned["assigneeOpenid"] = users[0]
	assigned["dueAt"] = clock.NowMS() + 3600000
	post("/todos/assign", owner, assigned, 200)
	if clock.DateStr(time.UnixMilli(now-3600000)) == clock.Today() {
		detail := call("GET", "/api/handovers/"+handover["handoverId"].(string)+qs, viewer, nil, 200)
		if len(detail["todos"].([]any)) != 0 {
			t.Fatal("viewer saw another member's todo")
		}
	}
	call("GET", "/api/report/weekly"+qs, owner, nil, 200)
	exp := copyScope()
	exp["type"] = "archive"
	post("/export/build", owner, exp, 200)
	t.Run("scheduler ignores inactive families babies and templates", func(t *testing.T) {
		b := post("/babies", owner, map[string]any{"familyId": family, "name": "调度测试宝宝", "birthday": "2025-01-01", "consent": true}, 200)["id"].(string)
		p := post("/care-plans", owner, map[string]any{"familyId": family, "babyId": b, "title": "调度测试计划", "timeOfDay": "09:00", "startDate": clock.Today(), "repeatRule": map[string]any{"type": "daily"}}, 200)
		pid := p["plan"].(map[string]any)["id"].(string)
		c := post("/interest-classes", owner, map[string]any{"familyId": family, "babyId": b, "name": "调度测试课程", "weekday": clock.ISOWeekday(clock.Now()), "startTime": "09:00", "endTime": "10:00", "startDate": clock.Today(), "nextPayDate": clock.Today()}, 200)
		cid := c["class"].(map[string]any)["id"].(string)
		due := clock.NowMS()
		if _, err := db.ExecContext(ctx, `UPDATE care_plan_logs SET due_at=? WHERE plan_id=?`, due, pid); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE class_sessions SET due_at=? WHERE class_id=?`, due, cid); err != nil {
			t.Fatal(err)
		}
		todo := post("/todos/assign", owner, map[string]any{"familyId": family, "babyId": b, "content": "调度测试待办", "dueAt": due - 7200000, "assigneeOpenid": users[0]}, 200)["id"].(string)
		check := func(wantTemplates, wantTodo bool) {
			t.Helper()
			plans, err := repository.ListActivePlansOnDate(ctx, db, clock.Today())
			if err != nil {
				t.Fatal(err)
			}
			classes, err := repository.ListActiveClassesOnDate(ctx, db, clock.Today(), clock.ISOWeekday(clock.Now()))
			if err != nil {
				t.Fatal(err)
			}
			fees, err := repository.ListFeeDueClasses(ctx, db, clock.Today(), clock.Today())
			if err != nil {
				t.Fatal(err)
			}
			planDue, err := repository.ListDueLogs(ctx, db, due-1, due+1)
			if err != nil {
				t.Fatal(err)
			}
			classDue, err := repository.ListDueSessions(ctx, db, due-1, due+1)
			if err != nil {
				t.Fatal(err)
			}
			todos, err := repository.ListOverdueTodos(ctx, db, due, 1800000)
			if err != nil {
				t.Fatal(err)
			}
			found := make([]bool, 6)
			for _, v := range plans {
				found[0] = found[0] || v.ID == pid
			}
			for _, v := range classes {
				found[1] = found[1] || v.ID == cid
			}
			for _, v := range fees {
				found[2] = found[2] || v.ID == cid
			}
			for _, v := range planDue {
				found[3] = found[3] || v.BabyID == b
			}
			for _, v := range classDue {
				found[4] = found[4] || v.BabyID == b
			}
			for _, v := range todos {
				found[5] = found[5] || v.ID == todo
			}
			for i, got := range found {
				want := wantTemplates
				if i == 5 {
					want = wantTodo
				}
				if got != want {
					t.Errorf("query %d: included=%v want=%v", i, got, want)
				}
			}
		}
		check(true, true)
		for _, tc := range []struct {
			name, disable, restore string
			wantTodo               bool
		}{
			{"paused", `UPDATE care_plans SET enabled=0 WHERE baby_id=?`, `UPDATE care_plans SET enabled=1 WHERE baby_id=?`, true},
			{"deleted templates", `UPDATE care_plans SET is_deleted=1 WHERE baby_id=?`, `UPDATE care_plans SET is_deleted=0 WHERE baby_id=?`, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := db.ExecContext(ctx, tc.disable, b); err != nil {
					t.Fatal(err)
				}
				defer db.ExecContext(ctx, tc.restore, b)
				column := "enabled"
				value := 0
				if tc.name == "deleted templates" {
					column = "is_deleted"
					value = 1
				}
				if _, err := db.ExecContext(ctx, `UPDATE interest_classes SET `+column+`=? WHERE baby_id=?`, value, b); err != nil {
					t.Fatal(err)
				}
				defer db.ExecContext(ctx, `UPDATE interest_classes SET `+column+`=? WHERE baby_id=?`, 1-value, b)
				check(false, tc.wantTodo)
			})
		}
		t.Run("deleted baby", func(t *testing.T) {
			if _, err := db.ExecContext(ctx, `UPDATE babies SET is_deleted=1 WHERE id=?`, b); err != nil {
				t.Fatal(err)
			}
			defer db.ExecContext(ctx, `UPDATE babies SET is_deleted=0 WHERE id=?`, b)
			check(false, false)
		})
		t.Run("dissolved family", func(t *testing.T) {
			if _, err := db.ExecContext(ctx, `UPDATE families SET status='dissolved' WHERE id=?`, family); err != nil {
				t.Fatal(err)
			}
			defer db.ExecContext(ctx, `UPDATE families SET status='active' WHERE id=?`, family)
			check(false, false)
		})
		t.Run("schedule edits replace pending instances and update reminder time", func(t *testing.T) {
			planInput := map[string]any{"familyId": family, "babyId": b, "title": "调度测试计划", "timeOfDay": "12:34", "startDate": clock.Today(), "repeatRule": map[string]any{"type": "daily"}}
			classInput := map[string]any{"familyId": family, "babyId": b, "name": "调度测试课程", "weekday": clock.ISOWeekday(clock.Now()), "startTime": "12:34", "endTime": "13:34", "startDate": clock.Today()}
			update := func(path string, input map[string]any) {
				input["requestId"] = clock.UUID()
				call("PUT", "/api"+path, owner, input, 200)
			}
			update("/care-plans/"+pid, planInput)
			update("/interest-classes/"+cid, classInput)
			wantDue, _ := clock.DueAt(clock.Today(), "12:34")
			for _, table := range []string{"care_plan_logs", "class_sessions"} {
				var got int64
				if err := db.QueryRowContext(ctx, `SELECT due_at FROM `+table+` WHERE baby_id=?`, b).Scan(&got); err != nil {
					t.Fatal(err)
				}
				if got != wantDue {
					t.Fatalf("%s retained old reminder time: %d want %d", table, got, wantDue)
				}
			}
			planInput["startDate"] = clock.AddDays(clock.Today(), 1)
			classInput["weekday"] = clock.ISOWeekday(clock.Now())%7 + 1
			update("/care-plans/"+pid, planInput)
			update("/interest-classes/"+cid, classInput)
			babyQS := "?" + url.Values{"familyId": {family}, "babyId": {b}}.Encode()
			for _, endpoint := range []string{"/care-plan-logs/today", "/class-sessions/today"} {
				items := call("GET", "/api"+endpoint+babyQS, owner, nil, 200)["items"].([]any)
				if len(items) != 0 {
					t.Fatalf("%s kept a pending instance after moving the schedule", endpoint)
				}
			}
			planInput["startDate"] = clock.Today()
			classInput["weekday"] = clock.ISOWeekday(clock.Now())
			update("/care-plans/"+pid, planInput)
			update("/interest-classes/"+cid, classInput)
			for _, endpoint := range []string{"/care-plan-logs/today", "/class-sessions/today"} {
				items := call("GET", "/api"+endpoint+babyQS, owner, nil, 200)["items"].([]any)
				if len(items) != 1 {
					t.Fatalf("%s failed to regenerate exactly one instance after moving back", endpoint)
				}
			}
		})
	})
	t.Run("shared invite QR and membership notifications", func(t *testing.T) {
		oldTransport := http.DefaultTransport
		oldWechat, oldSubscribe := cfg.WeChat, cfg.Subscribe
		defer func() { http.DefaultTransport = oldTransport; cfg.WeChat = oldWechat; cfg.Subscribe = oldSubscribe }()
		cfg.WeChat.AppID, cfg.WeChat.Secret = "test-app", "test-secret"
		cfg.WeChat.SecCheck = false
		cfg.Subscribe = map[string]config.Template{
			"join_request": {ID: "request-template", Page: "pages/setup/index", Fields: map[string]string{"content": "thing1", "time": "time2"}},
			"join_result":  {ID: "result-template", Page: "pages/setup/index", Fields: map[string]string{"content": "thing1", "time": "time2"}},
		}
		sent := []map[string]any{}
		qrCalls := 0
		http.DefaultTransport = integrationTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "api.weixin.qq.com" {
				return oldTransport.RoundTrip(r)
			}
			body := []byte(`{"errcode":0}`)
			switch r.URL.Path {
			case "/cgi-bin/token":
				body = []byte(`{"access_token":"test-access-token","expires_in":7200}`)
			case "/cgi-bin/message/subscribe/send":
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					return nil, err
				}
				sent = append(sent, payload)
			case "/wxa/getwxacodeunlimit":
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					return nil, err
				}
				if payload["page"] != "pages/setup/index" || !strings.HasPrefix(payload["scene"].(string), "c=") {
					t.Errorf("incorrect QR landing page: %+v", payload)
				}
				qrCalls++
				body = pngData.Bytes()
			default:
				t.Errorf("unexpected WeChat endpoint: %s", r.URL.Path)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body))}, nil
		})
		if _, err := db.ExecContext(ctx, `UPDATE families SET member_limit=4 WHERE id=?`, family); err != nil {
			t.Fatal(err)
		}
		inv := post("/families/"+family+"/invite", owner, map[string]any{"familyId": family, "role": "recorder"}, 200)
		code := inv["code"].(string)
		for _, tc := range []struct {
			token string
			want  int
		}{{"", 401}, {viewer, 403}, {recorder, 403}, {outsider, 403}, {owner, 200}} {
			req, _ := http.NewRequest("GET", server.URL+"/api/invites/qrcode?code="+code, nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != tc.want {
				t.Fatalf("QR status %d want %d: %s", res.StatusCode, tc.want, raw)
			}
			if tc.want == 200 && (!bytes.Equal(raw, pngData.Bytes()) || res.Header.Get("Content-Type") != "image/png") {
				t.Fatal("QR binary response changed")
			}
		}
		if qrCalls != 1 {
			t.Fatalf("unexpected QR calls: %d", qrCalls)
		}
		grant := func(token, tmpl string) {
			t.Helper()
			post("/subscribe/grant", token, map[string]any{"tmplId": tmpl, "result": "accept"}, 200)
		}
		dispatch := func() {
			t.Helper()
			if err := svc.SendMemberNotifications(ctx); err != nil {
				t.Fatal(err)
			}
		}
		grant(owner, "request-template")
		grant(outsider, "result-template")
		join := map[string]any{"familyId": family, "code": code, "nickname": "通知测试成员"}
		member := post("/families/join", outsider, join, 200)["memberId"].(string)
		post("/families/join", outsider, join, 200)
		delete(join, "requestId")
		post("/families/join", outsider, join, 200)
		statusQS := "?familyId=" + family
		if call("GET", "/api/families/join-status"+statusQS, outsider, nil, 200)["status"] != "pending" {
			t.Fatal("missing pending join status")
		}
		dispatch()
		dispatch()
		if len(sent) != 1 || sent[0]["touser"] != users[0] || sent[0]["template_id"] != "request-template" {
			t.Fatalf("join notifications not deduplicated: %+v", sent)
		}
		if sent[0]["page"] != "pages/setup/index?familyId="+family+"&notice=join_request" {
			t.Fatal("notification lost family context")
		}
		approval := map[string]any{"familyId": family, "approve": false}
		post("/members/"+member+"/approve", owner, approval, 200)
		post("/members/"+member+"/approve", owner, approval, 200)
		dispatch()
		dispatch()
		if len(sent) != 2 || sent[1]["touser"] != users[3] || sent[1]["template_id"] != "result-template" {
			t.Fatalf("rejected-result notification missing: %+v", sent)
		}
		if call("GET", "/api/families/join-status"+statusQS, outsider, nil, 200)["status"] != "none" {
			t.Fatal("rejected member still pending")
		}
		grant(owner, "request-template")
		grant(outsider, "result-template")
		delete(join, "requestId")
		member = post("/families/join", outsider, join, 200)["memberId"].(string)
		// Approval before the scheduler runs suppresses a stale pending-application notification.
		post("/members/"+member+"/approve", owner, map[string]any{"familyId": family, "approve": true}, 200)
		dispatch()
		dispatch()
		if len(sent) != 3 || sent[2]["touser"] != users[3] {
			t.Fatalf("stale application notified or approval missing: %+v", sent)
		}
		if sent[2]["page"] != "pages/setup/index?familyId="+family+"&notice=join_result" {
			t.Fatal("approval result lost family context")
		}
		if call("GET", "/api/families/join-status"+statusQS, outsider, nil, 200)["status"] != "active" {
			t.Fatal("approved member cannot enter")
		}
		var remain int
		if err := db.QueryRowContext(ctx, `SELECT remain FROM quotas WHERE openid=? AND tmpl_id='result-template'`, users[3]).Scan(&remain); err != nil || remain != 0 {
			t.Fatalf("result quota not consumed: %d %v", remain, err)
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM quotas WHERE openid IN (?,?)`, users[0], users[3]); err != nil {
			t.Fatal(err)
		}
	})
	// 一次性网页登录码只能兑换一次。
	code := post("/auth/web-code", owner, nil, 200)["code"].(string)
	post("/auth/web-exchange", "", map[string]any{"code": code}, 200)
	post("/auth/web-exchange", "", map[string]any{"code": code}, 401)
	post("/families/"+family+"/restore", owner, copyScope(), 409)
	call("DELETE", "/api/families/"+family+qs, owner, map[string]any{"requestId": clock.UUID()}, 200)
	call("GET", "/api/bootstrap"+qs, owner, nil, 403)
	post("/families/"+family+"/restore", owner, map[string]any{}, 200)
	call("GET", "/api/bootstrap"+qs, owner, nil, 200)
	// 删除数据库和排入文件清理任务同事务提交。
	dir := filepath.Join(cfg.Upload.Dir, family)
	if e = os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "test.jpg"), []byte("test-only"), 0600); e != nil {
		t.Fatal(e)
	}
	call("DELETE", "/api/families/"+family+qs, owner, map[string]any{"requestId": clock.UUID()}, 200)
	post("/families/"+family+"/purge", owner, map[string]any{}, 200)
	if e = svc.CleanupFamilyFiles(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal("purged family files remain on disk")
	}
	family = ""
}
func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

type integrationTransport func(*http.Request) (*http.Response, error)

func (f integrationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func purgeTestFamily(ctx context.Context, tx *sql.Tx, family string) error {
	return repository.PurgeFamily(ctx, tx, family, "")
}
