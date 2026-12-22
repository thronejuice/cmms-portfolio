// Package service holds the use cases. Every change goes through here, with its audit entry in the same transaction.
package service

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/storage"
)

// Error is a failure the caller can act on. Anything else is reported as an internal error.
type Error struct {
	Status  int
	Code    string
	Message string
	Details []string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

var (
	ErrUnauthenticated    = &Error{Status: 401, Code: "unauthenticated", Message: "กรุณาเข้าสู่ระบบ"}
	ErrBadCredentials     = &Error{Status: 401, Code: "bad_credentials", Message: "รหัสพนักงานหรือรหัสผ่านไม่ถูกต้อง"}
	ErrTooManyAttempts    = &Error{Status: 429, Code: "too_many_attempts", Message: "ใส่รหัสผ่านผิดหลายครั้ง กรุณารอ 15 นาทีแล้วลองใหม่"}
	ErrCSRF               = &Error{Status: 403, Code: "csrf_failed", Message: "คำขอไม่ถูกต้อง กรุณาโหลดหน้าใหม่"}
	ErrForbidden          = &Error{Status: 403, Code: "forbidden", Message: "คุณไม่มีสิทธิ์ทำรายการนี้"}
	ErrMustChangePassword = &Error{Status: 403, Code: "password_change_required", Message: "กรุณาเปลี่ยนรหัสผ่านก่อนใช้งาน"}
	ErrNotFound           = &Error{Status: 404, Code: "not_found", Message: "ไม่พบรายการ"}
	ErrCodeTaken          = &Error{Status: 409, Code: "employee_code_taken", Message: "รหัสพนักงานนี้มีผู้ใช้แล้ว"}
	ErrLastAdmin          = &Error{Status: 409, Code: "last_admin", Message: "ต้องมีผู้ดูแลระบบที่ใช้งานอยู่อย่างน้อย 1 คน"}
)

func invalid(details ...string) *Error {
	return &Error{Status: 422, Code: "validation_failed", Message: "ข้อมูลไม่ถูกต้อง", Details: details}
}

// Actor is the signed-in person making a request. Roles and scopes are read again on every request.
type Actor struct {
	User        repo.User
	SessionID   uuid.UUID
	CSRFToken   string
	Roles       []string
	Permissions []authz.Permission
	Scopes      authz.Scopes
	OnDuty      bool
	Actings     []Acting // roles held for somebody who is away
	IP          string
}

func (a Actor) Can(p authz.Permission) bool { return slices.Contains(a.Permissions, p) }

type Service struct {
	store      *repo.Store
	files      storage.Store
	sessionTTL time.Duration
}

func New(store *repo.Store, files storage.Store, sessionTTL time.Duration) *Service {
	return &Service{store, files, sessionTTL}
}

func (s *Service) Ready(ctx context.Context) error { return s.store.Ping(ctx) }

func (s *Service) AuditLogs(ctx context.Context, by Actor, f repo.AuditFilter, limit, offset int) ([]repo.AuditLog, int64, error) {
	return s.store.ListAudit(ctx, by.Scopes, f, limit, offset)
}

// audit records a change. by is nil when nobody is signed in, such as a failed login or a command-line task.
func audit(ctx context.Context, tx *repo.Store, by *Actor, ip, entityType, entityID, action string, before, after any) error {
	return auditAt(ctx, tx, by, ip, nil, entityType, entityID, action, before, after)
}

// auditAt ties the entry to a line, so that only people who may see the line can read it.
func auditAt(ctx context.Context, tx *repo.Store, by *Actor, ip string, line *uuid.UUID, entityType, entityID, action string, before, after any) error {
	return addAudit(ctx, tx, by, repo.AuditLog{LineID: line, EntityType: entityType, EntityID: entityID, Action: action, IP: ip}, before, after)
}

func addAudit(ctx context.Context, tx *repo.Store, by *Actor, entry repo.AuditLog, before, after any) error {
	if by != nil && by.User.ID != uuid.Nil {
		entry.ActorID = &by.User.ID
	}
	var err error
	if before != nil {
		if entry.BeforeJSON, err = json.Marshal(before); err != nil {
			return err
		}
	}
	if after != nil {
		if entry.AfterJSON, err = json.Marshal(after); err != nil {
			return err
		}
	}
	return tx.AddAudit(ctx, entry)
}
