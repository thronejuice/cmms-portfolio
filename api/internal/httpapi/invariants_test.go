package httpapi_test

import (
	"database/sql"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
)

// Each query lists jobs that break a rule. docs/INVARIANTS.md explains them. The database refuses some other
// mistakes by itself: a second open period, a period that ends before it starts, the same alert twice.
var invariants = map[string]string{
	"exactly one restoration clock runs while a job is active, and none after": `SELECT w.id FROM work_orders w WHERE (SELECT count(*) FROM restoration_periods p WHERE p.wo_id = w.id AND p.ended_at IS NULL)
		<> (w.status NOT IN ('Rejected', 'Cancelled', 'Duplicate', 'Restored', 'Closed'))::int`,
	"downtime lies within the time the machine was not right": `SELECT d.wo_id FROM downtime_events d WHERE NOT EXISTS (SELECT 1 FROM restoration_periods p WHERE p.wo_id = d.wo_id
		AND p.started_at <= d.started_at AND coalesce(d.ended_at, 'infinity') <= coalesce(p.ended_at, 'infinity'))`,
	"periods of one clock do not overlap": `SELECT a.wo_id FROM (SELECT wo_id, coalesce(ended_at, 'infinity') AS ended_at, lead(started_at) OVER (PARTITION BY wo_id ORDER BY started_at, ended_at) AS next FROM restoration_periods) a WHERE a.next < a.ended_at
		UNION SELECT a.wo_id FROM (SELECT wo_id, coalesce(ended_at, 'infinity') AS ended_at, lead(started_at) OVER (PARTITION BY wo_id ORDER BY started_at, ended_at) AS next FROM downtime_events) a WHERE a.next < a.ended_at
		UNION SELECT a.wo_id FROM (SELECT wo_id, coalesce(ended_at, 'infinity') AS ended_at, lead(started_at) OVER (PARTITION BY wo_id ORDER BY started_at, ended_at) AS next FROM sla_pauses) a WHERE a.next < a.ended_at`,
	"the clock is paused only while production holds the machine": `SELECT w.id FROM work_orders w WHERE (w.status <> 'WaitingProduction' OR w.production_ready_at IS NOT NULL)
		AND (EXISTS (SELECT 1 FROM sla_pauses p WHERE p.wo_id = w.id AND p.ended_at IS NULL) OR EXISTS (SELECT 1 FROM work_order_requests r WHERE r.wo_id = w.id AND r.kind = 'sla_pause' AND r.status = 'open'))`,
	"the last event has the status of the job":  `SELECT w.id FROM work_orders w WHERE w.status <> (SELECT e.status FROM work_order_events e WHERE e.wo_id = w.id ORDER BY e.id DESC LIMIT 1)`,
	"a restored time belongs to a restored job": `SELECT id FROM work_orders WHERE (status IN ('Restored', 'Closed')) <> (restored_at IS NOT NULL)`,
	"somebody leads every job that was taken": `SELECT w.id FROM work_orders w WHERE w.status NOT IN ('Submitted', 'UnderTriage', 'Reopened', 'Rejected', 'Cancelled', 'Duplicate')
		AND NOT EXISTS (SELECT 1 FROM work_order_assignments a WHERE a.wo_id = w.id AND a.role = 'lead')`,
	"open requests can still be answered": `SELECT r.wo_id FROM work_order_requests r JOIN work_orders w ON w.id = r.wo_id WHERE r.status = 'open' AND (r.kind = 'cancel' AND w.status NOT IN ('Submitted', 'UnderTriage', 'Assigned', 'Acknowledged', 'OnSite', 'Diagnosing')
		OR r.kind IN ('help', 'handover') AND w.status IN ('Submitted', 'UnderTriage', 'Reopened', 'Rejected', 'Cancelled', 'Duplicate', 'Restored', 'Closed'))`,
	"a closed job is complete":              `SELECT id FROM work_orders WHERE status = 'Closed' AND (failure_category_id IS NULL OR root_cause_id IS NULL OR repair_action_id IS NULL OR triaged_at IS NULL)`,
	"duplicates do not point at duplicates": `SELECT w.id FROM work_orders w JOIN work_orders m ON m.id = w.duplicate_of_id WHERE m.duplicate_of_id IS NOT NULL AND m.duplicate_of_id = w.id`,
	"nobody approves their own repair": `WITH steps AS (SELECT *, lag(status) OVER (PARTITION BY wo_id ORDER BY id) AS was FROM work_order_events)
		SELECT a.wo_id FROM steps a JOIN steps r ON r.wo_id = a.wo_id AND r.actor_id = a.actor_id AND r.id < a.id
		WHERE a.status IN ('Restored', 'Closed') AND a.was <> a.status AND r.was <> r.status AND (r.status IN ('OnSite', 'Diagnosing', 'Testing') OR r.status = 'Repairing' AND r.was <> 'Testing')`,
	"numbers have no gaps": `SELECT kind FROM number_sequences s WHERE last_value <> (SELECT count(*) FROM work_orders w WHERE w.wo_no LIKE s.kind || '-' || s.period || '-%')`,
}

// everyInvariant names the rules that are broken, or null.
var everyInvariant = func() string {
	var each []string
	for rule, query := range invariants {
		each = append(each, "SELECT '"+rule+"' AS rule WHERE EXISTS ("+query+")")
	}
	return "SELECT string_agg(rule, '; ') FROM (" + strings.Join(each, " UNION ALL ") + ") x"
}()

func (e *env) holds(after string) {
	e.t.Helper()
	var broken sql.NullString
	if err := e.db.QueryRow(everyInvariant).Scan(&broken); err != nil || broken.Valid {
		e.t.Fatalf("broken: %s %v\nafter %s", broken.String, err, after)
	}
	rows, err := e.db.Query(`SELECT was, status FROM (SELECT status, lag(status) OVER (PARTITION BY wo_id ORDER BY id) AS was FROM work_order_events) x WHERE was <> status GROUP BY 1, 2`)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var from, to domain.Status
		if err := rows.Scan(&from, &to); err != nil {
			e.t.Fatal(err)
		}
		if _, ok := domain.FindTransition(from, to); !ok && (to != domain.Assigned || !from.IsUnowned()) {
			e.t.Fatalf("%s → %s is not in the workflow\nafter %s", from, to, after)
		}
	}
}

// deputies lets the two technicians stand in for those who approve repairs.
func (p people) deputies() {
	for boss, deputy := range map[*client]string{p.prod: "M2001", p.boss: "M2002"} {
		boss.want(201, "", "POST", "/api/v1/actings", M{"deputy_id": boss.userID(deputy), "starts_at": time.Now().Add(-time.Minute), "ends_at": time.Now().Add(time.Hour)})
	}
}

// Everyone does something at random, allowed or not. The rules hold after every step, and a refusal leaves no trace.
func TestInvariantsWhateverPeopleDo(t *testing.T) {
	runs, _ := strconv.ParseUint(os.Getenv("RUNS"), 10, 64)
	for seed := range max(4, runs) { // RUNS=40 searches longer
		t.Run("", func(t *testing.T) {
			e := setup(t)
			p := e.people()
			p.deputies()
			who := []*client{p.operator, p.tech, p.tech2, p.boss, p.manager, p.prod, p.tech, p.tech2, p.boss, p.prod}
			techs := []string{e.userID("M2001"), e.userID("M2002")}
			assets := []string{e.assetID("เครื่องปั๊ม 250T #1"), e.assetID("เครื่องปั๊ม 160T #2")}
			reason, priorities := e.term("sla_breach_reason", "รออะไหล่"), []string{"P1", "P2", "P3", "P4"}
			causes := []M{e.findings("Wear"), e.findings("ไม่ทราบสาเหตุ")}
			r := rand.New(rand.NewPCG(seed, 1))
			var jobs []any
			trace := func() int {
				return e.count("SELECT (SELECT count(*) FROM audit_logs) + (SELECT count(*) FROM work_order_events) + (SELECT count(*) FROM notifications) + (SELECT count(*) FROM work_order_requests)")
			}
			done := map[string]int{}
			for step := range 300 {
				c := who[r.IntN(len(who))]
				if len(jobs) == 0 || r.IntN(25) == 0 {
					jobs = append(jobs, p.operator.opened(M{"machine_condition": []string{"stopped", "abnormal"}[r.IntN(2)], "safety_risk": r.IntN(3) == 0})["id"])
					continue
				}
				id := jobs[max(0, len(jobs)-1-r.IntN(3))]
				var status domain.Status
				if err := e.db.QueryRow("SELECT status FROM work_orders WHERE id = $1", id).Scan(&status); err != nil {
					t.Fatal(err)
				}
				path, body, method := "", M{"reason": "x"}, "POST"
				n := r.IntN(24)
				if status == domain.WaitingProduction && n < 10 { // rare otherwise
					n = 20 + n%2
				}
				switch {
				case n < 12:
					steps := domain.Steps(status)
					if len(steps) == 0 {
						continue
					}
					next := steps[r.IntN(len(steps))].To
					if next.IsVoid() && r.IntN(4) > 0 {
						continue
					}
					path, body = "transitions", M{"to": next, "reason": "x", "machine_stopped": r.IntN(2) == 0, "breach_reason_id": reason, "unknown_cause_reason": "x"}
					if next == domain.Duplicate {
						body["duplicate_of_id"] = jobs[r.IntN(len(jobs))]
					}
				case n == 12:
					path, body = "dispatch", M{"priority": priorities[r.IntN(4)], "lead_id": techs[r.IntN(2)], "member_ids": techs[:r.IntN(3)]}
				case n == 13:
					path, body = "assignments", M{"lead_id": techs[r.IntN(2)], "member_ids": techs[:r.IntN(3)]}
				case n == 14:
					path, body = "triage", M{"priority": priorities[r.IntN(4)]}
				case n == 15:
					path, body, method = "classification", causes[r.IntN(2)], "PUT"
				case n == 16:
					path = "machine-stopped"
				case n == 17:
					path, body = "correct-stop", M{"stopped_at": time.Now().Add(-time.Duration(r.IntN(200)) * time.Minute), "reason": "x"}
				case n == 18:
					path, body = "request-help", M{"kind": []string{"help", "handover"}[r.IntN(2)], "reason": "x"}
				case n == 19:
					path = []string{"request-cancel", "decline-cancel", "close-help"}[r.IntN(3)]
				case n == 20:
					path = []string{"request-pause", "approve-pause", "decline-pause"}[r.IntN(3)]
				case n == 21:
					path = []string{"production-ready", "approve-unknown-cause"}[r.IntN(2)]
				case n == 22:
					path, body = "correct-asset", M{"asset_id": assets[r.IntN(2)], "reason": "x"}
				default:
					e.wait(id, r.IntN(90))
					if _, err := e.svc.SendSLAAlerts(t.Context()); err != nil {
						t.Fatal(err)
					}
					if again, err := e.svc.SendSLAAlerts(t.Context()); err != nil || again != 0 {
						t.Fatal("sent twice:", again, err)
					}
					e.holds("time passed")
					continue
				}
				before := trace()
				code, out := c.call(method, job(id)+"/"+path, body)
				for i := 0; code == 403 && i < len(who) && step%4 > 0; i++ { // mostly find somebody who may do it, so that jobs get far
					code, out = who[i].call(method, job(id)+"/"+path, body)
				}
				if code != 200 && (code < 400 || code >= 500 || trace() != before) {
					t.Fatalf("step %d: %s %v = %d %v", step, path, body, code, out)
				}
				if code == 200 {
					done[path]++
					late := slices.ContainsFunc(out["sla"].([]any), func(m any) bool { return m.(M)["state"] == "breached" })
					if out["status"] == "Closed" && late && out["breach_reason_id"] == nil {
						t.Fatal("closed late without a reason")
					}
				}
				e.holds(path)
			}
			t.Log(done)
		})
	}
}

// Whoever had a hand in the repair cannot approve it, whichever step the job was taken from them.
func TestNobodyApprovesTheirOwnRepair(t *testing.T) {
	e := setup(t)
	p := e.people()
	p.deputies()
	p.prod.want(201, "", "POST", "/api/v1/actings", M{"deputy_id": e.userID("M2002"), "starts_at": time.Now().Add(-time.Minute), "ends_at": time.Now().Add(time.Hour)})
	steps := []string{"Acknowledged", "OnSite", "Diagnosing", "Repairing", "Testing"}
	for handover := 1; handover < len(steps); handover++ {
		id := p.operator.opened(M{"machine_condition": "stopped"})["id"]
		c := p.tech
		for i, s := range steps {
			if c.to(id, s); i == handover {
				p.boss.do(id, "assignments", M{"lead_id": e.userID("M2002")})
				c = p.tech2
			}
		}
		p.tech.refused(403, "own_repair", id, "transitions", M{"to": "Restored"})
		p.prod.to(id, "Restored")
	}
}

// Correcting the stop never moves it into the time when the machine ran well, before the report or between two failures.
func TestCorrectedStopStaysInsideTheFailure(t *testing.T) {
	e := setup(t)
	p := e.people()
	for _, condition := range []string{"stopped", "abnormal"} {
		id := p.testing(M{"machine_condition": condition, "safety_risk": true})
		e.wait(id, 60)
		p.prod.to(id, "Restored")
		e.wait(id, 60)
		p.prod.to(id, "Reopened", M{"reason": "x", "machine_stopped": true})
		e.wait(id, 30)
		for _, ago := range []int{0, 29, 31, 60, 89, 91, 120, 149, 151, 400} {
			c := p.boss
			c.call("POST", job(id)+"/correct-stop", M{"stopped_at": time.Now().Add(-time.Duration(ago) * time.Minute), "reason": "x"})
			e.holds("correct-stop of a machine reported as " + condition)
		}
	}
}
