package repo

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
)

// PlaceKind is a level of the plant layout. Plants hold areas, areas hold lines, lines hold machines.
type PlaceKind struct {
	Name     string
	Parent   *PlaceKind
	table    string
	parentID string // column pointing at the parent
	children string // table one level down
	childID  string // column in that table pointing back here
	query    string
	order    string
	filter   func(authz.Scopes) (string, []any)
}

var (
	Plants = &PlaceKind{Name: "plant", table: "plants", children: "areas", childID: "plant_id", filter: authz.Scopes.PlantFilter, order: "p.code",
		query: `SELECT p.id, p.code, p.name, p.is_active, p.id AS plant_id, p.code AS plant_code, NULL::uuid AS area_id, NULL::text AS area_code FROM plants p`}
	Areas = &PlaceKind{Name: "area", Parent: Plants, table: "areas", parentID: "plant_id", children: "production_lines", childID: "area_id", filter: authz.Scopes.AreaFilter, order: "p.code, a.code",
		query: `SELECT a.id, a.code, a.name, a.is_active, p.id AS plant_id, p.code AS plant_code, a.id AS area_id, a.code AS area_code FROM areas a JOIN plants p ON p.id = a.plant_id`}
	Lines = &PlaceKind{Name: "line", Parent: Areas, table: "production_lines", parentID: "area_id", children: "assets", childID: "line_id", filter: authz.Scopes.LineFilter, order: "p.code, a.code, l.code",
		query: `SELECT l.id, l.code, l.name, l.is_active, p.id AS plant_id, p.code AS plant_code, a.id AS area_id, a.code AS area_code FROM production_lines l JOIN areas a ON a.id = l.area_id JOIN plants p ON p.id = a.plant_id`}
)

func (k *PlaceKind) alias() string { return k.order[strings.LastIndex(k.order, ".")-1:][:1] }

// Place is a plant, an area or a line, with the places around it. A plant has no area.
type Place struct {
	ID        uuid.UUID  `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	IsActive  bool       `json:"is_active"`
	PlantID   uuid.UUID  `json:"plant_id"`
	PlantCode string     `json:"plant_code"`
	AreaID    *uuid.UUID `json:"area_id"`
	AreaCode  *string    `json:"area_code"`
}

func (s *Store) Places(ctx context.Context, k *PlaceKind, scopes authz.Scopes, inactive bool) (places []Place, err error) {
	where, args := k.filter(scopes)
	if !inactive {
		where += " AND " + k.alias() + ".is_active"
	}
	err = s.db.WithContext(ctx).Raw(k.query+" WHERE "+where+" ORDER BY "+k.order, args...).Scan(&places).Error
	return
}

// LockPlace reads a place. While the transaction lasts nobody can change it; forChange also keeps others
// from adding anything inside it.
func (s *Store) LockPlace(ctx context.Context, k *PlaceKind, id uuid.UUID, forChange bool) (p Place, err error) {
	lock := " FOR SHARE"
	if forChange {
		lock = " FOR UPDATE"
	}
	db := s.db.WithContext(ctx)
	if err = db.Exec("SELECT 1 FROM "+k.table+" WHERE id = ?"+lock, id).Error; err != nil {
		return
	}
	res := db.Raw(k.query+" WHERE "+k.alias()+".id = ?", id).Scan(&p)
	if res.Error == nil && res.RowsAffected == 0 {
		return p, ErrNotFound
	}
	return p, res.Error
}

func (s *Store) CreatePlace(ctx context.Context, k *PlaceKind, id uuid.UUID, parent *uuid.UUID, code, name string) error {
	if k.Parent == nil {
		return s.db.WithContext(ctx).Exec("INSERT INTO "+k.table+" (id, code, name) VALUES (?, ?, ?)", id, code, name).Error
	}
	return s.db.WithContext(ctx).Exec("INSERT INTO "+k.table+" (id, "+k.parentID+", code, name) VALUES (?, ?, ?, ?)", id, parent, code, name).Error
}

func (s *Store) UpdatePlace(ctx context.Context, k *PlaceKind, p Place) error {
	return s.db.WithContext(ctx).Exec("UPDATE "+k.table+" SET name = ?, is_active = ?, updated_at = now() WHERE id = ?", p.Name, p.IsActive, p.ID).Error
}

// PlaceInUse reports whether anything active is still inside the place.
func (s *Store) PlaceInUse(ctx context.Context, k *PlaceKind, id uuid.UUID) (used bool, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT EXISTS (SELECT 1 FROM "+k.children+" WHERE "+k.childID+" = ? AND is_active)", id).Scan(&used).Error
	return
}

func (s *Store) AddPlantScope(ctx context.Context, userID, plantID uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO user_scopes (user_id, plant_id) VALUES (?, ?) ON CONFLICT DO NOTHING", userID, plantID).Error
}

// ---- machines

type Asset struct {
	ID           uuid.UUID `json:"id"`
	AssetCode    string    `json:"asset_code"`
	QRValue      string    `json:"qr_value" gorm:"column:qr_value"`
	Name         string    `json:"name"`
	Criticality  string    `json:"criticality"`
	Manufacturer string    `json:"manufacturer"`
	Model        string    `json:"model"`
	SerialNo     string    `json:"serial_no"`
	InstalledOn  *string   `json:"installed_on"` // YYYY-MM-DD
	IsActive     bool      `json:"is_active"`
	LineID       uuid.UUID `json:"line_id"`
	LineCode     string    `json:"line_code"`
	LineName     string    `json:"line_name"`
	AreaID       uuid.UUID `json:"area_id"`
	AreaCode     string    `json:"area_code"`
	PlantID      uuid.UUID `json:"plant_id"`
	PlantCode    string    `json:"plant_code"`
	Status       string    `json:"status"` // from its open jobs
}

const (
	assetColumns = `SELECT x.id, x.asset_code, x.qr_value, x.name, x.criticality, x.manufacturer, x.model, x.serial_no, to_char(x.installed_on, 'YYYY-MM-DD') AS installed_on, x.is_active,
		l.id AS line_id, l.code AS line_code, l.name AS line_name, a.id AS area_id, a.code AS area_code, p.id AS plant_id, p.code AS plant_code,
		CASE WHEN EXISTS (SELECT 1 FROM work_orders w JOIN downtime_events d ON d.wo_id = w.id WHERE w.asset_id = x.id AND d.ended_at IS NULL) THEN 'stopped'
			WHEN EXISTS (SELECT 1 FROM work_orders w WHERE w.asset_id = x.id AND w.status IN ('OnSite', 'Diagnosing', 'Repairing', 'WaitingParts', 'WaitingProduction', 'Testing')) THEN 'maintenance'
			ELSE 'running' END AS status`
	assetTables = ` FROM assets x JOIN production_lines l ON l.id = x.line_id JOIN areas a ON a.id = l.area_id JOIN plants p ON p.id = a.plant_id`
)

type AssetFilter struct {
	Q, Criticality string
	LineID         *uuid.UUID
	Inactive       bool
}

func (s *Store) Assets(ctx context.Context, scopes authz.Scopes, f AssetFilter, limit, offset int) (assets []Asset, total int64, err error) {
	where, args := scopes.LineFilter()
	if !f.Inactive {
		where += " AND x.is_active"
	}
	if f.Q != "" {
		where, args = where+" AND strpos(lower(concat_ws(' ', x.asset_code, x.name, x.manufacturer, x.model, x.serial_no)), lower(?)) > 0", append(args, f.Q)
	}
	if f.Criticality != "" {
		where, args = where+" AND x.criticality = ?", append(args, f.Criticality)
	}
	if f.LineID != nil {
		where, args = where+" AND l.id = ?", append(args, *f.LineID)
	}
	db := s.db.WithContext(ctx)
	if err = db.Raw("SELECT count(*)"+assetTables+" WHERE "+where, args...).Scan(&total).Error; err != nil {
		return
	}
	err = db.Raw(assetColumns+assetTables+" WHERE "+where+" ORDER BY x.asset_code LIMIT ? OFFSET ?", append(args, limit, offset)...).Scan(&assets).Error
	return
}

// AssetBy finds one machine in scope by "id" or "qr_value". One out of scope is not found.
func (s *Store) AssetBy(ctx context.Context, scopes authz.Scopes, column string, value any) (x Asset, err error) {
	where, args := scopes.LineFilter()
	res := s.db.WithContext(ctx).Raw(assetColumns+assetTables+" WHERE "+where+" AND x."+column+" = ?", append(args, value)...).Scan(&x)
	if res.Error == nil && res.RowsAffected == 0 {
		return x, ErrNotFound
	}
	return x, res.Error
}

func (s *Store) LockAsset(ctx context.Context, scopes authz.Scopes, id uuid.UUID) (Asset, error) {
	if err := s.db.WithContext(ctx).Exec("SELECT 1 FROM assets WHERE id = ? FOR UPDATE", id).Error; err != nil {
		return Asset{}, err
	}
	return s.AssetBy(ctx, scopes, "id", id)
}

// NextAssetNumber counts per line. A number is given back only if the transaction fails.
func (s *Store) NextAssetNumber(ctx context.Context, lineID uuid.UUID) (n int, err error) {
	err = s.db.WithContext(ctx).Raw(`INSERT INTO asset_sequences (line_id, last_value) VALUES (?, 1)
		ON CONFLICT (line_id) DO UPDATE SET last_value = asset_sequences.last_value + 1 RETURNING last_value`, lineID).Scan(&n).Error
	return
}

func (s *Store) CreateAsset(ctx context.Context, x Asset) error {
	return s.db.WithContext(ctx).Exec(`INSERT INTO assets (id, asset_code, qr_value, name, line_id, criticality, manufacturer, model, serial_no, installed_on)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?::text::date)`, x.ID, x.AssetCode, x.QRValue, x.Name, x.LineID, x.Criticality, x.Manufacturer, x.Model, x.SerialNo, x.InstalledOn).Error
}

func (s *Store) UpdateAsset(ctx context.Context, x Asset) error {
	return s.db.WithContext(ctx).Exec(`UPDATE assets SET name = ?, line_id = ?, criticality = ?, manufacturer = ?, model = ?, serial_no = ?, installed_on = ?::text::date, is_active = ?, updated_at = now()
		WHERE id = ?`, x.Name, x.LineID, x.Criticality, x.Manufacturer, x.Model, x.SerialNo, x.InstalledOn, x.IsActive, x.ID).Error
}

// ---- choices

type Term struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	SortOrder int       `json:"sort_order"`
	IsActive  bool      `json:"is_active"`
	IsUnknown bool      `json:"is_unknown"` // the root cause that says nobody knows
}

func (Term) TableName() string { return "taxonomy_terms" }

func (s *Store) Terms(ctx context.Context, inactive bool) (terms []Term, err error) {
	db := s.db.WithContext(ctx)
	if !inactive {
		db = db.Where("is_active")
	}
	err = db.Order("kind, sort_order, name").Find(&terms).Error
	return
}

func (s *Store) LockTerm(ctx context.Context, id uuid.UUID) (t Term, err error) {
	return t, found(s.db.WithContext(ctx).Clauses(forUpdate).Take(&t, "id = ?", id).Error)
}

func (s *Store) Term(ctx context.Context, id uuid.UUID) (t Term, err error) {
	return t, found(s.db.WithContext(ctx).Take(&t, "id = ?", id).Error)
}

func (s *Store) CreateTerm(ctx context.Context, t *Term) error {
	return s.db.WithContext(ctx).Create(t).Error
}

func (s *Store) UpdateTerm(ctx context.Context, t Term) error {
	return s.db.WithContext(ctx).Exec("UPDATE taxonomy_terms SET name = ?, sort_order = ?, is_active = ?, updated_at = now() WHERE id = ?", t.Name, t.SortOrder, t.IsActive, t.ID).Error
}

// ---- SLA

type SLATarget = domain.SLATarget

// SLAVersion holds P1–P4 together. A nil plant means every plant without a version of its own.
type SLAVersion struct {
	ID             uuid.UUID   `json:"id"`
	PlantID        *uuid.UUID  `json:"plant_id"`
	EffectiveFrom  time.Time   `json:"effective_from"`
	EffectiveUntil *time.Time  `json:"effective_until"`
	CreatedByName  *string     `json:"created_by_name"`
	Targets        []SLATarget `json:"targets" gorm:"-"`
}

const slaVersions = `SELECT v.id, v.plant_id, v.effective_from, u.name AS created_by_name,
	lead(v.effective_from) OVER (PARTITION BY v.plant_id ORDER BY v.effective_from) AS effective_until
	FROM sla_versions v LEFT JOIN users u ON u.id = v.created_by`

// SLAVersions lists the shared versions and those of the plants in scope, newest first.
func (s *Store) SLAVersions(ctx context.Context, scopes authz.Scopes) (list []SLAVersion, err error) {
	where, args := scopes.PlantFilter()
	err = s.db.WithContext(ctx).Raw("SELECT * FROM ("+slaVersions+") v WHERE plant_id IS NULL OR plant_id IN (SELECT p.id FROM plants p WHERE "+where+") ORDER BY plant_id NULLS FIRST, effective_from DESC", args...).Scan(&list).Error
	for i := 0; i < len(list) && err == nil; i++ {
		err = s.loadTargets(ctx, &list[i])
	}
	return
}

// EffectiveSLA returns the version in force at a plant at the given time, or now if at is nil.
func (s *Store) EffectiveSLA(ctx context.Context, plantID uuid.UUID, at *time.Time) (v SLAVersion, err error) {
	res := s.db.WithContext(ctx).Raw("SELECT * FROM ("+slaVersions+`) v WHERE (plant_id = ? OR plant_id IS NULL) AND effective_from <= coalesce(?::timestamptz, clock_timestamp())
		ORDER BY plant_id IS NULL, effective_from DESC LIMIT 1`, plantID, at).Scan(&v)
	if res.Error != nil {
		return v, res.Error
	}
	if res.RowsAffected == 0 {
		return v, ErrNotFound
	}
	return v, s.loadTargets(ctx, &v)
}

func (s *Store) loadTargets(ctx context.Context, v *SLAVersion) error {
	return s.db.WithContext(ctx).Raw("SELECT * FROM sla_targets WHERE version_id = ? ORDER BY priority", v.ID).Scan(&v.Targets).Error
}

// SLATarget is what a version promises for one priority.
func (s *Store) SLATarget(ctx context.Context, version uuid.UUID, priority string) (SLATarget, error) {
	known, ok := s.targets.Load(version)
	if !ok {
		v, err := s.SLAVersion(ctx, version)
		if err != nil {
			return SLATarget{}, err
		}
		targets := map[string]SLATarget{}
		for _, t := range v.Targets {
			targets[t.Priority] = t
		}
		known, _ = s.targets.LoadOrStore(version, targets)
	}
	return known.(map[string]SLATarget)[priority], nil
}

// CreateSLAVersion starts at from, or at once if from is nil.
func (s *Store) CreateSLAVersion(ctx context.Context, id uuid.UUID, plantID *uuid.UUID, from *time.Time, by uuid.UUID, targets []SLATarget) (v SLAVersion, err error) {
	db := s.db.WithContext(ctx)
	if err = db.Exec("INSERT INTO sla_versions (id, plant_id, effective_from, created_by) VALUES (?, ?, coalesce(?::timestamptz, clock_timestamp()), ?)", id, plantID, from, by).Error; err != nil {
		return
	}
	for _, t := range targets {
		if err = db.Exec("INSERT INTO sla_targets VALUES (?, ?, ?, ?, ?, ?, ?, ?)", id, t.Priority, t.ResponseMinutes, t.ArrivalMinutes, t.RestorationMinutes, t.WarningPercent, t.EscalationPercent, t.BreachRole).Error; err != nil {
			return
		}
	}
	return s.SLAVersion(ctx, id)
}

func (s *Store) SLAVersion(ctx context.Context, id uuid.UUID) (v SLAVersion, err error) {
	res := s.db.WithContext(ctx).Raw("SELECT * FROM ("+slaVersions+") v WHERE id = ?", id).Scan(&v)
	if res.Error != nil {
		return v, res.Error
	}
	if res.RowsAffected == 0 {
		return v, ErrNotFound
	}
	return v, s.loadTargets(ctx, &v)
}

// DeleteScheduledSLA removes a version only while it has not started.
func (s *Store) DeleteScheduledSLA(ctx context.Context, id uuid.UUID) (bool, error) {
	res := s.db.WithContext(ctx).Exec("DELETE FROM sla_versions WHERE id = ? AND effective_from > clock_timestamp()", id)
	return res.RowsAffected == 1, res.Error
}
