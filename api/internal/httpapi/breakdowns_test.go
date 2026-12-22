package httpapi_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/google/uuid"
)

func init() { openapi3filter.RegisterBodyDecoder("image/png", openapi3filter.FileBodyDecoder) }

var png, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

func (e *env) assetID(name string) (id string) {
	e.t.Helper()
	if err := e.db.QueryRow("SELECT id FROM assets WHERE name = $1", name).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return
}

// report sends a breakdown with a key. Extra fields replace the defaults.
func (c *client) report(key string, extra M) (int, M) {
	c.t.Helper()
	in := M{"asset_id": c.assetID("เครื่องปั๊ม 250T #1"), "symptom": "เสียงดังผิดปกติ", "machine_condition": "abnormal"}
	for k, v := range extra {
		in[k] = v
	}
	req := httptest.NewRequest("POST", "/api/v1/breakdowns", jsonBody(in))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	status, raw := c.send(req)
	return status, parse(c.t, raw)
}

func (c *client) opened(extra M) M {
	c.t.Helper()
	status, out := c.report(uuid.NewString(), extra)
	if status != 201 {
		c.t.Fatal(status, out)
	}
	return out
}

func (c *client) upload(wo any, kind, name string, data []byte) (int, M) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("kind", kind)
	part, _ := w.CreateFormFile("file", name)
	_, _ = part.Write(data)
	w.Close()
	req := httptest.NewRequest("POST", job(wo)+"/attachments", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	status, raw := c.send(req)
	return status, parse(c.t, raw)
}

// inbox lists the titles of a person's notifications, newest first.
func (c *client) inbox() (titles []string) {
	c.t.Helper()
	for _, n := range c.want(200, "", "GET", "/api/v1/notifications", nil)["items"].([]any) {
		titles = append(titles, n.(M)["level"].(string)+": "+n.(M)["title"].(string))
	}
	return
}

func job(id any) string { return fmt.Sprint("/api/v1/work-orders/", id) }

func sameTime(t *testing.T, got any, want time.Time) {
	t.Helper()
	s, _ := got.(string)
	if at, err := time.Parse(time.RFC3339Nano, s); err != nil || !at.Equal(want) {
		t.Errorf("time = %v, want %v", got, want)
	}
}

func TestReportBreakdown(t *testing.T) {
	e := setup(t)
	operator, tech, off, boss := e.login("E1001"), e.login("M2001"), e.login("M2002"), e.login("M3001")
	tech.want(204, "", "PUT", "/api/v1/me/duty", M{"on_duty": true})
	tech.want(204, "", "PUT", "/api/v1/me/duty", M{"on_duty": true})
	if me := tech.want(200, "", "GET", "/api/v1/me", nil); me["on_duty"] != true {
		t.Error(me)
	}

	stopped := time.Now().Add(-10 * time.Minute).UTC().Truncate(time.Millisecond)
	d := operator.opened(M{"machine_condition": "stopped", "happened_at": stopped, "symptom": "  ไม่ทำงาน ", "impact_note": " ", "affected_qty": 20})
	if !regexp.MustCompile(`^BM-\d{6}-0001$`).MatchString(d["no"].(string)) || d["status"] != "Submitted" || d["priority"] != "P3" || d["symptom"] != "ไม่ทำงาน" || d["impact_note"] != nil || d["line_code"] != "LN01" {
		t.Errorf("job = %v", d)
	}
	sameTime(t, d["stopped_since"], stopped)
	if target := d["sla_target"].(M); target["priority"] != "P3" || target["restoration_minutes"].(float64) <= 0 {
		t.Error(target)
	}
	if n := e.count("SELECT count(*) FROM restoration_periods WHERE wo_id = $1 AND started_at = $2", d["id"], stopped); n != 1 {
		t.Error("the restoration clock must start when the machine stopped")
	}
	if got := tech.inbox(); !slices.Equal(got, []string{"critical: งานด่วน ยังไม่มีคนรับ"}) {
		t.Errorf("on duty got %v", got)
	}
	if got := off.inbox(); len(got) != 0 {
		t.Errorf("off duty got %v", got)
	}
	if got := boss.inbox(); !slices.Equal(got, []string{"critical: แจ้งซ่อมใหม่ รอคัดกรอง"}) {
		t.Errorf("supervisor got %v", got)
	}

	// Still running: no downtime, and nobody is alarmed. A safety risk is P1.
	d = operator.opened(nil)
	if d["stopped_since"] != nil || boss.inbox()[0] != "info: แจ้งซ่อมใหม่ รอคัดกรอง" || len(tech.inbox()) != 1 {
		t.Error(d)
	}
	if d = operator.opened(M{"safety_risk": true}); d["priority"] != "P1" || len(tech.inbox()) != 2 {
		t.Error(d)
	}

	for name, extra := range map[string]M{
		"no symptom": {"symptom": " "}, "unknown condition": {"machine_condition": "fine"}, "future": {"happened_at": time.Now().Add(time.Hour)}, "negative": {"affected_qty": -1},
		"another line": {"asset_id": e.assetID("CNC Lathe #1")}, "previous job is not closed": {"previous_id": d["id"]},
	} {
		if status, out := operator.report(uuid.NewString(), extra); status != 422 {
			t.Errorf("%s: %d %v", name, status, out)
		}
	}
	if status, _ := operator.report("again", nil); status != 400 {
		t.Error("a bad key was accepted")
	}
	if n := e.count("SELECT last_value FROM number_sequences"); n != 3 {
		t.Errorf("refused reports used up numbers: %d", n)
	}
	if _, err := e.db.Exec("UPDATE work_order_events SET note = 'x'"); err == nil {
		t.Error("history can be rewritten")
	}

	// A follow-up links the closed job of the same machine.
	if _, err := e.db.Exec("UPDATE work_orders SET status = 'Closed', closed_at = now() WHERE id = $1", d["id"]); err != nil {
		t.Fatal(err)
	}
	if next := operator.opened(M{"previous_id": d["id"]}); next["previous_no"] != d["no"] {
		t.Error(next)
	}
}

func TestReportsAreIdempotentAndNumberedWithoutGaps(t *testing.T) {
	e := setup(t)
	operator, tech := e.login("E1001"), e.login("M2001")
	key := uuid.NewString()
	var wg sync.WaitGroup
	var mu sync.Mutex
	statuses, ids, numbers := map[int]int{}, map[any]bool{}, map[any]bool{}
	for range 8 {
		wg.Go(func() {
			status, d := operator.report(key, nil)
			_, other := operator.report(uuid.NewString(), nil)
			mu.Lock()
			defer mu.Unlock()
			statuses[status]++
			ids[d["id"]] = true
			numbers[other["no"]] = true
		})
	}
	wg.Wait()
	if statuses[201] != 1 || statuses[200] != 7 || len(ids) != 1 {
		t.Errorf("one key gave %v, %d jobs", statuses, len(ids))
	}
	if n := e.count("SELECT max(right(wo_no, 4)::int) FROM work_orders"); len(numbers) != 8 || n != 9 {
		t.Errorf("%d numbers, last %d", len(numbers), n)
	}
	if status, out := operator.report(key, M{"symptom": "อื่น"}); status != 409 || out["code"] != "idempotency_key_reused" {
		t.Error(status, out)
	}
	if status, _ := tech.report(key, nil); status != 201 {
		t.Error("another person's key must not matter:", status)
	}
}

func TestWorkOrdersStayInScope(t *testing.T) {
	e := setup(t)
	operator, boss := e.login("E1001"), e.login("M3001")
	mine := operator.opened(nil)
	hidden := boss.opened(M{"asset_id": e.assetID("CNC Lathe #1"), "symptom": "แกนสั่น 100%"})
	total := func(c *client, query string) float64 {
		t.Helper()
		return c.want(200, "", "GET", "/api/v1/work-orders"+query, nil)["total"].(float64)
	}
	for query, want := range map[string][2]float64{
		"": {1, 2}, "?mine=true": {1, 1}, "?status=open": {1, 2}, "?status=Closed,Rejected": {0, 0}, "?status=Submitted": {1, 2}, "?priority=P3": {1, 2}, "?priority=P1": {0, 0},
		"?q=100%25": {0, 1}, "?q=" + strings.ToLower(mine["no"].(string)): {1, 1}, "?asset_id=" + mine["asset_id"].(string): {1, 1}, "?line_id=" + hidden["line_id"].(string): {0, 1},
	} {
		if got := [2]float64{total(operator, query), total(boss, query)}; got != want {
			t.Errorf("%q = %v, want %v", query, got, want)
		}
	}
	operator.want(400, "bad_request", "GET", "/api/v1/work-orders?asset_id=x", nil)
	operator.want(404, "not_found", "GET", job(hidden["id"]), nil)
	operator.want(404, "not_found", "POST", job(hidden["id"])+"/request-cancel", M{"reason": "x"})
	if status, _ := operator.upload(hidden["id"], "before", "x.png", png); status != 404 {
		t.Error("uploaded out of scope:", status)
	}
	_, f := boss.upload(hidden["id"], "before", "x.png", png)
	operator.want(404, "not_found", "GET", fmt.Sprint("/api/v1/attachments/", f["id"]), nil)

	// The audit log follows the same lines.
	manager := e.login("M4001")
	seen := func() (n int) {
		for _, a := range manager.want(200, "", "GET", "/api/v1/audit-logs?page_size=100", nil)["items"].([]any) {
			if a.(M)["entity_id"] == hidden["id"] {
				n++
			}
		}
		return
	}
	if n := seen(); n != 2 {
		t.Errorf("manager sees %d entries", n)
	}
	if _, err := e.db.Exec("UPDATE user_scopes SET area_id = l.area_id, line_id = l.id FROM production_lines l WHERE l.code = 'LN01' AND user_id = $1", e.userID("M4001")); err != nil {
		t.Fatal(err)
	}
	if n := seen(); n != 0 {
		t.Errorf("a manager of another line sees %d entries", n)
	}
}

func TestTriage(t *testing.T) {
	e := setup(t)
	operator, tech, boss := e.login("E1001"), e.login("M2001"), e.login("M3001")
	d := operator.opened(nil)
	path := job(d["id"])
	move := func(c *client, status int, code string, in M) M {
		t.Helper()
		return c.want(status, code, "POST", path+"/transitions", in)
	}
	for _, c := range []*client{operator, tech, e.login("Q5001"), e.login("A0001")} {
		move(c, 403, "forbidden", M{"to": "UnderTriage"})
	}
	move(boss, 409, "invalid_transition", M{"to": "Rejected", "reason": "x"}) // not before triage starts
	move(boss, 409, "invalid_transition", M{"to": "Closed"})
	move(boss, 200, "", M{"to": "UnderTriage"})
	move(boss, 409, "invalid_transition", M{"to": "UnderTriage"})

	d = boss.want(200, "", "POST", path+"/triage", M{"priority": "P2", "impact_note": "ไลน์ช้า", "affected_qty": 5})
	if d["priority"] != "P2" || d["impact_note"] != "ไลน์ช้า" || d["sla_target"].(M)["priority"] != "P2" || len(d["events"].([]any)) != 3 {
		t.Error(d)
	}
	boss.want(422, "validation_failed", "POST", path+"/triage", M{"priority": "P5"})

	move(boss, 422, "validation_failed", M{"to": "Rejected", "reason": " "})
	d = move(boss, 200, "", M{"to": "Rejected", "reason": "ไม่ใช่งานซ่อม"})
	if last := d["events"].([]any)[3].(M); last["status"] != "Rejected" || last["note"] != "ไม่ใช่งานซ่อม" || last["actor_name"] != "ธนา วงศ์ไทย" {
		t.Error(last)
	}
	if got := operator.inbox(); !slices.Equal(got, []string{"info: ใบแจ้งของคุณ: ปฏิเสธ"}) {
		t.Error(got)
	}
	boss.want(409, "work_order_ended", "POST", path+"/triage", M{"priority": "P1"})
	if status, out := operator.upload(d["id"], "before", "x.png", png); status != 409 {
		t.Error(status, out)
	}
}

func TestDuplicates(t *testing.T) {
	e := setup(t)
	operator, boss := e.login("E1001"), e.login("M3001")
	a, b := operator.opened(nil), operator.opened(nil)
	dup := func(from, to any) (int, M) {
		return boss.call("POST", job(from)+"/transitions", M{"to": "Duplicate", "duplicate_of_id": to})
	}
	for _, to := range []any{nil, a["id"], uuid.NewString()} {
		if status, _ := dup(a["id"], to); status != 422 {
			t.Errorf("duplicate of %v = %d", to, status)
		}
	}
	// Each marked as a copy of the other at the same time: one must remain.
	var wg sync.WaitGroup
	var got [2]int
	wg.Go(func() { got[0], _ = dup(a["id"], b["id"]) })
	wg.Go(func() { got[1], _ = dup(b["id"], a["id"]) })
	wg.Wait()
	slices.Sort(got[:])
	if got != [2]int{200, 422} {
		t.Fatalf("got %v", got)
	}
	if n := e.count("SELECT count(*) FROM work_orders WHERE status = 'Duplicate' AND duplicate_of_id IS NOT NULL"); n != 1 {
		t.Errorf("%d duplicates", n)
	}
}

func TestCancelRequest(t *testing.T) {
	e := setup(t)
	operator, boss := e.login("E1001"), e.login("M3001")
	d := operator.opened(nil)
	path := job(d["id"])
	ask := func(c *client, status int, code string) M {
		t.Helper()
		return c.want(status, code, "POST", path+"/request-cancel", M{"reason": "แจ้งผิดเครื่อง"})
	}
	ask(boss, 403, "forbidden")
	boss.want(409, "no_open_request", "POST", path+"/decline-cancel", M{"reason": "x"})
	operator.want(422, "validation_failed", "POST", path+"/request-cancel", M{"reason": " "})
	if r := ask(operator, 200, "")["cancel_request"].(M); r["reason"] != "แจ้งผิดเครื่อง" || r["requested_by_name"] != "สมชาย ใจดี" {
		t.Error(r)
	}
	ask(operator, 409, "request_exists")
	if got := boss.inbox()[0]; got != "warning: ผู้แจ้งขอยกเลิกใบ" {
		t.Error(got)
	}
	if out := boss.want(200, "", "POST", path+"/decline-cancel", M{"reason": "เครื่องเสียจริง"}); out["cancel_request"] != nil || out["status"] != "Submitted" {
		t.Error(out)
	}
	if got := operator.inbox()[0]; got != "info: ไม่ยกเลิกใบ: เครื่องเสียจริง" {
		t.Error(got)
	}
	ask(operator, 200, "")
	if out := boss.want(200, "", "POST", path+"/transitions", M{"to": "Cancelled", "reason": "ตามคำขอ"}); out["cancel_request"] != nil || out["status"] != "Cancelled" {
		t.Error(out)
	}
	ask(operator, 409, "not_cancellable")
}

func TestPhotos(t *testing.T) {
	e := setup(t)
	operator, tech := e.login("E1001"), e.login("M2001")
	d := operator.opened(nil)
	status, f := operator.upload(d["id"], "before", "../../รูป1.png", png)
	if status != 201 || f["name"] != "รูป1.png" || f["mime"] != "image/png" {
		t.Fatal(status, f)
	}
	if status, again := operator.upload(d["id"], "before", "retry.png", png); status != 201 || again["id"] != f["id"] {
		t.Error("the same picture was stored twice:", status, again)
	}
	status, raw := tech.send(httptest.NewRequest("GET", fmt.Sprint("/api/v1/attachments/", f["id"]), nil))
	if status != 200 || !bytes.Equal(raw, png) {
		t.Error(status, len(raw))
	}
	if status, _ := e.anon().send(httptest.NewRequest("GET", fmt.Sprint("/api/v1/attachments/", f["id"]), nil)); status != 401 {
		t.Error("a picture is public:", status)
	}

	big := func(n int) []byte { return append(slices.Clone(png), make([]byte, n-len(png))...) }
	for _, c := range []struct {
		who        *client
		kind, name string
		data       []byte
		want       int
	}{
		{operator, "before", "a.png", []byte("<script>alert(1)</script>"), 415}, {operator, "before", "a.png", nil, 415}, {operator, "before", "a.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 415},
		{operator, "selfie", "a.png", png, 422}, {operator, "before", "a.png", big(10<<20 + 1), 413}, {operator, "before", "a.png", big(10 << 20), 201}, {tech, "before", "a.png", png, 403},
	} {
		if status, out := c.who.upload(d["id"], c.kind, c.name, c.data); status != c.want {
			t.Errorf("%s, %d bytes = %d %v, want %d", c.name, len(c.data), status, out, c.want)
		}
	}
	operator.want(400, "bad_request", "POST", job(d["id"])+"/attachments", M{})

	// Sent together, they still stop at ten.
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[int]int{}
	for i := range 12 {
		wg.Go(func() {
			status, _ := operator.upload(d["id"], "other", "x.png", append(slices.Clone(png), byte(i)))
			mu.Lock()
			got[status]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if got[201] != 8 || got[409] != 4 {
		t.Errorf("got %v", got)
	}
	if out := operator.want(200, "", "GET", job(d["id"]), nil); len(out["attachments"].([]any)) != 10 {
		t.Error(out["attachments"])
	}
}

func TestReadingNotifications(t *testing.T) {
	e := setup(t)
	operator, boss := e.login("E1001"), e.login("M3001")
	for range 3 {
		operator.opened(nil)
	}
	unread := func(want float64) []any {
		t.Helper()
		out := boss.want(200, "", "GET", "/api/v1/notifications?page_size=2", nil)
		if out["unread"] != want || out["total"] != 3.0 || len(out["items"].([]any)) != 2 {
			t.Errorf("%v, want %v unread", out, want)
		}
		return out["items"].([]any)
	}
	first := unread(3)[0].(M)
	operator.want(204, "", "POST", "/api/v1/notifications/read", M{"id": first["id"]}) // somebody else's: no effect
	unread(3)
	boss.want(204, "", "POST", "/api/v1/notifications/read", M{"id": first["id"]})
	unread(2)
	boss.want(204, "", "POST", "/api/v1/notifications/read", M{})
	unread(0)
}
