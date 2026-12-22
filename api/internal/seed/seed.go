// Package seed fills an empty database with the fictional plant and people used in the web demo.
package seed

import (
	"context"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/service"
)

// Demo reports false, changing nothing, when the database already has users.
func Demo(ctx context.Context, store *repo.Store, svc *service.Service, password string) (bool, error) {
	if _, n, err := store.ListUsers(ctx, "", 1, 0); err != nil || n > 0 {
		return false, err
	}
	if err := store.SeedPlant(ctx, "DAP", "Demo Auto Parts Co.", "A1", "AREA-1", [][2]string{
		{"LN01", "ปั๊มขึ้นรูป"}, {"LN02", "เชื่อม"}, {"LN03", "CNC"}, {"LN04", "ฉีดพลาสติก"}, {"LN05", "ประกอบ"}}); err != nil {
		return false, err
	}
	plant, lines, err := Plant(ctx, store, "DAP")
	if err != nil {
		return false, err
	}
	first := lines[0]
	for _, u := range []struct{ code, name, role string }{
		{"E1001", "สมชาย ใจดี", "operator"}, {"M2001", "วิภา ศรีสุข", "technician"}, {"M2002", "ณัฐ พรหมมา", "technician"},
		{"M3001", "ธนา วงศ์ไทย", "supervisor"}, {"M4001", "ปราณี มั่นคง", "manager"}, {"P3001", "อนุชา เรืองศรี", "prod_supervisor"},
		{"A0001", "ผู้ดูแลระบบ", "admin"}, {"Q5001", "มานี ตรวจดี", "viewer"},
	} {
		scopes := authz.Scopes{plant}
		if u.role == "operator" { // sees one line only, to show scoping
			scopes = authz.Scopes{{PlantID: first.PlantID, AreaID: &first.AreaID, LineID: &first.ID}}
		}
		if err := svc.SeedUser(ctx, service.NewUser{EmployeeCode: u.code, Name: u.name, Roles: []string{u.role}, Scopes: scopes}, password); err != nil {
			return false, err
		}
	}
	return true, nil
}

// Plant returns the scope covering a whole plant, and its lines.
func Plant(ctx context.Context, store *repo.Store, code string) (authz.Scope, []repo.Line, error) {
	id, err := store.PlantID(ctx, code)
	if err != nil {
		return authz.Scope{}, nil, err
	}
	scope := authz.Scope{PlantID: id}
	lines, err := store.Lines(ctx, authz.Scopes{scope})
	return scope, lines, err
}
