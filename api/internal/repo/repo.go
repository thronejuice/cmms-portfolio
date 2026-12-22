// Package repo is the only place that talks to PostgreSQL.
package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
)

var ErrNotFound = errors.New("not found")

type User struct {
	ID                 uuid.UUID
	EmployeeCode       string
	Name               string
	Email              *string
	PasswordHash       string
	Status             string
	MustChangePassword bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type Session struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash []byte
	CSRFToken string `gorm:"column:csrf_token"`
	IP        string `gorm:"column:ip"`
	UserAgent string
	ExpiresAt time.Time
}

// AuditLog is written in the same transaction as the change it describes.
type AuditLog struct {
	ID             int64     `gorm:"->"`
	At             time.Time `gorm:"->"`
	ActorID        *uuid.UUID
	OnBehalfOfID   *uuid.UUID
	LineID         *uuid.UUID
	EntityType     string
	EntityID       string
	Action         string
	BeforeJSON     json.RawMessage `gorm:"column:before_json;type:jsonb"`
	AfterJSON      json.RawMessage `gorm:"column:after_json;type:jsonb"`
	IP             string          `gorm:"column:ip"`
	ActorName      string          `gorm:"->;-:migration"`
	OnBehalfOfName *string         `gorm:"->;-:migration"`
	EntityName     *string         `gorm:"->;-:migration"` // what people call it: a job number, a machine code, a name
}

type Store struct {
	db      *gorm.DB
	targets *sync.Map // the targets of each SLA version by priority, which never change once written
}

func Open(databaseURL string) (*Store, error) {
	db, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{Logger: logger.Discard, SkipDefaultTransaction: true})
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(20)
	pool.SetConnMaxIdleTime(5 * time.Minute)
	return &Store{db, &sync.Map{}}, nil
}

func (s *Store) Close() error {
	pool, err := s.db.DB()
	if err != nil {
		return err
	}
	return pool.Close()
}

func (s *Store) Ping(ctx context.Context) error {
	pool, err := s.db.DB()
	if err != nil {
		return err
	}
	return pool.PingContext(ctx)
}

// Tx runs fn in one transaction. Use only the Store passed to fn inside it.
func (s *Store) Tx(ctx context.Context, fn func(*Store) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return fn(&Store{tx, s.targets}) })
}

// Lock serializes transactions that use the same key until they end.
func (s *Store) Lock(ctx context.Context, key string) error {
	return s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", key).Error
}

// Constraint returns the name of the constraint that err violated, if any.
func Constraint(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.ConstraintName
	}
	return ""
}

var forUpdate = clause.Locking{Strength: "UPDATE"}

func found(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// ---- users

func (s *Store) UserByCode(ctx context.Context, code string) (u User, err error) {
	return u, found(s.db.WithContext(ctx).Take(&u, "employee_code = ?", code).Error)
}

func (s *Store) UserByID(ctx context.Context, id uuid.UUID) (u User, err error) {
	return u, found(s.db.WithContext(ctx).Take(&u, "id = ?", id).Error)
}

// LockUser reads a user and holds the row until the transaction ends.
func (s *Store) LockUser(ctx context.Context, id uuid.UUID) (u User, err error) {
	return u, found(s.db.WithContext(ctx).Clauses(forUpdate).Take(&u, "id = ?", id).Error)
}

func (s *Store) CreateUser(ctx context.Context, u *User) error {
	return s.db.WithContext(ctx).Create(u).Error
}

func (s *Store) SaveUser(ctx context.Context, u *User) error {
	return s.db.WithContext(ctx).Save(u).Error
}

func (s *Store) ListUsers(ctx context.Context, q string, limit, offset int) (users []User, total int64, err error) {
	db := s.db.WithContext(ctx).Model(&User{})
	if q != "" {
		db = db.Where("strpos(lower(employee_code || ' ' || name), lower(?)) > 0", q)
	}
	db = db.Session(&gorm.Session{})
	if err = db.Count(&total).Error; err != nil {
		return
	}
	err = db.Order("employee_code").Limit(limit).Offset(offset).Find(&users).Error
	return
}

func (s *Store) Roles(ctx context.Context, userID uuid.UUID) (roles []string, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT role_code FROM user_roles WHERE user_id = ? ORDER BY role_code", userID).Scan(&roles).Error
	return
}

func (s *Store) SetRoles(ctx context.Context, userID uuid.UUID, roles []string) error {
	db := s.db.WithContext(ctx)
	if err := db.Exec("DELETE FROM user_roles WHERE user_id = ?", userID).Error; err != nil {
		return err
	}
	for _, r := range roles {
		if err := db.Exec("INSERT INTO user_roles (user_id, role_code) VALUES (?, ?) ON CONFLICT DO NOTHING", userID, r).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Permissions(ctx context.Context, userID uuid.UUID) (perms []authz.Permission, err error) {
	err = s.db.WithContext(ctx).Raw(`SELECT DISTINCT permission_code FROM role_permissions JOIN user_roles USING (role_code)
		WHERE user_id = ? ORDER BY 1`, userID).Scan(&perms).Error
	return
}

func (s *Store) Scopes(ctx context.Context, userID uuid.UUID) (scopes authz.Scopes, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT plant_id, area_id, line_id FROM user_scopes WHERE user_id = ? ORDER BY plant_id, area_id, line_id", userID).Scan(&scopes).Error
	return
}

func (s *Store) SetScopes(ctx context.Context, userID uuid.UUID, scopes authz.Scopes) error {
	db := s.db.WithContext(ctx)
	if err := db.Exec("DELETE FROM user_scopes WHERE user_id = ?", userID).Error; err != nil {
		return err
	}
	for _, x := range scopes {
		if err := db.Exec("INSERT INTO user_scopes (user_id, plant_id, area_id, line_id) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING", userID, x.PlantID, x.AreaID, x.LineID).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CountActiveWith(ctx context.Context, p authz.Permission) (n int64, err error) {
	err = s.db.WithContext(ctx).Raw(`SELECT count(DISTINCT u.id) FROM users u JOIN user_roles ur ON ur.user_id = u.id
		JOIN role_permissions rp USING (role_code) WHERE u.status = 'active' AND rp.permission_code = ?`, p).Scan(&n).Error
	return
}

// ---- sessions and sign-in attempts

func (s *Store) CreateSession(ctx context.Context, x *Session) error {
	return s.db.WithContext(ctx).Create(x).Error
}

// LiveSession finds a session that is not revoked or expired and whose user is still active.
func (s *Store) LiveSession(ctx context.Context, tokenHash []byte) (x Session, err error) {
	return x, found(s.db.WithContext(ctx).Joins("JOIN users u ON u.id = sessions.user_id AND u.status = 'active'").
		Take(&x, "token_hash = ? AND revoked_at IS NULL AND expires_at > now()", tokenHash).Error)
}

func (s *Store) RevokeSession(ctx context.Context, id uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("UPDATE sessions SET revoked_at = now() WHERE id = ? AND revoked_at IS NULL", id).Error
}

// RevokeSessions ends all of a user's sessions except keep (uuid.Nil keeps none).
func (s *Store) RevokeSessions(ctx context.Context, userID, keep uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("UPDATE sessions SET revoked_at = now() WHERE user_id = ? AND id <> ? AND revoked_at IS NULL", userID, keep).Error
}

type Failures struct{ Pair, Code, IP int }

// RecentFailures counts failed sign-ins since the window began. A success clears the counts for that
// account, but never the count for the address, or one valid account would reset it.
func (s *Store) RecentFailures(ctx context.Context, code, ip string, window time.Duration) (f Failures, err error) {
	err = s.db.WithContext(ctx).Raw(`
		WITH recent AS (SELECT * FROM login_attempts WHERE at > now() - make_interval(secs => @secs) AND (employee_code = @code OR ip = @ip)),
		     ok AS (SELECT coalesce(max(id) FILTER (WHERE ip = @ip), 0) AS pair, coalesce(max(id), 0) AS code FROM recent WHERE succeeded AND employee_code = @code)
		SELECT count(*) FILTER (WHERE employee_code = @code AND ip = @ip AND id > ok.pair) AS pair,
		       count(*) FILTER (WHERE employee_code = @code AND id > ok.code) AS code,
		       count(*) FILTER (WHERE ip = @ip) AS ip
		FROM recent, ok WHERE NOT succeeded`,
		map[string]any{"secs": window.Seconds(), "code": code, "ip": ip}).Scan(&f).Error
	return
}

// AddAttempt records an attempt as failed. MarkSucceeded corrects it once the password is known to be right.
func (s *Store) AddAttempt(ctx context.Context, code, ip string) (id int64, err error) {
	err = s.db.WithContext(ctx).Raw("INSERT INTO login_attempts (employee_code, ip) VALUES (?, ?) RETURNING id", code, ip).Scan(&id).Error
	return
}

func (s *Store) MarkSucceeded(ctx context.Context, id int64) error {
	return s.db.WithContext(ctx).Exec("UPDATE login_attempts SET succeeded = true WHERE id = ?", id).Error
}

// ---- organization

func (s *Store) PlantID(ctx context.Context, code string) (id uuid.UUID, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT id FROM plants WHERE code = ?", code).Row().Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// SeedPlant adds a plant with one area and its lines, each given as code and name.
func (s *Store) SeedPlant(ctx context.Context, plantCode, plantName, areaCode, areaName string, lines [][2]string) error {
	return s.Tx(ctx, func(tx *Store) error {
		db := tx.db.WithContext(ctx)
		if err := db.Exec("INSERT INTO plants (code, name) VALUES (?, ?) ON CONFLICT DO NOTHING", plantCode, plantName).Error; err != nil {
			return err
		}
		if err := db.Exec("INSERT INTO areas (plant_id, code, name) SELECT id, ?, ? FROM plants WHERE code = ? ON CONFLICT DO NOTHING", areaCode, areaName, plantCode).Error; err != nil {
			return err
		}
		for _, l := range lines {
			if err := db.Exec(`INSERT INTO production_lines (area_id, code, name) SELECT a.id, ?, ? FROM areas a JOIN plants p ON p.id = a.plant_id
				WHERE p.code = ? AND a.code = ? ON CONFLICT DO NOTHING`, l[0], l[1], plantCode, areaCode).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ---- audit

func (s *Store) AddAudit(ctx context.Context, a AuditLog) error {
	return s.db.WithContext(ctx).Omit("ID", "At", "ActorName", "EntityName").Create(&a).Error
}

type AuditFilter struct {
	EntityType, EntityID string
	From, To             *time.Time // From is inclusive, To is exclusive
}

func (s *Store) ListAudit(ctx context.Context, scopes authz.Scopes, f AuditFilter, limit, offset int) (logs []AuditLog, total int64, err error) {
	db := s.db.WithContext(ctx).Table("audit_logs").Joins("LEFT JOIN production_lines l ON l.id = audit_logs.line_id LEFT JOIN areas a ON a.id = l.area_id")
	where, args := scopes.LineFilter()
	db = db.Where("(audit_logs.line_id IS NULL OR "+where+")", args...)
	if f.EntityType != "" {
		db = db.Where("entity_type = ?", f.EntityType)
	}
	if f.EntityID != "" {
		db = db.Where("entity_id = ?", f.EntityID)
	}
	if f.From != nil {
		db = db.Where("at >= ?", *f.From)
	}
	if f.To != nil {
		db = db.Where("at < ?", *f.To)
	}
	db = db.Session(&gorm.Session{})
	if err = db.Count(&total).Error; err != nil {
		return
	}
	err = db.Select(`audit_logs.*, coalesce(u.name, '') AS actor_name, b.name AS on_behalf_of_name,
		CASE entity_type WHEN 'work_order' THEN (SELECT wo_no FROM work_orders WHERE id::text = entity_id) WHEN 'asset' THEN (SELECT asset_code FROM assets WHERE id::text = entity_id)
		WHEN 'user' THEN (SELECT name FROM users WHERE id::text = entity_id) WHEN 'login' THEN entity_id END AS entity_name`).Joins("LEFT JOIN users u ON u.id = actor_id LEFT JOIN users b ON b.id = on_behalf_of_id").
		Order("audit_logs.id DESC").Limit(limit).Offset(offset).Find(&logs).Error
	return
}
