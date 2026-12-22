package service

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
	"github.com/thronejuice/cmms-portfolio/api/internal/export"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
)

const (
	maxReportDays = 366
	maxReportJobs = 20_000
	watchedJobs   = 7
)

var ErrReportSize = &Error{Status: 422, Code: "report_too_large", Message: "ข้อมูลเยอะเกินไป เลือกช่วงวันให้สั้นลงหรือเลือกไลน์"}

// KPI sums up the breakdowns reported in one period. A value nobody can know yet is null.
type KPI struct {
	Breakdowns         int      `json:"breakdowns"`
	Machines           int      `json:"machines"`
	DowntimeMinutes    float64  `json:"downtime_minutes"`
	MTTRMinutes        *float64 `json:"mttr_minutes"`
	MTBFHours          *float64 `json:"mtbf_hours"`
	ResponsePercent    *float64 `json:"response_percent"`
	ArrivalPercent     *float64 `json:"arrival_percent"`
	RestorationPercent *float64 `json:"restoration_percent"`
	BreachedJobs       int      `json:"breached_jobs"`
	AvgResponse        *float64 `json:"avg_response_minutes"`
	AvgRestoration     *float64 `json:"avg_restoration_minutes"`
	RepeatPercent      *float64 `json:"repeat_machine_percent"`
}

type ReportDay struct {
	Date            string  `json:"date"`
	Breakdowns      int     `json:"breakdowns"`
	DowntimeMinutes float64 `json:"downtime_minutes"`
}

type ReportPlace struct {
	ID              uuid.UUID `json:"id"`
	Code            string    `json:"code"`
	Name            string    `json:"name"`
	Breakdowns      int       `json:"breakdowns"`
	DowntimeMinutes float64   `json:"downtime_minutes"`
}

type ReportCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type KPIReport struct {
	From       string        `json:"from"`
	To         string        `json:"to"`
	Current    KPI           `json:"current"`
	Previous   KPI           `json:"previous"` // as many days, just before
	Daily      []ReportDay   `json:"daily"`
	ByLine     []ReportPlace `json:"by_line"`
	ByAsset    []ReportPlace `json:"by_asset"`
	ByCategory []ReportCount `json:"by_category"`
	ByCause    []ReportCount `json:"by_cause"`

	jobs     []measuredJob
	machines []repo.ReportMachine
}

type measuredJob struct {
	repo.ReportJob
	meters                []domain.Meter
	downtime, restoration float64 // minutes, up to now while a clock runs
}

// JobRisk is a job with its SLA clocks.
type JobRisk struct {
	repo.WorkOrder
	SLA []domain.Meter `json:"sla"`
}

type Machine struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type Dashboard struct {
	StoppedMachines []Machine `json:"stopped_machines"`
	OpenJobs        int       `json:"open_jobs"`
	AtRiskJobs      int       `json:"at_risk_jobs"`
	TestingJobs     int       `json:"testing_jobs"`
	RestoredJobs    int       `json:"restored_jobs"`
	Watch           []JobRisk `json:"watch"`
}

// Dashboard shows how things are at this moment on the lines the caller may see.
func (s *Service) Dashboard(ctx context.Context, by Actor) (d Dashboard, err error) {
	jobs, err := s.measured(ctx, s.store, by, repo.ReportFilter{Statuses: append(domain.ActiveStatuses(), domain.Restored)}, true)
	if err != nil {
		return
	}
	d.StoppedMachines, d.Watch = []Machine{}, []JobRisk{}
	risk := map[uuid.UUID]float64{}
	for _, j := range jobs {
		if j.StoppedSince != nil {
			if m := (Machine{j.AssetID, j.AssetName}); !slices.Contains(d.StoppedMachines, m) {
				d.StoppedMachines = append(d.StoppedMachines, m)
			}
		}
		if j.Status == domain.Restored {
			d.RestoredJobs++
			continue
		}
		d.OpenJobs++
		if j.Status == domain.Testing {
			d.TestingJobs++
		}
		atRisk := false
		for _, m := range j.meters {
			if !m.Done {
				risk[j.ID] = max(risk[j.ID], float64(m.ElapsedMinutes)/float64(m.TargetMinutes))
				atRisk = atRisk || m.State == "escalated" || m.State == "breached"
			}
		}
		if atRisk {
			d.AtRiskJobs++
		}
		d.Watch = append(d.Watch, JobRisk{j.WorkOrder, j.meters})
	}
	slices.SortStableFunc(d.Watch, func(a, b JobRisk) int {
		return cmp.Or(cmp.Compare(risk[b.ID], risk[a.ID]), cmp.Compare(a.Priority, b.Priority))
	})
	d.Watch = d.Watch[:min(len(d.Watch), watchedJobs)]
	return
}

// KPIs reports on the breakdowns that were reported on the given days, next to the same number of days before.
func (s *Service) KPIs(ctx context.Context, by Actor, f repo.ReportFilter) (KPIReport, error) {
	return s.kpis(ctx, by, f, false)
}

func (s *Service) kpis(ctx context.Context, by Actor, f repo.ReportFilter, details bool) (r KPIReport, err error) {
	from, err1 := time.Parse(time.DateOnly, f.From)
	to, err2 := time.Parse(time.DateOnly, f.To)
	days := int(to.Sub(from).Hours()/24) + 1
	switch {
	case err1 != nil || err2 != nil:
		return r, invalid("from, to: ต้องเป็นวันที่แบบ 2026-01-31")
	case days < 1 || days > maxReportDays:
		return r, invalid(fmt.Sprintf("from, to: ต้องเรียงกันและไม่เกิน %d วัน", maxReportDays))
	case f.Priority != "" && !slices.Contains([]string{"P1", "P2", "P3", "P4"}, f.Priority):
		return r, invalid("priority: ต้องเป็น P1 ถึง P4")
	}
	r.From, r.To = f.From, f.To
	before := f
	before.From, before.To = from.AddDate(0, 0, -days).Format(time.DateOnly), from.AddDate(0, 0, -1).Format(time.DateOnly)
	both := f
	both.From = before.From

	var all []measuredJob
	var machinesBefore []repo.ReportMachine
	err = s.store.Snapshot(ctx, func(st *repo.Store) (err error) {
		if all, err = s.measured(ctx, st, by, both, details); err != nil {
			return
		}
		if r.machines, err = st.ReportMachines(ctx, by.Reach(), f); err != nil {
			return
		}
		machinesBefore, err = st.ReportMachines(ctx, by.Reach(), before)
		return
	})
	if err != nil {
		return
	}
	var previous []measuredJob
	for _, j := range all {
		if j.Day < f.From {
			previous = append(previous, j)
		} else {
			r.jobs = append(r.jobs, j)
		}
	}
	r.Current, r.Previous = kpi(r.jobs, r.machines), kpi(previous, machinesBefore)
	r.breakDown(from, days)
	return
}

func (s *Service) measured(ctx context.Context, st *repo.Store, by Actor, f repo.ReportFilter, details bool) ([]measuredJob, error) {
	jobs, err := st.ReportJobs(ctx, by.Reach(), f, details, maxReportJobs+1)
	if err != nil {
		return nil, err
	}
	if len(jobs) > maxReportJobs {
		return nil, ErrReportSize
	}
	now, err := st.Now(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]measuredJob, len(jobs))
	for i, j := range jobs {
		target, err := st.SLATarget(ctx, j.SLAVersionID, j.Priority)
		if err != nil {
			return nil, err
		}
		out[i] = measuredJob{j, domain.Meters(target, j.ReportedAt, j.AcknowledgedAt, j.ArrivedAt, j.Restorations, j.Pauses, now), domain.Minutes(j.Downtimes, now), domain.Minutes(j.Restorations, now)}
	}
	return out, nil
}

func kpi(jobs []measuredJob, machines []repo.ReportMachine) (k KPI) {
	k.Breakdowns = len(jobs)
	failed, repeated := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	var handsOn, response, restoration []float64
	met, known := map[string]int{}, map[string]int{}
	for _, j := range jobs {
		failed[j.AssetID] = true
		k.DowntimeMinutes += j.downtime
		if j.RepeatOfID != nil {
			repeated[j.AssetID] = true
		}
		if j.AcknowledgedAt != nil {
			response = append(response, j.AcknowledgedAt.Sub(j.ReportedAt).Minutes())
		}
		if j.RestoredAt != nil {
			handsOn, restoration = append(handsOn, j.HandsOnMinutes), append(restoration, j.restoration)
		}
		if domain.Breached(j.meters) {
			k.BreachedJobs++
		}
		for _, m := range j.meters {
			// While a clock runs its result is open, unless it is already too late.
			if m.Done || m.State == "breached" {
				known[m.Metric]++
			}
			if m.State == "met" {
				met[m.Metric]++
			}
		}
	}
	hours := 0.0
	for _, m := range machines {
		if m.IsActive || failed[m.ID] {
			k.Machines++
			hours += m.Hours
		}
	}
	if k.Breakdowns > 0 {
		k.MTBFHours = rounded(max(0, hours-k.DowntimeMinutes/60) / float64(k.Breakdowns))
	}
	percent := func(part, whole int) *float64 {
		if whole == 0 {
			return nil
		}
		return rounded(float64(part) / float64(whole) * 100)
	}
	k.ResponsePercent, k.ArrivalPercent, k.RestorationPercent = percent(met["response"], known["response"]), percent(met["arrival"], known["arrival"]), percent(met["restoration"], known["restoration"])
	k.RepeatPercent = percent(len(repeated), k.Machines)
	k.MTTRMinutes, k.AvgResponse, k.AvgRestoration = average(handsOn), average(response), average(restoration)
	k.DowntimeMinutes = *rounded(k.DowntimeMinutes)
	return
}

func rounded(v float64) *float64 { v = math.Round(v*10) / 10; return &v }

func average(list []float64) *float64 {
	if len(list) == 0 {
		return nil
	}
	sum := 0.0
	for _, v := range list {
		sum += v
	}
	return rounded(sum / float64(len(list)))
}

// breakDown fills the charts. Days and lines without a breakdown are listed too.
func (r *KPIReport) breakDown(from time.Time, days int) {
	r.Daily, r.ByLine, r.ByAsset = make([]ReportDay, days), []ReportPlace{}, []ReportPlace{}
	day := map[string]*ReportDay{}
	for i := range r.Daily {
		r.Daily[i].Date = from.AddDate(0, 0, i).Format(time.DateOnly)
		day[r.Daily[i].Date] = &r.Daily[i]
	}
	lines, assets := map[uuid.UUID]int{}, map[uuid.UUID]int{}
	for _, m := range r.machines {
		if _, ok := lines[m.LineID]; !ok {
			lines[m.LineID] = len(r.ByLine)
			r.ByLine = append(r.ByLine, ReportPlace{ID: m.LineID, Code: m.LineCode, Name: m.LineName})
		}
		assets[m.ID] = len(r.ByAsset)
		r.ByAsset = append(r.ByAsset, ReportPlace{ID: m.ID, Code: m.Code, Name: m.Name})
	}
	categories, causes := map[string]int{}, map[string]int{}
	for _, j := range r.jobs {
		d := day[j.Day]
		d.Breakdowns++
		d.DowntimeMinutes += j.downtime
		for _, p := range []*ReportPlace{&r.ByLine[lines[j.LineID]], &r.ByAsset[assets[j.AssetID]]} {
			p.Breakdowns++
			p.DowntimeMinutes += j.downtime
		}
		if j.FailureCategory != nil {
			categories[*j.FailureCategory]++
		}
		if j.RootCause != nil {
			causes[*j.RootCause]++
		}
	}
	for i := range r.Daily {
		r.Daily[i].DowntimeMinutes = *rounded(r.Daily[i].DowntimeMinutes)
	}
	r.ByAsset = slices.DeleteFunc(r.ByAsset, func(p ReportPlace) bool { return p.Breakdowns == 0 })
	for _, list := range [][]ReportPlace{r.ByLine, r.ByAsset} {
		for i := range list {
			list[i].DowntimeMinutes = *rounded(list[i].DowntimeMinutes)
		}
	}
	slices.SortStableFunc(r.ByAsset, func(a, b ReportPlace) int {
		return cmp.Or(cmp.Compare(b.DowntimeMinutes, a.DowntimeMinutes), cmp.Compare(b.Breakdowns, a.Breakdowns))
	})
	r.ByCategory, r.ByCause = pareto(categories), pareto(causes)
}

func pareto(counts map[string]int) []ReportCount {
	list := make([]ReportCount, 0, len(counts))
	for name, n := range counts {
		list = append(list, ReportCount{name, n})
	}
	slices.SortFunc(list, func(a, b ReportCount) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name)) })
	return list
}

// ---- files

// ReportFile is the same report as a file: its KPIs, and one row for every job they were counted from.
func (s *Service) ReportFile(ctx context.Context, by Actor, f repo.ReportFilter, format string) (name string, data []byte, err error) {
	write, ok := export.Formats[format]
	if !ok {
		return "", nil, invalid("format: ต้องเป็น csv, xlsx หรือ pdf")
	}
	r, err := s.kpis(ctx, by, f, true)
	if err != nil {
		return "", nil, err
	}
	var buf bytes.Buffer
	if err := write(&buf, r.document(f)); err != nil {
		return "", nil, fmt.Errorf("export %s: %w", format, err)
	}
	return fmt.Sprintf("bm-report-%s_%s.%s", r.From, r.To, format), buf.Bytes(), nil
}

func (r KPIReport) document(f repo.ReportFilter) export.Document {
	d := export.Document{Title: "รายงาน Breakdown Maintenance", Subtitle: "แจ้งซ่อมวันที่ " + r.From + " ถึง " + r.To}
	if len(r.machines) > 0 && f.LineID != nil {
		d.Subtitle += "  ไลน์ " + r.machines[0].LineName
	}
	if len(r.machines) > 0 && f.AssetID != nil {
		d.Subtitle += "  เครื่อง " + r.machines[0].Name
	}
	if f.Priority != "" {
		d.Subtitle += "  " + f.Priority
	}
	value := func(v *float64) any {
		if v == nil {
			return nil
		}
		return *v
	}
	c, p := r.Current, r.Previous
	d.Summary = [][3]any{
		{"Breakdown (ครั้ง)", c.Breakdowns, p.Breakdowns},
		{"Downtime รวม (นาที)", c.DowntimeMinutes, p.DowntimeMinutes},
		{"MTTR เวลาซ่อมจริง (นาที)", value(c.MTTRMinutes), value(p.MTTRMinutes)},
		{"MTBF เวลาปฏิทิน (ชม.)", value(c.MTBFHours), value(p.MTBFHours)},
		{"Response SLA (%)", value(c.ResponsePercent), value(p.ResponsePercent)},
		{"Arrival SLA (%)", value(c.ArrivalPercent), value(p.ArrivalPercent)},
		{"Restoration SLA (%)", value(c.RestorationPercent), value(p.RestorationPercent)},
		{"งานที่เกิน SLA", c.BreachedJobs, p.BreachedJobs},
		{"รับทราบเฉลี่ย (นาที)", value(c.AvgResponse), value(p.AvgResponse)},
		{"กู้คืนเฉลี่ย (นาที)", value(c.AvgRestoration), value(p.AvgRestoration)},
		{"เครื่องที่เสียซ้ำใน 7 วัน (%)", value(c.RepeatPercent), value(p.RepeatPercent)},
	}
	for _, c := range reportColumns {
		d.Columns = append(d.Columns, c.Column)
	}
	for _, j := range r.jobs {
		row := make([]any, len(reportColumns))
		for i, c := range reportColumns {
			row[i] = c.value(j)
		}
		d.Rows = append(d.Rows, row)
	}
	return d
}

// reportColumns are those of the web app's own export. Only the columns with a width fit on paper.
var reportColumns = []struct {
	export.Column
	value func(measuredJob) any
}{
	{export.Column{Head: "เลขที่", Width: 28}, func(j measuredJob) any { return j.No }},
	{export.Column{Head: "ประเภท"}, func(j measuredJob) any { return j.Type }},
	{export.Column{Head: "รหัสเครื่อง"}, func(j measuredJob) any { return j.AssetCode }},
	{export.Column{Head: "เครื่อง", Width: 38}, func(j measuredJob) any { return j.AssetName }},
	{export.Column{Head: "ไลน์"}, func(j measuredJob) any { return j.LineName }},
	{export.Column{Head: "อาการ", Width: 53}, func(j measuredJob) any { return j.Symptom }},
	{export.Column{Head: "Priority", Width: 12}, func(j measuredJob) any { return j.Priority }},
	{export.Column{Head: "สถานะ", Width: 22}, func(j measuredJob) any { return j.Status.Label() }},
	{export.Column{Head: "ผู้แจ้ง"}, func(j measuredJob) any { return j.ReporterName }},
	{export.Column{Head: "ช่างหลัก"}, func(j measuredJob) any { return text(j.LeadName) }},
	{export.Column{Head: "เวลาแจ้ง", Width: 25}, func(j measuredJob) any { return j.local(&j.ReportedAt) }},
	{export.Column{Head: "เครื่องหยุด"}, func(j measuredJob) any {
		if len(j.Downtimes) == 0 {
			return nil
		}
		return j.local(&j.Downtimes[0].StartedAt)
	}},
	{export.Column{Head: "รับทราบ"}, func(j measuredJob) any { return j.local(j.AcknowledgedAt) }},
	{export.Column{Head: "ถึงหน้างาน"}, func(j measuredJob) any { return j.local(j.ArrivedAt) }},
	{export.Column{Head: "กลับมาผลิต"}, func(j measuredJob) any { return j.local(j.RestoredAt) }},
	{export.Column{Head: "ปิดงาน"}, func(j measuredJob) any { return j.local(j.ClosedAt) }},
	{export.Column{Head: "Downtime (นาที)", Width: 24}, func(j measuredJob) any { return *rounded(j.downtime) }},
	{export.Column{Head: "ซ่อมจริง (นาที)", Width: 23}, func(j measuredJob) any { return *rounded(j.HandsOnMinutes) }},
	{export.Column{Head: "Response", Width: 16}, func(j measuredJob) any { return j.verdict("response") }},
	{export.Column{Head: "Arrival", Width: 14}, func(j measuredJob) any { return j.verdict("arrival") }},
	{export.Column{Head: "Restoration", Width: 18}, func(j measuredJob) any { return j.verdict("restoration") }},
	{export.Column{Head: "ประเภทความเสีย"}, func(j measuredJob) any { return text(j.FailureCategory) }},
	{export.Column{Head: "สาเหตุราก"}, func(j measuredJob) any { return text(j.RootCause) }},
	{export.Column{Head: "วิธีซ่อม"}, func(j measuredJob) any { return text(j.RepairAction) }},
	{export.Column{Head: "สาเหตุเกิน SLA"}, func(j measuredJob) any { return text(j.BreachReason) }},
	{export.Column{Head: "เสียซ้ำจากใบ"}, func(j measuredJob) any { return text(j.RepeatOfNo) }},
}

func text(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// local shows a time on the clock of the plant.
func (j measuredJob) local(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.In(location(j.Timezone))
}

func (j measuredJob) verdict(metric string) any {
	for _, m := range j.meters {
		switch {
		case m.Metric != metric:
		case m.State == "breached":
			return "เกิน"
		case m.Done:
			return "ทัน"
		default:
			return "กำลังนับ"
		}
	}
	return nil
}
