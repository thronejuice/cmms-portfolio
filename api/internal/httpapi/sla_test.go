package httpapi_test

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// alerts runs one round and returns the new SLA messages as "who: message".
func (p people) alerts() (out []string) {
	p.boss.t.Helper()
	if _, err := p.boss.svc.SendSLAAlerts(p.boss.t.Context()); err != nil {
		p.boss.t.Fatal(err)
	}
	for _, x := range []struct {
		who string
		c   *client
	}{{"tech", p.tech}, {"tech2", p.tech2}, {"boss", p.boss}, {"manager", p.manager}, {"prod", p.prod}, {"operator", p.operator}} {
		for _, m := range x.c.inbox() {
			if strings.Contains(m, " SLA") {
				out = append(out, x.who+": "+m)
			}
		}
		x.c.want(204, "", "POST", "/api/v1/notifications/read", M{})
	}
	p.boss.exec("DELETE FROM notifications")
	return
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSLAAlerts(t *testing.T) {
	e := setup(t)
	p := e.people()
	id := p.operator.opened(M{"machine_condition": "stopped", "safety_risk": true})["id"]
	p.tech.to(id, "Acknowledged")
	p.tech.to(id, "OnSite")
	same(t, p.alerts())

	// P1 has 60 minutes: 30, 48 and 60, each once.
	e.wait(id, 29)
	same(t, p.alerts())
	e.wait(id, 1)
	same(t, p.alerts(), "tech: warning: Restoration SLA ใช้ไป 50%")
	same(t, p.alerts())
	e.wait(id, 18)
	same(t, p.alerts(), "boss: warning: Restoration SLA ใช้ไป 80%")
	e.wait(id, 12)
	same(t, p.alerts(), "manager: critical: เกิน Restoration SLA")
	e.wait(id, 600)
	same(t, p.alerts())

	// The targets of a new priority are announced anew: 660 of 240 minutes. P3 answers to the supervisor.
	p.boss.do(id, "triage", M{"priority": "P3"})
	same(t, p.alerts(), "tech: warning: Restoration SLA ใช้ไป 50%", "boss: warning: Restoration SLA ใช้ไป 80%", "boss: critical: เกิน Restoration SLA")

	// Once the machine is back, or the report is cancelled, there is nothing to say.
	for _, s := range []string{"Diagnosing", "Repairing", "Testing"} {
		p.tech.to(id, s)
	}
	p.prod.to(id, "Restored")
	other := p.operator.opened(nil)["id"]
	p.boss.to(other, "Cancelled", M{"reason": "x"})
	e.wait(id, 1000)
	e.wait(other, 1000)
	same(t, p.alerts())
}

func TestSLAAlertsWithNobodyOnTheJob(t *testing.T) {
	e := setup(t)
	p := e.people()
	id := p.operator.opened(nil)["id"] // P3: response 30, arrival 60, restoration 240
	e.wait(id, 24)
	same(t, p.alerts(), "tech: warning: Response SLA ใช้ไป 50%", "boss: warning: Response SLA ใช้ไป 80% ยังไม่มีคนรับ")

	// Several servers at once, after an outage: nothing is lost and nothing repeated.
	e.wait(id, 36)
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for range 6 {
		wg.Go(func() {
			n, err := e.svc.SendSLAAlerts(t.Context())
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += n
			mu.Unlock()
		})
	}
	wg.Wait()
	if total != 4 || e.count("SELECT count(*) FROM sla_alerts") != 6 {
		t.Errorf("sent %d", total)
	}
	same(t, p.alerts(), "tech: warning: Arrival SLA ใช้ไป 50%", "boss: warning: Arrival SLA ใช้ไป 80% ยังไม่มีคนรับ", "boss: critical: เกิน Arrival SLA", "boss: critical: เกิน Response SLA")

	// A deputy hears it too.
	e.wait(id, 60)
	now := time.Now()
	p.boss.want(201, "", "POST", "/api/v1/actings", M{"deputy_id": e.userID("M2002"), "starts_at": now.Add(-time.Minute), "ends_at": now.Add(time.Hour)})
	e.wait(id, 72)
	same(t, p.alerts(), "tech: warning: Restoration SLA ใช้ไป 50%", "boss: warning: Restoration SLA ใช้ไป 80% ยังไม่มีคนรับ", "tech2: warning: Restoration SLA ใช้ไป 80% ยังไม่มีคนรับ")
}

func TestPausingTheClock(t *testing.T) {
	e := setup(t)
	p := e.people()
	id := p.testing(nil)
	p.prod.to(id, "Repairing", M{"reason": "x"})
	why := M{"reason": "ผลิตขอเดินต่อ"}
	p.tech.refused(409, "not_waiting", id, "request-pause", why)
	e.wait(id, 60)
	p.tech.to(id, "WaitingProduction", why)
	e.wait(id, 10)
	p.prod.refused(409, "no_open_request", id, "approve-pause", nil)
	p.operator.refused(403, "forbidden", id, "request-pause", why)
	if d := p.tech.do(id, "request-pause", why); d["pause_request"].(M)["reason"] != why["reason"] {
		t.Error(d["pause_request"])
	}
	p.tech.refused(409, "request_exists", id, "request-pause", why)
	if got := p.prod.inbox()[0]; got != "warning: ช่างขอหยุดนับเวลา SLA ระหว่างรอฝ่ายผลิต" {
		t.Error(got)
	}
	p.boss.refused(403, "forbidden", id, "approve-pause", nil)
	p.prod.do(id, "decline-pause", M{"reason": "เครื่องว่างแล้ว"})
	p.tech.do(id, "request-pause", why)

	// Production answers 20 minutes later. The clock stood still since it was asked.
	e.wait(id, 20)
	if d := p.prod.do(id, "approve-pause", nil); clock(d, "restoration") != "70/240 ok" || d["pause_request"] != nil || len(d["sla_pauses"].([]any)) != 1 {
		t.Error(clock(d, "restoration"), d["pause_request"], d["sla_pauses"])
	}
	p.tech.refused(409, "already_paused", id, "request-pause", why)
	e.wait(id, 500)
	p.alerts()
	if n := e.count("SELECT count(*) FROM sla_alerts WHERE wo_id = $1 AND metric = 'restoration'", id); n != 0 {
		t.Error("alerted about a paused clock")
	}

	// Ready: it runs again although the crew is not back yet.
	p.prod.do(id, "production-ready", nil)
	p.tech.refused(409, "not_waiting", id, "request-pause", why)
	e.wait(id, 5)
	if d := p.tech.to(id, "Repairing"); clock(d, "restoration") != "75/240 ok" {
		t.Error(clock(d, "restoration"))
	}

	// Going on without an answer drops the request; going on during a pause ends it.
	p.tech.to(id, "WaitingProduction", why)
	p.tech.do(id, "request-pause", why)
	if d := p.tech.to(id, "Repairing"); d["pause_request"] != nil {
		t.Error(d["pause_request"])
	}
	p.tech.to(id, "WaitingProduction", why)
	p.boss.do(id, "request-pause", why)
	// Standing in for production does not let the requester approve it.
	now := time.Now()
	p.prod.want(201, "", "POST", "/api/v1/actings", M{"deputy_id": e.userID("M3001"), "starts_at": now.Add(-time.Minute), "ends_at": now.Add(time.Hour)})
	p.boss.refused(403, "own_repair", id, "approve-pause", nil)
	p.prod.do(id, "approve-pause", nil)
	d := p.tech.to(id, "Repairing")
	for _, x := range d["sla_pauses"].([]any) {
		if x.(M)["ended_at"] == nil {
			t.Error("still paused:", x)
		}
	}
}

func TestCleanUp(t *testing.T) {
	e := setup(t)
	live, old := e.login("E1001"), e.login("M2001")
	old.want(204, "", "POST", "/api/v1/auth/logout", nil)
	e.anon().want(401, "", "POST", "/api/v1/auth/login", M{"employee_code": "E1001", "password": "wrong"})
	if n, err := e.svc.CleanUp(t.Context()); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	attempts := e.count("SELECT count(*) FROM login_attempts")
	e.exec("UPDATE sessions SET revoked_at = now() - interval '8 days' WHERE revoked_at IS NOT NULL")
	e.exec("UPDATE login_attempts SET at = now() - interval '25 hours'")
	if n, err := e.svc.CleanUp(t.Context()); err != nil || int(n) != attempts+1 {
		t.Error(n, err)
	}
	live.want(200, "", "GET", "/api/v1/me", nil)
}
