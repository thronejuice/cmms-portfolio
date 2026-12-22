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
	if err := machines(ctx, svc, plant, lines); err != nil {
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
			scopes = authz.Scopes{{PlantID: first.PlantID, AreaID: first.AreaID, LineID: &first.ID}}
		}
		if err := svc.SeedUser(ctx, service.NewUser{EmployeeCode: u.code, Name: u.name, Roles: []string{u.role}, Scopes: scopes}, password); err != nil {
			return false, err
		}
	}
	return true, nil
}

// machines adds the demo machines. Their codes match the web demo because each line counts from one.
func machines(ctx context.Context, svc *service.Service, plant authz.Scope, lines []repo.Place) error {
	by := service.Actor{Scopes: authz.Scopes{plant}}
	for _, m := range []struct {
		line                                    int
		name, criticality, maker, model, bought string
	}{
		{0, "เครื่องปั๊ม 250T #1", "A", "Acme Press", "AP-250", "2019-03-01"},
		{0, "เครื่องปั๊ม 160T #2", "B", "Acme Press", "AP-160", "2020-06-15"},
		{1, "หุ่นยนต์เชื่อม R1", "A", "RoboWeld", "RW-6", "2021-01-10"},
		{1, "หุ่นยนต์เชื่อม R2", "A", "RoboWeld", "RW-6", "2021-01-10"},
		{2, "CNC Lathe #1", "B", "Nordic CNC", "NL-300", "2018-09-20"},
		{2, "CNC Mill #2", "B", "Nordic CNC", "NM-500", "2018-09-20"},
		{3, "เครื่องฉีดพลาสติก 350T", "A", "PlastoJet", "PJ-350", "2022-02-02"},
		{3, "Chiller หล่อเย็น", "B", "CoolTech", "CT-40", "2022-02-02"},
		{4, "สายพานลำเลียงประกอบ", "C", "ConveyX", "CX-12", "2020-11-11"},
		{4, "Air Compressor 37kW", "A", "AirPro", "AP-37", "2017-05-05"},
	} {
		if _, err := svc.CreateAsset(ctx, by, service.AssetInput{LineID: &lines[m.line].ID, Name: &m.name, Criticality: &m.criticality, Manufacturer: &m.maker, Model: &m.model, InstalledOn: &m.bought}); err != nil {
			return err
		}
	}
	return nil
}

// Plant returns the scope covering a whole plant, and its lines.
func Plant(ctx context.Context, store *repo.Store, code string) (authz.Scope, []repo.Place, error) {
	id, err := store.PlantID(ctx, code)
	if err != nil {
		return authz.Scope{}, nil, err
	}
	scope := authz.Scope{PlantID: id}
	lines, err := store.Places(ctx, repo.Lines, authz.Scopes{scope}, false)
	return scope, lines, err
}
