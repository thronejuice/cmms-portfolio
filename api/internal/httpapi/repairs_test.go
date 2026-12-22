package httpapi_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// people signs in everyone the repair tests need.
type people struct{ operator, tech, tech2, boss, manager, prod, admin *client }

func (e *env) people() people {
	p := people{e.login("E1001"), e.login("M2001"), e.login("M2002"), e.login("M3001"), e.login("M4001"), e.login("P3001"), e.login("A0001")}
	p.tech.want(204, "", "PUT", "/api/v1/me/duty", M{"on_duty": true})
	return p
}

// do posts to one of the job's endpoints and expects success.
func (c *client) do(id any, path string, in any) M {
	c.t.Helper()
	return c.want(200, "", "POST", job(id)+"/"+path, in)
}

func (c *client) put(id any, path string, in any) M {
	c.t.Helper()
	return c.want(200, "", "PUT", job(id)+"/"+path, in)
}

func (c *client) refused(status int, code string, id any, path string, in any) M {
	c.t.Helper()
	return c.want(status, code, "POST", job(id)+"/"+path, in)
}

func (c *client) to(id any, status string, extra ...M) M {
	c.t.Helper()
	in := M{"to": status}
	for _, x := range extra {
		for k, v := range x {
			in[k] = v
		}
	}
	return c.do(id, "transitions", in)
}

func (e *env) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(query, args...); err != nil {
		e.t.Fatal(err)
	}
}

// wait moves the whole job into the past, as if that many minutes went by.
func (e *env) wait(id any, minutes int) {
	e.t.Helper()
	by := fmt.Sprintf("%d minutes", minutes)
	e.exec(`UPDATE work_orders SET detected_at = detected_at - $2::interval, reported_at = reported_at - $2::interval, acknowledged_at = acknowledged_at - $2::interval,
		arrived_at = arrived_at - $2::interval, restored_at = restored_at - $2::interval WHERE id = $1`, id, by)
	for _, table := range []string{"downtime_events", "restoration_periods", "sla_pauses"} {
		e.exec("UPDATE "+table+" SET started_at = started_at - $2::interval, ended_at = ended_at - $2::interval WHERE wo_id = $1", id, by)
	}
	e.exec("UPDATE work_order_requests SET created_at = created_at - $2::interval WHERE wo_id = $1", id, by)
}

func (e *env) term(kind, name string) (id string) {
	e.t.Helper()
	if err := e.db.QueryRow("SELECT id FROM taxonomy_terms WHERE kind = $1 AND name = $2", kind, name).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return
}

func (e *env) findings(cause string) M {
	e.t.Helper()
	return M{"failure_category_id": e.term("failure_category", "Mechanical"), "root_cause_id": e.term("root_cause", cause), "repair_action_id": e.term("repair_action", "Replace")}
}

// testing takes an urgent job up to the point where production has to confirm the machine.
func (p people) testing(extra M) (id any) {
	p.tech.t.Helper()
	in := M{"machine_condition": "stopped"}
	for k, v := range extra {
		in[k] = v
	}
	id = p.operator.opened(in)["id"]
	for _, s := range []string{"Acknowledged", "OnSite", "Diagnosing", "Repairing", "Testing"} {
		p.tech.to(id, s)
	}
	return
}

func clock(d M, metric string) string {
	for _, m := range d["sla"].([]any) {
		if m := m.(M); m["metric"] == metric {
			return fmt.Sprintf("%v/%v %v", m["elapsed_minutes"], m["target_minutes"], m["state"])
		}
	}
	return "none"
}

func TestWholeRepair(t *testing.T) {
	e := setup(t)
	p := e.people()
	id := p.testing(nil)
	if got := p.operator.inbox(); !slices.Equal(got, []string{"info: ช่างถึงหน้างานแล้ว", "info: วิภา ศรีสุข รับงานของคุณแล้ว"}) {
		t.Error(got)
	}
	if got := p.prod.inbox(); !slices.Equal(got, []string{"warning: ซ่อมเสร็จ รอยืนยันเครื่อง"}) {
		t.Error(got)
	}
	status := func(want string) {
		t.Helper()
		if x := p.operator.want(200, "", "GET", "/api/v1/assets/"+e.assetID("เครื่องปั๊ม 250T #1"), nil); x["status"] != want {
			t.Errorf("machine is %v, want %s", x["status"], want)
		}
	}
	status("stopped")
	p.tech.refused(403, "forbidden", id, "transitions", M{"to": "Restored"})
	p.boss.refused(403, "forbidden", id, "transitions", M{"to": "Restored"})

	// A failed test goes back to the same technician.
	p.prod.refused(422, "validation_failed", id, "transitions", M{"to": "Repairing"})
	p.prod.to(id, "Repairing", M{"reason": "ยังมีเสียง"})
	if got := p.tech.inbox()[0]; got != "critical: ทดสอบไม่ผ่าน ซ่อมต่อ" {
		t.Error(got)
	}
	p.tech.to(id, "Testing")
	e.wait(id, 10)
	d := p.prod.to(id, "Restored")
	if clock(d, "restoration") != "10/240 met" || d["stopped_since"] != nil || d["lead_name"] != "วิภา ศรีสุข" {
		t.Error(clock(d, "restoration"), d)
	}
	status("running")

	// Running normally for 100 minutes does not count when it breaks again.
	e.wait(id, 100)
	p.prod.to(id, "Reopened", M{"reason": "หยุดอีก", "machine_stopped": true})
	status("stopped")
	e.wait(id, 5)
	if d = p.boss.want(200, "", "GET", job(id), nil); clock(d, "restoration") != "15/240 ok" || len(d["downtimes"].([]any)) != 2 {
		t.Error(clock(d, "restoration"), d["downtimes"])
	}
	for _, s := range []string{"Acknowledged", "OnSite", "Diagnosing", "Repairing", "Testing"} {
		p.tech.to(id, s)
	}
	p.prod.to(id, "Restored")

	out := p.boss.refused(409, "close_blocked", id, "transitions", M{"to": "Closed"})
	if len(out["details"].([]any)) != 3 {
		t.Error(out)
	}
	p.tech.put(id, "classification", e.findings("Wear"))
	p.manager.refused(403, "forbidden", id, "transitions", M{"to": "Closed"})
	if d = p.boss.to(id, "Closed"); d["closed_at"] == nil || d["triaged_at"] == nil {
		t.Error(d)
	}
	if got := p.operator.inbox()[0]; got != "info: ใบแจ้งของคุณ: ปิดงาน" {
		t.Error(got)
	}
	// Closed is final.
	p.boss.refused(409, "invalid_transition", id, "transitions", M{"to": "Reopened", "reason": "x"})
	p.boss.refused(409, "work_order_ended", id, "comments", M{"text": "x"})
	p.boss.want(409, "work_order_ended", "PUT", job(id)+"/classification", M{})
	p.boss.refused(409, "work_order_ended", id, "correct-stop", M{"stopped_at": time.Now(), "reason": "x"})
	p.boss.refused(409, "work_order_ended", id, "assignments", M{"lead_id": e.userID("M2002")})
	if status, _ := p.tech.upload(id, "after", "x.png", png); status != 409 {
		t.Error(status)
	}
}

func TestTakingAJob(t *testing.T) {
	e := setup(t)
	p := e.people()
	id := p.operator.opened(M{"machine_condition": "stopped"})["id"]
	p.tech2.refused(403, "forbidden", id, "transitions", M{"to": "Acknowledged"}) // off duty
	p.boss.refused(403, "forbidden", id, "transitions", M{"to": "Acknowledged"})
	calm := p.operator.opened(nil)["id"]
	p.tech.refused(403, "forbidden", calm, "transitions", M{"to": "Acknowledged"}) // still running

	// The first one wins.
	p.tech2.want(204, "", "PUT", "/api/v1/me/duty", M{"on_duty": true})
	var wg sync.WaitGroup
	var got [2]int
	for i, c := range []*client{p.tech, p.tech2} {
		wg.Go(func() { got[i], _ = c.call("POST", job(id)+"/transitions", M{"to": "Acknowledged"}) })
	}
	wg.Wait()
	winner, loser := p.tech, p.tech2
	if got[1] == 200 {
		winner, loser = loser, winner
	}
	if slices.Sort(got[:]); got != [2]int{200, 409} {
		t.Fatal(got)
	}
	loser.refused(403, "forbidden", id, "transitions", M{"to": "OnSite"})
	loser.want(403, "forbidden", "PUT", job(id)+"/classification", M{})
	winner.to(id, "OnSite")

	if n := winner.want(200, "", "GET", "/api/v1/work-orders?assigned=true", nil)["total"]; n != 1.0 {
		t.Error(n)
	}
	if n := loser.want(200, "", "GET", "/api/v1/work-orders?assigned=true", nil)["total"]; n != 0.0 {
		t.Error(n)
	}
	// The review afterwards completes the triage.
	if d := p.boss.do(id, "triage", M{"priority": "P2"}); d["triaged_at"] == nil {
		t.Error(d)
	}
}

func TestAssignmentAndHandover(t *testing.T) {
	e := setup(t)
	p := e.people()
	one, two := e.userID("M2001"), e.userID("M2002")
	id := p.operator.opened(nil)["id"]
	p.boss.refused(409, "not_triaged", id, "assignments", M{"lead_id": one})
	p.boss.want(409, "not_assigned", "PUT", job(id)+"/classification", M{})

	// Dispatch is all or nothing.
	p.boss.refused(422, "validation_failed", id, "dispatch", M{"priority": "P1", "lead_id": e.userID("E1001")})
	if d := p.boss.want(200, "", "GET", job(id), nil); d["status"] != "Submitted" || d["priority"] != "P3" {
		t.Error("half a dispatch was saved:", d)
	}
	p.tech.refused(403, "forbidden", id, "dispatch", M{"priority": "P1", "lead_id": one})
	p.tech.want(403, "forbidden", "GET", job(id)+"/technicians", nil)
	list := p.boss.want(200, "", "GET", job(id)+"/technicians", nil)["items"].([]any)
	if len(list) != 2 || list[0].(M)["name"] != "วิภา ศรีสุข" || list[0].(M)["on_duty"] != true {
		t.Error(list)
	}
	d := p.boss.do(id, "dispatch", M{"priority": "P1", "lead_id": one, "member_ids": []string{two, two, one}})
	if d["status"] != "Assigned" || d["priority"] != "P1" || d["triaged_at"] == nil || len(d["crew"].([]any)) != 2 {
		t.Error(d)
	}
	if got := p.tech2.inbox(); !slices.Equal(got, []string{"critical: คุณได้รับมอบหมายงาน"}) {
		t.Error(got)
	}
	p.boss.refused(409, "already_assigned", id, "dispatch", M{"priority": "P1", "lead_id": one})

	// The lead asks to hand over; the supervisor reassigns, and both hear about it.
	p.boss.do(id, "assignments", M{"lead_id": one})
	p.tech2.refused(403, "forbidden", id, "request-help", M{"kind": "help", "reason": "x"})
	p.tech.refused(422, "validation_failed", id, "request-help", M{"kind": "rest", "reason": "x"})
	d = p.tech.do(id, "request-help", M{"kind": "handover", "reason": "เลิกกะ"})
	if d["help_request"].(M)["kind"] != "handover" {
		t.Error(d["help_request"])
	}
	p.tech.refused(409, "request_exists", id, "request-help", M{"kind": "help", "reason": "x"})
	d = p.boss.do(id, "assignments", M{"lead_id": two})
	if d["help_request"] != nil || d["lead_id"] != two || p.tech.inbox()[0] != "info: งานนี้ส่งต่อให้ ณัฐ พรหมมา แล้ว คุณไม่ต้องทำต่อ" || p.tech2.inbox()[0] != "critical: คุณได้รับมอบหมายงาน" {
		t.Error(d["help_request"], p.tech.inbox(), p.tech2.inbox())
	}
	p.tech.refused(403, "forbidden", id, "transitions", M{"to": "Acknowledged"})
	p.tech2.to(id, "Acknowledged")

	p.tech2.do(id, "request-help", M{"kind": "help", "reason": "ยกของหนัก"})
	p.tech.refused(403, "forbidden", id, "close-help", nil)
	if d = p.boss.do(id, "close-help", nil); d["help_request"] != nil || p.tech2.inbox()[0] != "info: หัวหน้าปิดคำขอของคุณ ทำงานเดิมต่อ" {
		t.Error(d, p.tech2.inbox())
	}
	p.tech2.refused(409, "no_open_request", id, "close-help", nil)
}

func TestClosingRules(t *testing.T) {
	e := setup(t)
	p := e.people()

	// Late: the reason comes from the list.
	id := p.testing(nil)
	e.wait(id, 300)
	p.prod.to(id, "Restored")
	p.tech.put(id, "classification", e.findings("Wear"))
	if out := p.boss.refused(409, "close_blocked", id, "transitions", M{"to": "Closed"}); len(out["details"].([]any)) != 1 {
		t.Error(out)
	}
	p.boss.refused(422, "validation_failed", id, "transitions", M{"to": "Closed", "breach_reason_id": e.term("root_cause", "Wear")})
	reason := e.term("sla_breach_reason", "รออะไหล่")
	if d := p.boss.to(id, "Closed", M{"breach_reason_id": reason}); d["breach_reason_id"] != reason || clock(d, "restoration") != "300/240 breached" {
		t.Error(d)
	}

	// Unknown cause on P3: the supervisor explains.
	id = p.testing(nil)
	p.prod.to(id, "Restored")
	p.tech.put(id, "classification", e.findings("ไม่ทราบสาเหตุ"))
	p.boss.refused(409, "close_blocked", id, "transitions", M{"to": "Closed"})
	p.manager.refused(409, "no_exception_needed", id, "approve-unknown-cause", M{"reason": "x"})
	p.boss.to(id, "Closed", M{"unknown_cause_reason": "ตรวจแล้วไม่พบ"})

	// On P1: a manager approves, and a change of cause or priority asks again.
	id = p.testing(M{"safety_risk": true})
	p.tech.put(id, "classification", e.findings("ไม่ทราบสาเหตุ"))
	p.manager.refused(409, "no_exception_needed", id, "approve-unknown-cause", M{"reason": "x"}) // not restored yet
	p.prod.to(id, "Restored")
	if got := p.manager.inbox()[0]; got != "warning: ไม่ทราบสาเหตุราก รออนุมัติข้อยกเว้น" {
		t.Error(got)
	}
	p.boss.refused(409, "close_blocked", id, "transitions", M{"to": "Closed", "unknown_cause_reason": "x"})
	p.boss.refused(403, "forbidden", id, "approve-unknown-cause", M{"reason": "x"})
	p.manager.do(id, "approve-unknown-cause", M{"reason": "เฝ้าดูต่อ"})
	p.boss.do(id, "triage", M{"priority": "P2"})
	p.boss.refused(409, "close_blocked", id, "transitions", M{"to": "Closed"})
	p.manager.do(id, "approve-unknown-cause", M{"reason": "เฝ้าดูต่อ"})
	p.tech.put(id, "classification", e.findings("Wear"))
	p.tech.put(id, "classification", e.findings("ไม่ทราบสาเหตุ"))
	p.boss.refused(409, "close_blocked", id, "transitions", M{"to": "Closed"})
	p.manager.do(id, "approve-unknown-cause", M{"reason": "เฝ้าดูต่อ"})
	p.boss.to(id, "Closed")
}

func TestRecordingTheRepair(t *testing.T) {
	e := setup(t)
	p := e.people()
	one, two := e.userID("M2001"), e.userID("M2002")
	id := p.testing(nil)
	p.boss.do(id, "assignments", M{"lead_id": one, "member_ids": []string{two}})

	// The lists: right kind, and a retired choice stays only where it already is.
	wear := e.findings("Wear")
	p.tech.want(422, "validation_failed", "PUT", job(id)+"/classification", M{"root_cause_id": wear["repair_action_id"]})
	p.tech.put(id, "classification", wear)
	p.admin.want(200, "", "PATCH", "/api/v1/taxonomy/"+wear["root_cause_id"].(string), M{"is_active": false})
	wear["diagnosis"] = " ลูกปืนแตก "
	if d := p.tech.put(id, "classification", wear); d["diagnosis"] != "ลูกปืนแตก" || d["root_cause_id"] != wear["root_cause_id"] {
		t.Error(d)
	}
	p.tech.put(id, "classification", M{})
	p.tech.want(422, "validation_failed", "PUT", job(id)+"/classification", wear)

	now := time.Now()
	log := func(from, to int, who any) M {
		return M{"user_id": who, "activity": "เปลี่ยนลูกปืน", "started_at": now.Add(time.Duration(from) * time.Minute), "ended_at": now.Add(time.Duration(to) * time.Minute)}
	}
	p.tech2.do(id, "work-logs", log(-60, -30, nil))
	p.tech2.refused(422, "validation_failed", id, "work-logs", log(-31, -10, nil)) // overlaps
	p.tech2.do(id, "work-logs", log(-30, -10, nil))
	p.tech2.refused(403, "forbidden", id, "work-logs", log(-60, -30, one)) // only the lead writes for others
	p.tech.do(id, "work-logs", log(-10, -5, two))
	p.tech.refused(422, "validation_failed", id, "work-logs", log(-5, -10, nil))
	p.tech.refused(422, "validation_failed", id, "work-logs", log(5, 30, nil))
	p.boss.refused(422, "validation_failed", id, "work-logs", log(-10, -5, nil)) // not in the crew
	if d := p.boss.do(id, "work-logs", log(-10, -5, one)); len(d["work_logs"].([]any)) != 4 {
		t.Error(d["work_logs"])
	}
	p.operator.refused(403, "forbidden", id, "work-logs", log(-10, -5, one))

	part := M{"code": "brg-6205", "name": "ตลับลูกปืน 6205", "unit": "ชิ้น", "qty": 2.5}
	for range 2 {
		d := p.tech.put(id, "parts", part)
		if list := d["parts"].([]any); len(list) != 1 || list[0].(M)["qty"] != 2.5 || list[0].(M)["code"] != "BRG-6205" {
			t.Error(list)
		}
	}
	p.tech.want(422, "validation_failed", "PUT", job(id)+"/parts", M{"code": "x", "qty": 1})
	p.tech.want(422, "validation_failed", "PUT", job(id)+"/parts", M{"code": "x", "qty": -1})
	if d := p.tech.put(id, "parts", M{"code": "BRG-6205", "qty": 0}); len(d["parts"].([]any)) != 0 {
		t.Error(d["parts"])
	}
	if status, _ := p.tech.upload(id, "after", "x.png", png); status != 201 {
		t.Error("the crew cannot add photos:", status)
	}
	if status, _ := p.prod.upload(id, "after", "x.png", png); status != 403 {
		t.Error(status)
	}

	// A message reaches the people on the job, not its author.
	e.login("Q5001").refused(403, "forbidden", id, "comments", M{"text": "x"})
	before := len(p.tech.inbox())
	if d := p.tech.do(id, "comments", M{"text": strings.Repeat("ก", 70)}); d["comments"].([]any)[0].(M)["user_name"] != "วิภา ศรีสุข" {
		t.Error(d["comments"])
	}
	want := "info: วิภา ศรีสุข: " + strings.Repeat("ก", 60) + "…"
	for _, c := range []*client{p.operator, p.tech2, p.boss} {
		if got := c.inbox()[0]; got != want {
			t.Error(got)
		}
	}
	if len(p.tech.inbox()) != before || len(p.manager.inbox()) != 0 {
		t.Error("the author or an outsider was told")
	}
}

func TestMachineTimesAndCorrections(t *testing.T) {
	e := setup(t)
	p := e.people()
	now := time.Now().UTC().Truncate(time.Millisecond)
	id := p.operator.opened(nil)["id"]
	fix := func(at time.Time) M { return M{"stopped_at": at, "reason": "ดูจากกล้อง"} }
	p.boss.refused(409, "never_stopped", id, "correct-stop", fix(now))
	p.boss.do(id, "dispatch", M{"priority": "P3", "lead_id": e.userID("M2001")})
	p.tech2.refused(403, "forbidden", id, "machine-stopped", nil)
	if d := p.tech.do(id, "machine-stopped", nil); d["stopped_since"] == nil {
		t.Error(d)
	}
	p.tech.refused(409, "already_stopped", id, "machine-stopped", nil)
	e.wait(id, 30)
	p.boss.refused(422, "validation_failed", id, "correct-stop", fix(now.Add(-40*time.Minute))) // it was running when reported

	stopped := p.operator.opened(M{"machine_condition": "stopped"})["id"]
	p.tech.refused(403, "forbidden", stopped, "correct-stop", fix(now))
	p.boss.refused(422, "validation_failed", stopped, "correct-stop", fix(now.Add(time.Hour)))
	at := now.Add(-20 * time.Minute)
	d := p.boss.do(stopped, "correct-stop", fix(at))
	sameTime(t, d["stopped_since"], at)
	sameTime(t, d["detected_at"], at)
	if clock(d, "restoration") != "20/240 ok" {
		t.Error(clock(d, "restoration"))
	}

	// The wrong machine: another line, so the job moves out of the operator's sight and off the first machine.
	cnc := e.assetID("CNC Lathe #1")
	p.boss.refused(422, "validation_failed", stopped, "correct-asset", M{"asset_id": d["asset_id"], "reason": "x"})
	p.operator.refused(403, "forbidden", stopped, "correct-asset", M{"asset_id": cnc, "reason": "x"})
	if d = p.boss.do(stopped, "correct-asset", M{"asset_id": cnc, "reason": "สแกนผิด"}); d["asset_id"] != cnc || d["line_code"] != "LN03" {
		t.Error(d)
	}
	p.operator.want(404, "not_found", "GET", job(stopped), nil)

	// The crew has to look after the new line.
	e.exec("UPDATE user_scopes SET area_id = l.area_id, line_id = l.id FROM production_lines l WHERE l.code = 'LN01' AND user_id = $1", e.userID("M2001"))
	p.boss.refused(409, "crew_out_of_scope", id, "correct-asset", M{"asset_id": cnc, "reason": "x"})
	p.boss.refused(422, "validation_failed", stopped, "dispatch", M{"priority": "P3", "lead_id": e.userID("M2001")})

	// A cancelled job stops its clocks.
	d = p.boss.to(stopped, "Cancelled", M{"reason": "แจ้งผิด"})
	if d["stopped_since"] != nil || len(d["sla"].([]any)) != 0 {
		t.Error(d)
	}
}

func TestWaiting(t *testing.T) {
	e := setup(t)
	p := e.people()
	id := p.testing(nil)
	p.prod.to(id, "Repairing", M{"reason": "x"})
	eta := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Millisecond)
	p.tech.want(409, "not_waiting", "PUT", job(id)+"/parts-eta", M{"parts_eta": eta})
	p.tech.refused(422, "validation_failed", id, "transitions", M{"to": "WaitingParts", "reason": "มอเตอร์", "parts_eta": time.Now().Add(-time.Hour)})
	d := p.tech.to(id, "WaitingParts", M{"reason": "มอเตอร์", "parts_eta": eta})
	sameTime(t, d["parts_eta"], eta)
	bangkok := time.FixedZone("", 7*3600)
	if got, want := p.boss.inbox()[0], "warning: งานรออะไหล่ คาดว่าได้ "+eta.In(bangkok).Format("02/01/2006 15:04"); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	p.tech.put(id, "parts-eta", M{"parts_eta": eta.Add(time.Hour)})
	if d = p.tech.to(id, "Repairing"); d["parts_eta"] != nil {
		t.Error(d["parts_eta"])
	}

	p.prod.refused(409, "not_waiting", id, "production-ready", nil)
	p.tech.to(id, "WaitingProduction", M{"reason": "ขอทดลองเดิน"})
	p.tech.refused(403, "forbidden", id, "production-ready", nil)
	if d = p.prod.do(id, "production-ready", nil); d["production_ready_at"] == nil || d["status"] != "WaitingProduction" {
		t.Error(d)
	}
	p.prod.refused(409, "not_waiting", id, "production-ready", nil)
	if d = p.tech.to(id, "Repairing"); d["production_ready_at"] != nil {
		t.Error(d)
	}
}

func TestCancelRequestEndsWhenTheRepairStarts(t *testing.T) {
	e := setup(t)
	p := e.people()
	id := p.operator.opened(M{"machine_condition": "stopped"})["id"]
	p.operator.do(id, "request-cancel", M{"reason": "หายเอง"})
	for _, s := range []string{"Acknowledged", "OnSite", "Diagnosing"} {
		p.tech.to(id, s)
	}
	if d := p.tech.to(id, "Repairing"); d["cancel_request"] != nil {
		t.Error(d)
	}
	if got := p.operator.inbox()[0]; got != "warning: ยกเลิกใบไม่ได้แล้ว เพราะช่างเริ่มซ่อม" {
		t.Error(got)
	}
	p.operator.refused(409, "not_cancellable", id, "request-cancel", M{"reason": "x"})
}

func TestActing(t *testing.T) {
	e := setup(t)
	p := e.people()
	now := time.Now()
	deputy := e.userID("M2002")
	in := func(who string, from, to int) M {
		return M{"deputy_id": who, "starts_at": now.Add(time.Duration(from) * time.Minute), "ends_at": now.Add(time.Duration(to) * time.Minute)}
	}
	add := func(c *client, status int, body M, extra ...any) M {
		t.Helper()
		for i := 0; i < len(extra); i += 2 {
			body[extra[i].(string)] = extra[i+1]
		}
		return c.want(status, "", "POST", "/api/v1/actings", body)
	}
	for _, who := range []string{e.userID("A0001"), e.userID("Q5001"), e.userID("M3001")} { // admin, read-only, oneself
		add(p.boss, 422, in(who, -1, 60))
	}
	add(p.boss, 422, in(deputy, 60, -1))
	add(p.boss, 422, in(deputy, -60, -1))
	add(p.boss, 403, in(deputy, -1, 60), "principal_id", e.userID("M4001"))
	add(p.admin, 422, in(deputy, -1, 60), "principal_id", e.userID("M2001")) // a technician has nothing to hand over
	if n := len(p.boss.want(200, "", "GET", "/api/v1/actings/deputies", nil)["items"].([]any)); n != 5 {
		t.Errorf("%d possible deputies", n)
	}

	mine, theirs := p.testing(nil), p.testing(nil)
	hidden := p.boss.opened(M{"asset_id": e.assetID("CNC Lathe #1")})["id"]
	p.tech2.refused(403, "forbidden", mine, "triage", M{"priority": "P2"})
	a := add(p.boss, 201, in(deputy, -1, 60))
	add(p.admin, 201, in(e.userID("E1001"), -1, 60), "principal_id", e.userID("M3001"))
	add(p.boss, 201, in(e.userID("M2001"), 30, 60)) // not yet

	// The deputy decides for the supervisor, and the record says so.
	me := p.tech2.want(200, "", "GET", "/api/v1/me", nil)
	if x := me["actings"].([]any)[0].(M); x["principal_name"] != "ธนา วงศ์ไทย" || !slices.Equal(x["roles"].([]any), []any{"supervisor"}) {
		t.Error(me)
	}
	d := p.tech2.do(mine, "triage", M{"priority": "P2"})
	events := d["events"].([]any)
	if last := events[len(events)-1].(M); last["actor_name"] != "ณัฐ พรหมมา" || last["on_behalf_of_name"] != "ธนา วงศ์ไทย" {
		t.Error(last)
	}
	if log := p.manager.want(200, "", "GET", "/api/v1/audit-logs?page_size=1&entity_id="+mine.(string), nil)["items"].([]any)[0].(M); log["on_behalf_of_name"] != "ธนา วงศ์ไทย" || log["action"] != "triage" {
		t.Error(log)
	}
	p.tech.refused(403, "forbidden", mine, "triage", M{"priority": "P3"})

	// It reaches the supervisor's lines and notifications, though the operator's own scope is one line.
	p.operator.do(hidden, "triage", M{"priority": "P2"})
	p.boss.opened(nil)
	if got := p.tech2.inbox(); !slices.Contains(got, "info: แจ้งซ่อมใหม่ รอคัดกรอง") {
		t.Error(got)
	}

	// Nobody closes their own repair, not even as a deputy, and not after leaving the crew.
	for _, id := range []any{mine, theirs} {
		p.prod.to(id, "Restored")
		p.tech.put(id, "classification", e.findings("Wear"))
	}
	p.boss.do(theirs, "triage", M{"priority": "P3"})
	e.exec("INSERT INTO work_logs (wo_id, user_id, activity, started_at, ended_at, created_by) VALUES ($1, $2, 'x', now() - interval '2 hours', now() - interval '1 hour', $2)", mine, deputy)
	p.tech2.refused(403, "own_repair", mine, "transitions", M{"to": "Closed"})
	p.tech2.to(theirs, "Closed")

	// A deputy cannot pass it on.
	p.tech2.want(403, "forbidden", "POST", "/api/v1/actings", in(e.userID("M2001"), -1, 60))
	if n := p.tech2.want(200, "", "GET", "/api/v1/actings", nil)["total"]; n != 1.0 {
		t.Error("sees other people's:", n)
	}
	if n := p.admin.want(200, "", "GET", "/api/v1/actings", nil)["total"]; n != 3.0 {
		t.Error(n)
	}

	path := fmt.Sprintf("/api/v1/actings/%v/cancel", a["id"])
	p.manager.want(404, "not_found", "POST", path, nil)
	p.boss.want(204, "", "POST", path, nil)
	p.boss.want(409, "already_cancelled", "POST", path, nil)
	p.tech2.refused(403, "forbidden", mine, "triage", M{"priority": "P1"})
	e.exec("UPDATE users SET status = 'inactive' WHERE employee_code = 'M3001'")
	p.operator.want(404, "not_found", "GET", job(hidden), nil)
}

// A list carries enough to show whose turn it is, without opening each job.
func TestJobRows(t *testing.T) {
	e := setup(t)
	p := e.people()
	id := p.testing(nil)
	p.tech.do(id, "request-help", M{"kind": "help", "reason": "ยกของหนัก"})
	row := func(c *client, query string) M {
		t.Helper()
		return c.first("/api/v1/work-orders?" + query)
	}
	tech := e.userID("M2001")
	r := row(p.boss, "technician_id="+tech)
	if r["id"] != id || len(r["downtimes"].([]any)) != 1 || r["help_request"].(M)["reason"] != "ยกของหนัก" || r["cancel_request"] != nil || r["crew"].([]any)[0].(M)["user_id"] != tech || clock(r, "restoration") != "0/240 ok" {
		t.Error(r)
	}
	if n := p.boss.want(200, "", "GET", "/api/v1/work-orders?technician_id="+e.userID("M2002"), nil)["total"]; n != 0.0 {
		t.Error("jobs of the other technician:", n)
	}
	// Somebody who worked on the job still counts after it is handed over.
	from := time.Now().Add(-time.Hour)
	p.tech.do(id, "work-logs", M{"activity": "ถอด", "started_at": from, "ended_at": from.Add(time.Minute)})
	p.boss.do(id, "assignments", M{"lead_id": e.userID("M2002")})
	if r = row(p.boss, "status=Testing"); fmt.Sprint(r["worker_ids"]) != "["+tech+"]" || r["lead_id"] == tech || r["help_request"] != nil {
		t.Error(r)
	}
	// Copies are listed on the job itself.
	copied := p.boss.opened(nil)
	p.boss.to(copied["id"], "Duplicate", M{"duplicate_of_id": id})
	if d := p.boss.want(200, "", "GET", job(id), nil)["duplicates"].([]any); len(d) != 1 || d[0].(M)["no"] != copied["no"] {
		t.Error(d)
	}
	if r = row(p.boss, "status=Duplicate"); len(r["sla"].([]any)) != 0 {
		t.Error("a duplicate has no SLA:", r["sla"])
	}
	if a := e.login("M4001").first("/api/v1/audit-logs?entity_type=work_order"); a["entity_name"] != copied["no"] {
		t.Error(a)
	}
}

func TestWorkforce(t *testing.T) {
	e := setup(t)
	p := e.people()
	names := func(c *client) string {
		t.Helper()
		return fmt.Sprint(field(c.want(200, "", "GET", "/api/v1/technicians", nil), "employee_code"))
	}
	if got := names(p.boss); got != "[M2001 M2002]" { // the one on duty first
		t.Error(got)
	}
	e.exec("UPDATE user_scopes SET area_id = l.area_id, line_id = l.id FROM production_lines l WHERE l.code = 'LN02' AND user_id = $1", e.userID("M2002"))
	e.exec("UPDATE user_scopes SET area_id = l.area_id, line_id = l.id FROM production_lines l WHERE l.code = 'LN01' AND user_id = $1", e.userID("M3001"))
	if got := names(p.boss); got != "[M2001]" {
		t.Error("supervisor of LN01 sees", got)
	}
	// A technician sees the list only while standing in for somebody.
	p.manager.want(201, "", "POST", "/api/v1/actings", M{"deputy_id": e.userID("M2001"), "starts_at": time.Now().Add(-time.Minute), "ends_at": time.Now().Add(time.Hour)})
	if got := names(p.tech); got != "[M2001 M2002]" {
		t.Error("deputy sees", got)
	}
	if a := p.manager.first("/api/v1/actings"); a["created_by_name"] != "ปราณี มั่นคง" {
		t.Error(a)
	}
}
