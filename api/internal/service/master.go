package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
)

var (
	// Hyphens separate the parts of a machine code, so a part cannot contain one.
	placeCode = regexp.MustCompile(`^[A-Z0-9]{1,8}$`)

	ErrPlaceTaken    = &Error{Status: 409, Code: "code_taken", Message: "รหัสนี้มีอยู่แล้ว"}
	ErrPlaceInUse    = &Error{Status: 409, Code: "in_use", Message: "ยังมีรายการที่ใช้งานอยู่ข้างใน ปิดรายการเหล่านั้นก่อน"}
	ErrPlaceInactive = &Error{Status: 409, Code: "inactive_parent", Message: "สถานที่นี้ปิดใช้งานอยู่"}
	ErrTermTaken     = &Error{Status: 409, Code: "name_taken", Message: "มีตัวเลือกชื่อนี้แล้ว"}
	ErrSLATimeTaken  = &Error{Status: 409, Code: "effective_from_taken", Message: "มีการตั้งค่า SLA ที่เริ่มเวลานี้แล้ว"}
	ErrSLAStarted    = &Error{Status: 409, Code: "already_effective", Message: "ลบไม่ได้ เพราะการตั้งค่านี้เริ่มใช้แล้ว"}
)

// ---- plants, areas and lines

func (s *Service) Places(ctx context.Context, by Actor, k *repo.PlaceKind, inactive bool) ([]repo.Place, error) {
	return s.store.Places(ctx, k, by.Reach(), inactive)
}

type NewPlace struct {
	PlantID *uuid.UUID `json:"plant_id"` // for an area
	AreaID  *uuid.UUID `json:"area_id"`  // for a line
	Code    string     `json:"code"`
	Name    string     `json:"name"`
}

func covers(by Actor, k *repo.PlaceKind, p repo.Place) bool {
	if k == repo.Lines {
		return by.Scopes.Covers(p.PlantID, p.AreaID, &p.ID)
	}
	return by.Scopes.Covers(p.PlantID, p.AreaID, nil)
}

// openPlace reads a place that something is about to be put in. It must be in scope and in use.
func openPlace(ctx context.Context, tx *repo.Store, by Actor, k *repo.PlaceKind, id uuid.UUID) (repo.Place, error) {
	p, err := tx.LockPlace(ctx, k, id, false)
	if err != nil {
		return p, err
	}
	if !covers(by, k, p) {
		return p, ErrNotFound
	}
	if !p.IsActive {
		return p, ErrPlaceInactive
	}
	return p, nil
}

func (s *Service) CreatePlace(ctx context.Context, by Actor, k *repo.PlaceKind, in NewPlace) (p repo.Place, err error) {
	in.Code, in.Name = strings.ToUpper(strings.TrimSpace(in.Code)), strings.TrimSpace(in.Name)
	var problems []string
	if !placeCode.MatchString(in.Code) {
		problems = append(problems, "code: ใช้ A–Z และ 0–9 ยาว 1–8 ตัว")
	}
	problems = append(problems, nameProblem(in.Name)...)
	var parent *uuid.UUID
	switch k {
	case repo.Areas:
		parent = in.PlantID
	case repo.Lines:
		parent = in.AreaID
	}
	if k.Parent != nil && parent == nil {
		problems = append(problems, k.Parent.Name+"_id: ต้องระบุ")
	}
	if len(problems) > 0 {
		return p, invalid(problems...)
	}
	id := uuid.Must(uuid.NewV7())
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		if parent != nil {
			if _, err := openPlace(ctx, tx, by, k.Parent, *parent); err != nil {
				return err
			}
		}
		if err := tx.CreatePlace(ctx, k, id, parent, in.Code, in.Name); err != nil {
			return err
		}
		if k == repo.Plants { // otherwise nobody could see the new plant, not even its creator
			if err := tx.AddPlantScope(ctx, by.User.ID, id); err != nil {
				return err
			}
		}
		if p, err = tx.LockPlace(ctx, k, id, true); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, k.Name, id.String(), "create", nil, p)
	})
	return p, explain(err)
}

type PlacePatch struct {
	Name     *string `json:"name"`
	IsActive *bool   `json:"is_active"`
}

func (s *Service) UpdatePlace(ctx context.Context, by Actor, k *repo.PlaceKind, id uuid.UUID, in PlacePatch) (p repo.Place, err error) {
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		before, err := tx.LockPlace(ctx, k, id, true)
		if err != nil {
			return err
		}
		if !covers(by, k, before) {
			return ErrNotFound
		}
		p = before
		if in.Name != nil {
			p.Name = strings.TrimSpace(*in.Name)
			if problem := nameProblem(p.Name); problem != nil {
				return invalid(problem...)
			}
		}
		if in.IsActive != nil && *in.IsActive != p.IsActive {
			if p.IsActive = *in.IsActive; !p.IsActive {
				if used, err := tx.PlaceInUse(ctx, k, id); err != nil {
					return err
				} else if used {
					return ErrPlaceInUse
				}
			} else if k.Parent != nil {
				parent := p.PlantID
				if k == repo.Lines {
					parent = *p.AreaID
				}
				if up, err := tx.LockPlace(ctx, k.Parent, parent, false); err != nil {
					return err
				} else if !up.IsActive {
					return ErrPlaceInactive
				}
			}
		}
		if err := tx.UpdatePlace(ctx, k, p); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, k.Name, id.String(), "update", before, p)
	})
	return p, explain(err)
}

// ---- machines

func (s *Service) Assets(ctx context.Context, by Actor, f repo.AssetFilter, limit, offset int) ([]repo.Asset, int64, error) {
	f.Q = strings.TrimSpace(f.Q)
	return s.store.Assets(ctx, by.Reach(), f, limit, offset)
}

func (s *Service) Asset(ctx context.Context, by Actor, id uuid.UUID) (repo.Asset, error) {
	x, err := s.store.AssetBy(ctx, by.Reach(), "id", id)
	return x, explain(err)
}

func (s *Service) AssetByQR(ctx context.Context, by Actor, value string) (repo.Asset, error) {
	x, err := s.store.AssetBy(ctx, by.Reach(), "qr_value", value)
	return x, explain(err)
}

// AssetInput creates a machine, or changes the fields that are set. An empty installed_on clears it.
type AssetInput struct {
	LineID       *uuid.UUID `json:"line_id"`
	Name         *string    `json:"name"`
	Criticality  *string    `json:"criticality"`
	Manufacturer *string    `json:"manufacturer"`
	Model        *string    `json:"model"`
	SerialNo     *string    `json:"serial_no"`
	InstalledOn  *string    `json:"installed_on"`
	IsActive     *bool      `json:"is_active"`
}

// apply copies the input onto x and returns what is wrong with the result.
func (in AssetInput) apply(x *repo.Asset) (problems []string) {
	for _, f := range []struct {
		from *string
		to   *string
		name string
	}{{in.Name, &x.Name, "name"}, {in.Criticality, &x.Criticality, "criticality"}, {in.Manufacturer, &x.Manufacturer, "manufacturer"}, {in.Model, &x.Model, "model"}, {in.SerialNo, &x.SerialNo, "serial_no"}} {
		if f.from != nil {
			*f.to = strings.TrimSpace(*f.from)
		}
		if f.name != "name" && utf8.RuneCountInString(*f.to) > 100 {
			problems = append(problems, f.name+": ยาวได้ไม่เกิน 100 ตัวอักษร")
		}
	}
	problems = append(problems, nameProblem(x.Name)...)
	if !slices.Contains([]string{"A", "B", "C"}, x.Criticality) {
		problems = append(problems, "criticality: ต้องเป็น A, B หรือ C")
	}
	if in.InstalledOn != nil {
		if x.InstalledOn = in.InstalledOn; *in.InstalledOn == "" {
			x.InstalledOn = nil
		} else if _, err := time.Parse(time.DateOnly, *in.InstalledOn); err != nil {
			problems = append(problems, "installed_on: ต้องเป็นวันที่แบบ YYYY-MM-DD")
		}
	}
	if in.IsActive != nil {
		x.IsActive = *in.IsActive
	}
	return
}

func (s *Service) CreateAsset(ctx context.Context, by Actor, in AssetInput) (x repo.Asset, err error) {
	x = repo.Asset{ID: uuid.Must(uuid.NewV7()), QRValue: rand.Text(), IsActive: true}
	in.IsActive = nil // a new machine is always in use
	problems := in.apply(&x)
	if in.LineID == nil {
		problems = append(problems, "line_id: ต้องระบุ")
	}
	if len(problems) > 0 {
		return x, invalid(problems...)
	}
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		line, err := openPlace(ctx, tx, by, repo.Lines, *in.LineID)
		if err != nil {
			return err
		}
		n, err := tx.NextAssetNumber(ctx, line.ID)
		if err != nil {
			return err
		}
		x.LineID, x.AssetCode = line.ID, fmt.Sprintf("%s-%s-%s-%04d", line.PlantCode, *line.AreaCode, line.Code, n)
		if err := tx.CreateAsset(ctx, x); err != nil {
			return err
		}
		if x, err = tx.AssetBy(ctx, by.Scopes, "id", x.ID); err != nil {
			return err
		}
		return auditAt(ctx, tx, &by, by.IP, &x.LineID, "asset", x.ID.String(), "create", nil, x)
	})
	return x, explain(err)
}

func (s *Service) UpdateAsset(ctx context.Context, by Actor, id uuid.UUID, in AssetInput) (x repo.Asset, err error) {
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		before, err := tx.LockAsset(ctx, by.Scopes, id)
		if err != nil {
			return err
		}
		x = before
		if problems := in.apply(&x); len(problems) > 0 {
			return invalid(problems...)
		}
		if in.LineID != nil {
			x.LineID = *in.LineID
		}
		if x.LineID != before.LineID || x.IsActive && !before.IsActive {
			if _, err := openPlace(ctx, tx, by, repo.Lines, x.LineID); err != nil {
				return err
			}
		}
		if err := tx.UpdateAsset(ctx, x); err != nil {
			return err
		}
		if x, err = tx.AssetBy(ctx, by.Scopes, "id", id); err != nil {
			return err
		}
		return auditAt(ctx, tx, &by, by.IP, &x.LineID, "asset", id.String(), "update", before, x)
	})
	return x, explain(err)
}

// ---- choices

var termKinds = []string{"failure_category", "root_cause", "repair_action", "sla_breach_reason"}

func (s *Service) Terms(ctx context.Context, inactive bool) ([]repo.Term, error) {
	return s.store.Terms(ctx, inactive)
}

type NewTerm struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
}

func (s *Service) CreateTerm(ctx context.Context, by Actor, in NewTerm) (repo.Term, error) {
	t := repo.Term{ID: uuid.Must(uuid.NewV7()), Kind: in.Kind, Name: strings.TrimSpace(in.Name), SortOrder: in.SortOrder, IsActive: true}
	problems := termProblems(t)
	if !slices.Contains(termKinds, t.Kind) {
		problems = append(problems, "kind: ต้องเป็น "+strings.Join(termKinds, ", "))
	}
	if len(problems) > 0 {
		return t, invalid(problems...)
	}
	err := s.store.Tx(ctx, func(tx *repo.Store) error {
		if err := tx.CreateTerm(ctx, &t); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, "taxonomy", t.ID.String(), "create", nil, t)
	})
	return t, explain(err)
}

type TermPatch struct {
	Name      *string `json:"name"`
	SortOrder *int    `json:"sort_order"`
	IsActive  *bool   `json:"is_active"`
}

// UpdateTerm renames or retires a choice. Retired ones stay on the jobs that already use them.
func (s *Service) UpdateTerm(ctx context.Context, by Actor, id uuid.UUID, in TermPatch) (t repo.Term, err error) {
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		before, err := tx.LockTerm(ctx, id)
		if err != nil {
			return err
		}
		t = before
		if in.Name != nil {
			t.Name = strings.TrimSpace(*in.Name)
		}
		if in.SortOrder != nil {
			t.SortOrder = *in.SortOrder
		}
		if in.IsActive != nil {
			t.IsActive = *in.IsActive
		}
		if problems := termProblems(t); len(problems) > 0 {
			return invalid(problems...)
		}
		if err := tx.UpdateTerm(ctx, t); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, "taxonomy", id.String(), "update", before, t)
	})
	return t, explain(err)
}

func termProblems(t repo.Term) []string {
	problems := nameProblem(t.Name)
	if t.SortOrder < 0 || t.SortOrder > 10_000 {
		problems = append(problems, "sort_order: ต้องอยู่ระหว่าง 0–10000")
	}
	return problems
}

// ---- SLA

func (s *Service) SLAVersions(ctx context.Context, by Actor) ([]repo.SLAVersion, error) {
	return s.store.SLAVersions(ctx, by.Scopes)
}

// EffectiveSLA is the table in force at a plant now. A new job keeps a copy of it, so later changes never reach that job.
func (s *Service) EffectiveSLA(ctx context.Context, by Actor, plantID uuid.UUID) (repo.SLAVersion, error) {
	if !slices.ContainsFunc(by.Scopes, func(x authz.Scope) bool { return x.PlantID == plantID }) {
		return repo.SLAVersion{}, ErrNotFound
	}
	v, err := s.store.EffectiveSLA(ctx, plantID, nil)
	return v, explain(err)
}

type NewSLA struct {
	PlantID       *uuid.UUID       `json:"plant_id"`
	EffectiveFrom *time.Time       `json:"effective_from"`
	Targets       []repo.SLATarget `json:"targets"`
}

func (s *Service) CreateSLA(ctx context.Context, by Actor, in NewSLA) (v repo.SLAVersion, err error) {
	if problems := slaProblems(in); len(problems) > 0 {
		return v, invalid(problems...)
	}
	if in.PlantID != nil && !by.Scopes.Covers(*in.PlantID, nil, nil) {
		return v, ErrNotFound
	}
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		if v, err = tx.CreateSLAVersion(ctx, uuid.Must(uuid.NewV7()), in.PlantID, in.EffectiveFrom, by.User.ID, in.Targets); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, "sla", v.ID.String(), "create", nil, v)
	})
	return v, explain(err)
}

// CancelSLA removes a version that has not started yet.
func (s *Service) CancelSLA(ctx context.Context, by Actor, id uuid.UUID) error {
	return explain(s.store.Tx(ctx, func(tx *repo.Store) error {
		v, err := tx.SLAVersion(ctx, id)
		if err != nil {
			return err
		}
		if v.PlantID != nil && !by.Scopes.Covers(*v.PlantID, nil, nil) {
			return ErrNotFound
		}
		if ok, err := tx.DeleteScheduledSLA(ctx, id); err != nil {
			return err
		} else if !ok {
			return ErrSLAStarted
		}
		return audit(ctx, tx, &by, by.IP, "sla", id.String(), "cancel", v, nil)
	}))
}

func slaProblems(in NewSLA) (problems []string) {
	const month = 30 * 24 * 60
	if in.EffectiveFrom != nil && in.EffectiveFrom.Before(time.Now()) {
		problems = append(problems, "effective_from: ต้องเป็นเวลาในอนาคต หรือเว้นว่างเพื่อเริ่มทันที")
	}
	seen := map[string]bool{}
	for _, t := range in.Targets {
		if seen[t.Priority] = true; !slices.Contains([]string{"P1", "P2", "P3", "P4"}, t.Priority) {
			return append(problems, "targets: priority ต้องเป็น P1–P4")
		}
		if t.ResponseMinutes < 1 || t.ResponseMinutes > t.ArrivalMinutes || t.ArrivalMinutes > t.RestorationMinutes || t.RestorationMinutes > month {
			problems = append(problems, t.Priority+": ต้องเป็น Response ≤ Arrival ≤ Restoration และไม่เกิน 30 วัน")
		}
		if t.WarningPercent < 1 || t.WarningPercent >= t.EscalationPercent || t.EscalationPercent > 99 {
			problems = append(problems, t.Priority+": เปอร์เซ็นต์เตือนต้องน้อยกว่าเปอร์เซ็นต์ escalate และอยู่ระหว่าง 1–99")
		}
		if t.BreachRole != "supervisor" && t.BreachRole != "manager" {
			problems = append(problems, t.Priority+": breach_role ต้องเป็น supervisor หรือ manager")
		}
	}
	if len(seen) != 4 || len(in.Targets) != 4 {
		problems = append(problems, "targets: ต้องมี P1–P4 ครบ ระดับละ 1 รายการ")
	}
	return
}

func nameProblem(name string) []string {
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
		return []string{"name: ต้องยาว 1–100 ตัวอักษร"}
	}
	return nil
}

// explain turns database refusals into errors the caller can act on.
func explain(err error) error {
	if errors.Is(err, repo.ErrNotFound) {
		return ErrNotFound
	}
	switch repo.Constraint(err) {
	case "users_employee_code_key":
		return ErrCodeTaken
	case "user_roles_role_fk":
		return invalid("roles: ไม่รู้จักบทบาทนี้")
	case "user_scopes_plant_fk", "user_scopes_area_fk", "user_scopes_line_fk", "user_scopes_check":
		return invalid("scopes: โรงงาน พื้นที่ หรือไลน์ไม่ตรงกัน")
	case "plants_code_key", "areas_plant_id_code_key", "production_lines_area_id_code_key":
		return ErrPlaceTaken
	case "work_order_requests_open_key":
		return ErrRequestExists
	case "taxonomy_terms_name_key":
		return ErrTermTaken
	case "sla_versions_plant_id_effective_from_key":
		return ErrSLATimeTaken
	}
	return err
}
