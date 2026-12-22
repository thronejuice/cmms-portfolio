package httpapi_test

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/xuri/excelize/v2"
)

const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func init() {
	for _, t := range []string{"text/csv", "application/pdf", xlsxType} {
		openapi3filter.RegisterBodyDecoder(t, openapi3filter.FileBodyDecoder)
	}
}

// past adds a finished job. Times are minutes after the report; steps say when each status began.
type past struct {
	no, reported, status, category string
	ack, arrived, restored, closed int
	stopped                        bool
	steps                          map[int]string
}

func (e *env) past(asset string, j past) {
	e.t.Helper()
	at := func(m int) time.Time {
		t, err := time.Parse(time.RFC3339, j.reported)
		if err != nil {
			e.t.Fatal(err)
		}
		return t.Add(time.Duration(m) * time.Minute)
	}
	var id string
	if err := e.db.QueryRow(`INSERT INTO work_orders (wo_no, asset_id, symptom, priority, status, reporter_id, machine_condition, safety_risk, detected_at, reported_at, acknowledged_at, arrived_at, restored_at, closed_at, sla_version_id, failure_category_id)
		VALUES ($1, $2, '=1+1', 'P3', $3, $4, 'abnormal', false, $5, $5, $6, $7, $8, $9, (SELECT id FROM sla_versions LIMIT 1), $10) RETURNING id`,
		j.no, asset, j.status, e.userID("E1001"), at(0), at(j.ack), at(j.arrived), at(j.restored), sql.NullTime{Time: at(j.closed), Valid: j.status == "Closed"}, e.term("failure_category", j.category)).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	e.exec("INSERT INTO restoration_periods (wo_id, started_at, ended_at) VALUES ($1, $2, $3)", id, at(0), at(j.restored))
	if j.stopped {
		e.exec("INSERT INTO downtime_events (wo_id, started_at, ended_at) VALUES ($1, $2, $3)", id, at(0), at(j.restored))
	}
	for m := range j.closed + 1 {
		if s := j.steps[m]; s != "" {
			e.exec("INSERT INTO work_order_events (wo_id, at, status, actor_id) VALUES ($1, $2, $3, $4)", id, at(m), s, e.userID("M2001"))
		}
	}
}

func (e *env) history() (asset string) {
	asset = e.assetID("เครื่องปั๊ม 250T #1")
	e.past(asset, past{"BM-A", "2026-03-02T10:00:00+07:00", "Closed", "Mechanical", 10, 20, 120, 180, true,
		map[int]string{0: "Submitted", 10: "Acknowledged", 20: "Diagnosing", 40: "Repairing", 60: "WaitingParts", 90: "Repairing", 110: "Testing", 120: "Restored", 180: "Closed"}})
	// Breaks again after 3 days. Answered after 40 of 30 minutes. It kept running, so there is no downtime.
	e.past(asset, past{"BM-B", "2026-03-05T10:00:00+07:00", "Closed", "Mechanical", 40, 50, 200, 300, false,
		map[int]string{0: "Submitted", 50: "Diagnosing", 90: "Testing", 200: "Restored", 300: "Closed"}})
	e.past(asset, past{"BM-C", "2026-03-06T10:00:00+07:00", "Cancelled", "Mechanical", 1, 2, 3, 4, true, nil})
	// Just before and just after midnight at the plant. Both are 10 March in UTC.
	e.past(asset, past{"BM-D", "2026-03-10T23:30:00+07:00", "Closed", "Electrical", 5, 10, 60, 70, true,
		map[int]string{0: "Submitted", 10: "Repairing", 40: "Testing", 60: "Restored", 70: "Closed"}})
	e.past(asset, past{"BM-E", "2026-03-11T00:30:00+07:00", "Closed", "Electrical", 5, 10, 60, 70, true, nil})
	return
}

func TestKPIs(t *testing.T) {
	e := setup(t)
	asset := e.history()
	boss := e.login("M3001")
	r := boss.want(200, "", "GET", "/api/v1/reports/kpis?from=2026-03-01&to=2026-03-10&asset_id="+asset, nil)
	want := M{
		"breakdowns": 3.0, "machines": 1.0, "downtime_minutes": 180.0, // 120 + 0 + 60
		"mttr_minutes":     43.3, // (20+20+20) + 40 + 30, over 3
		"mtbf_hours":       79.0, // (10 days − 3 h) / 3
		"response_percent": 66.7, "arrival_percent": 100.0, "restoration_percent": 100.0, "breached_jobs": 1.0,
		"avg_response_minutes": 18.3, "avg_restoration_minutes": 126.7, "repeat_machine_percent": 100.0,
	}
	for k, v := range r["current"].(M) {
		if v != want[k] {
			t.Errorf("%s = %v, want %v", k, v, want[k])
		}
	}
	before := r["previous"].(M)
	if before["breakdowns"] != 0.0 || before["mtbf_hours"] != nil || before["response_percent"] != nil {
		t.Error(before)
	}
	daily := r["daily"].([]any)
	if d := daily[9].(M); len(daily) != 10 || d["date"] != "2026-03-10" || d["breakdowns"] != 1.0 || d["downtime_minutes"] != 60.0 {
		t.Error(daily)
	}
	if c := r["by_category"].([]any); len(c) != 2 || c[0].(M)["name"] != "Mechanical" || c[0].(M)["count"] != 2.0 {
		t.Error(c)
	}
	// 11 March next to the day before.
	r = boss.want(200, "", "GET", "/api/v1/reports/kpis?from=2026-03-11&to=2026-03-11", nil)
	if c, p := r["current"].(M), r["previous"].(M); c["breakdowns"] != 1.0 || p["breakdowns"] != 1.0 || c["machines"].(float64) < 2 || len(r["by_asset"].([]any)) != 1 || len(r["by_line"].([]any)) < 2 {
		t.Error(r)
	}
	// Today is only counted up to now.
	today := time.Now().UTC().Format(time.DateOnly)
	boss.want(200, "", "GET", "/api/v1/reports/kpis?from="+today+"&to="+today, nil)

	for _, q := range []string{"", "?from=2026-03-02&to=2026-03-01", "?from=2024-01-01&to=2026-01-01", "?from=2026-03-01&to=2026-03-02&priority=P9", "?from=x&to=y"} {
		if status, out := boss.call("GET", "/api/v1/reports/kpis"+q, nil); status != 422 {
			t.Error(q, status, out)
		}
	}
	id := ""
	if err := e.db.QueryRow("SELECT id FROM work_orders WHERE wo_no = 'BM-B'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if d := boss.want(200, "", "GET", job(id), nil); d["repeat_of_no"] != "BM-A" {
		t.Error("repeat of", d["repeat_of_no"])
	}

	// Lines out of reach are not counted.
	e.exec("DELETE FROM user_scopes WHERE user_id = $1", e.userID("M3001"))
	r = boss.want(200, "", "GET", "/api/v1/reports/kpis?from=2026-03-01&to=2026-03-10", nil)
	if c := r["current"].(M); c["breakdowns"] != 0.0 || c["machines"] != 0.0 || len(r["by_line"].([]any)) != 0 {
		t.Error(r)
	}
}

func TestReportFiles(t *testing.T) {
	e := setup(t)
	e.history()
	manager := e.login("M4001")
	get := func(format string) []byte {
		t.Helper()
		status, data := manager.send(httptest.NewRequest("GET", "/api/v1/reports/export?from=2026-03-01&to=2026-03-10&format="+format, nil))
		if status != 200 {
			t.Fatal(format, status, string(data))
		}
		return data
	}
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(get("csv"), []byte("\ufeff")))).ReadAll()
	if err != nil || len(rows) != 4 {
		t.Fatal(rows, err)
	}
	col := func(rows [][]string, row int, head string) string { return rows[row][slices.Index(rows[0], head)] }
	for head, want := range map[string]string{"เลขที่": "BM-B", "อาการ": "'=1+1", "สถานะ": "ปิดงาน", "เวลาแจ้ง": "2026-03-05 10:00", "เครื่องหยุด": "", "Downtime (นาที)": "0", "ซ่อมจริง (นาที)": "40", "Response": "เกิน", "Arrival": "ทัน", "เสียซ้ำจากใบ": "BM-A"} {
		if got := col(rows, 2, head); got != want {
			t.Errorf("%s = %q, want %q", head, got, want)
		}
	}

	x, err := excelize.OpenReader(bytes.NewReader(get("xlsx")))
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	jobs, err := x.GetRows("ใบงาน")
	if err != nil || len(jobs) != 4 || col(jobs, 2, "อาการ") != "=1+1" || col(jobs, 2, "เวลาแจ้ง") != "2026-03-05 10:00" {
		t.Error(jobs, err)
	}
	if f, _ := x.GetCellFormula("ใบงาน", "F3"); f != "" {
		t.Error("a symptom became a formula")
	}
	summary, err := x.GetRows("สรุป")
	if err != nil || !slices.Equal(summary[4], []string{"Breakdown (ครั้ง)", "3", "0"}) {
		t.Error(summary, err)
	}
	if data := get("pdf"); !strings.HasPrefix(string(data), "%PDF-") {
		t.Error("not a PDF")
	}
	manager.want(422, "validation_failed", "GET", "/api/v1/reports/export?from=2026-03-01&to=2026-03-10&format=doc", nil)
}

func TestDashboard(t *testing.T) {
	e := setup(t)
	p := e.people()
	board := func() M { return p.operator.want(200, "", "GET", "/api/v1/dashboard", nil) }
	empty := board()
	if empty["open_jobs"] != 0.0 || len(empty["watch"].([]any)) != 0 {
		t.Error(empty)
	}
	calm := p.operator.opened(nil)
	late := p.testing(nil) // stopped, P3
	e.wait(late, 200)      // of 240
	d := board()
	watch := d["watch"].([]any)
	if d["open_jobs"] != 2.0 || d["at_risk_jobs"] != 1.0 || d["testing_jobs"] != 1.0 || len(d["stopped_machines"].([]any)) != 1 || watch[0].(M)["id"] != late || watch[1].(M)["id"] != calm["id"] {
		t.Error(d)
	}
	p.prod.to(late, "Restored")
	if d = board(); d["open_jobs"] != 1.0 || d["restored_jobs"] != 1.0 || d["at_risk_jobs"] != 0.0 || len(d["stopped_machines"].([]any)) != 0 {
		t.Error(d)
	}
}
