package httpapi_test

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

func items(out M) []any { return out["items"].([]any) }

func field(out M, key string) (list []string) {
	for _, x := range items(out) {
		list = append(list, fmt.Sprint(x.(M)[key]))
	}
	return
}

func (c *client) first(path string) M {
	c.t.Helper()
	return items(c.want(200, "", "GET", path, nil))[0].(M)
}

func TestMachinesAndQR(t *testing.T) {
	e := setup(t)
	admin, operator := e.login("A0001"), e.login("E1001")

	// The operator sees line 1 only: in the list, by id and by QR.
	if got := field(operator.want(200, "", "GET", "/api/v1/assets", nil), "asset_code"); !slices.Equal(got, []string{"DAP-A1-LN01-0001", "DAP-A1-LN01-0002"}) {
		t.Errorf("operator sees %v", got)
	}
	other := admin.first("/api/v1/assets?q=ln02-0001")
	operator.want(404, "not_found", "GET", "/api/v1/assets/"+other["id"].(string), nil)
	operator.want(404, "not_found", "GET", "/api/v1/assets/by-qr/"+other["qr_value"].(string), nil)
	own := operator.first("/api/v1/assets")
	if got := operator.want(200, "", "GET", "/api/v1/assets/by-qr/"+own["qr_value"].(string), nil); got["id"] != own["id"] {
		t.Error(got)
	}

	for query, want := range map[string]float64{"": 10, "?q=cnc": 2, "?q=%25": 0, "?criticality=A": 5, "?line_id=" + own["line_id"].(string): 2, "?criticality=Z": 0} {
		if out := admin.want(200, "", "GET", "/api/v1/assets"+query, nil); out["total"] != want {
			t.Errorf("%q finds %v, want %v", query, out["total"], want)
		}
	}
	admin.want(400, "bad_request", "GET", "/api/v1/assets?line_id=x", nil)

	// Machines added at the same moment still get their own numbers.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			admin := *admin
			admin.call("POST", "/api/v1/assets", M{"line_id": own["line_id"], "name": "ใหม่", "criticality": "C"})
		})
	}
	wg.Wait()
	codes := field(admin.want(200, "", "GET", "/api/v1/assets?q=ใหม่", nil), "asset_code")
	if len(codes) != 8 || codes[0] != "DAP-A1-LN01-0003" || codes[7] != "DAP-A1-LN01-0010" {
		t.Errorf("codes = %v", codes)
	}

	// Moving keeps the printed code and QR, and takes the machine out of the operator's sight.
	path := "/api/v1/assets/" + own["id"].(string)
	moved := admin.want(200, "", "PATCH", path, M{"line_id": other["line_id"], "installed_on": ""})
	if moved["asset_code"] != own["asset_code"] || moved["qr_value"] != own["qr_value"] || moved["line_code"] != "LN02" || moved["installed_on"] != nil || moved["name"] != own["name"] {
		t.Error(moved)
	}
	operator.want(404, "not_found", "GET", path, nil)

	admin.want(200, "", "PATCH", path, M{"is_active": false})
	if out := admin.want(200, "", "GET", "/api/v1/assets?q=LN01-0001", nil); out["total"] != 0.0 {
		t.Error("a retired machine is still listed")
	}
	if out := admin.want(200, "", "GET", "/api/v1/assets?q=LN01-0001&include_inactive=true", nil); out["total"] != 1.0 {
		t.Error("a retired machine cannot be found")
	}
	if out := admin.want(422, "validation_failed", "POST", "/api/v1/assets", M{"name": " ", "criticality": "Z", "installed_on": "2026-02-30"}); len(out["details"].([]any)) != 4 {
		t.Error(out)
	}
}

func TestPlantLayout(t *testing.T) {
	e := setup(t)
	admin := e.login("A0001")
	plant := admin.want(201, "", "POST", "/api/v1/plants", M{"code": "p2", "name": "โรงงานสอง"})
	area := admin.want(201, "", "POST", "/api/v1/areas", M{"plant_id": plant["id"], "code": "B1", "name": "พื้นที่ B"})
	line := admin.want(201, "", "POST", "/api/v1/lines", M{"area_id": area["id"], "code": "LN01", "name": "ไลน์"})
	if got := field(admin.want(200, "", "GET", "/api/v1/plants", nil), "code"); !slices.Equal(got, []string{"DAP", "P2"}) {
		t.Errorf("the creator sees %v", got)
	}
	x := admin.want(201, "", "POST", "/api/v1/assets", M{"line_id": line["id"], "name": "เครื่อง", "criticality": "B"})
	if x["asset_code"] != "P2-B1-LN01-0001" {
		t.Error(x)
	}
	admin.want(409, "code_taken", "POST", "/api/v1/areas", M{"plant_id": plant["id"], "code": "B1", "name": "ซ้ำ"})
	admin.want(422, "validation_failed", "POST", "/api/v1/lines", M{"code": "LN-1", "name": "x"})

	// Closing goes from the inside out, and opening from the outside in.
	path := func(kind string, x M) string { return "/api/v1/" + kind + "/" + x["id"].(string) }
	off, on := M{"is_active": false}, M{"is_active": true}
	admin.want(409, "in_use", "PATCH", path("lines", line), off)
	admin.want(200, "", "PATCH", path("assets", x), off)
	admin.want(200, "", "PATCH", path("lines", line), off)
	admin.want(409, "inactive_parent", "PATCH", path("assets", x), on)
	admin.want(409, "inactive_parent", "POST", "/api/v1/assets", M{"line_id": line["id"], "name": "y", "criticality": "B"})
	admin.want(200, "", "PATCH", path("areas", area), off)
	admin.want(409, "inactive_parent", "PATCH", path("lines", line), on)

	// Someone limited to one line sees the area and plant around it, and an administrator of one plant cannot touch another.
	operator := e.login("E1001")
	for kind, want := range map[string]string{"plants": "DAP", "areas": "A1", "lines": "LN01"} {
		if got := field(operator.want(200, "", "GET", "/api/v1/"+kind+"?include_inactive=true", nil), "code"); !slices.Equal(got, []string{want}) {
			t.Errorf("operator sees %s %v", kind, got)
		}
	}
	dap := admin.first("/api/v1/plants")
	admin.want(200, "", "PATCH", "/api/v1/users/"+e.userID("M4001"), M{"roles": []string{"admin"}, "scopes": []M{{"plant_id": dap["id"]}}})
	local := e.login("M4001")
	local.want(404, "not_found", "PATCH", path("plants", plant), M{"name": "x"})
	local.want(404, "not_found", "POST", "/api/v1/areas", M{"plant_id": plant["id"], "code": "C1", "name": "x"})
	local.want(404, "not_found", "PATCH", path("assets", x), M{"name": "x"})
	local.want(404, "not_found", "PATCH", path("assets", local.first("/api/v1/assets")), M{"line_id": line["id"]})
}

func TestChoices(t *testing.T) {
	e := setup(t)
	admin := e.login("A0001")
	if n := len(items(admin.want(200, "", "GET", "/api/v1/taxonomy", nil))); n != 32 {
		t.Errorf("%d choices", n)
	}
	made := admin.want(201, "", "POST", "/api/v1/taxonomy", M{"kind": "root_cause", "name": "Corrosion", "sort_order": 20})
	admin.want(409, "name_taken", "POST", "/api/v1/taxonomy", M{"kind": "root_cause", "name": "corrosion"})
	admin.want(201, "", "POST", "/api/v1/taxonomy", M{"kind": "failure_category", "name": "Corrosion"})
	admin.want(422, "validation_failed", "POST", "/api/v1/taxonomy", M{"kind": "colour", "name": "x"})
	path := "/api/v1/taxonomy/" + made["id"].(string)
	if out := admin.want(200, "", "PATCH", path, M{"is_active": false}); out["name"] != "Corrosion" || out["sort_order"] != 20.0 {
		t.Error(out)
	}
	if slices.Contains(field(admin.want(200, "", "GET", "/api/v1/taxonomy", nil), "id"), made["id"].(string)) {
		t.Error("a retired choice is still offered")
	}
}

func TestSLAVersions(t *testing.T) {
	e := setup(t)
	admin := e.login("A0001")
	dap := admin.first("/api/v1/plants")["id"].(string)
	p2 := admin.want(201, "", "POST", "/api/v1/plants", M{"code": "P2", "name": "x"})["id"].(string)
	effective := func(plant string) M {
		t.Helper()
		return admin.want(200, "", "GET", "/api/v1/sla/effective?plant_id="+plant, nil)
	}
	p1 := func(v M) float64 { return v["targets"].([]any)[0].(M)["restoration_minutes"].(float64) }
	table := func(restore int) (list []M) {
		for i := range 4 {
			list = append(list, M{"priority": fmt.Sprintf("P%d", i+1), "response_minutes": 5, "arrival_minutes": 10, "restoration_minutes": restore, "warning_percent": 50, "escalation_percent": 80, "breach_role": "manager"})
		}
		return
	}
	original := effective(dap)
	if p1(original) != 60 {
		t.Fatal(original)
	}

	// A plant's own version wins there and nowhere else.
	own := admin.want(201, "", "POST", "/api/v1/sla/versions", M{"plant_id": dap, "targets": table(45)})
	if p1(effective(dap)) != 45 || p1(effective(p2)) != 60 {
		t.Error("the plant version is not applied to its plant alone")
	}
	admin.want(201, "", "POST", "/api/v1/sla/versions", M{"targets": table(90)})
	if p1(effective(dap)) != 45 || p1(effective(p2)) != 90 {
		t.Error("the shared version reached the wrong plants")
	}

	// A scheduled version waits its turn and can be cancelled, but one in force cannot.
	at := time.Now().Add(time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)
	next := admin.want(201, "", "POST", "/api/v1/sla/versions", M{"targets": table(30), "effective_from": at})
	if p1(effective(p2)) != 90 {
		t.Error("a scheduled version already applies")
	}
	admin.want(409, "effective_from_taken", "POST", "/api/v1/sla/versions", M{"targets": table(31), "effective_from": at})
	versions := items(admin.want(200, "", "GET", "/api/v1/sla/versions", nil))
	if len(versions) != 4 || versions[0].(M)["id"] != next["id"] || versions[1].(M)["effective_until"] != at || versions[0].(M)["effective_until"] != nil {
		t.Errorf("versions = %v", versions)
	}
	admin.want(204, "", "DELETE", "/api/v1/sla/versions/"+next["id"].(string), nil)
	admin.want(409, "already_effective", "DELETE", "/api/v1/sla/versions/"+own["id"].(string), nil)

	// What was agreed earlier never changes, not even by going to the database.
	for _, q := range []string{"UPDATE sla_targets SET restoration_minutes = 999", "UPDATE sla_versions SET effective_from = now()"} {
		if _, err := e.db.Exec(q); err == nil {
			t.Errorf("%s was allowed", q)
		}
	}
	var before float64
	if err := e.db.QueryRow("SELECT restoration_minutes FROM sla_targets WHERE version_id = $1 AND priority = 'P1'", original["id"]).Scan(&before); err != nil || before != 60 {
		t.Error(before, err)
	}

	bad := table(60)
	bad[0]["arrival_minutes"], bad[1]["warning_percent"], bad[2]["breach_role"] = 3, 80, "viewer"
	if out := admin.want(422, "validation_failed", "POST", "/api/v1/sla/versions", M{"targets": bad, "effective_from": "2020-01-01T00:00:00Z"}); len(out["details"].([]any)) != 4 {
		t.Error(out)
	}
	admin.want(422, "validation_failed", "POST", "/api/v1/sla/versions", M{"targets": table(60)[:3]})
	admin.want(422, "validation_failed", "POST", "/api/v1/sla/versions", M{"targets": append(table(60)[:3], table(60)[0])})

	// Someone from another plant does not see this plant's version.
	admin.want(200, "", "PATCH", "/api/v1/users/"+e.userID("M4001"), M{"scopes": []M{{"plant_id": p2}}})
	outsider := e.login("M4001")
	if slices.Contains(field(outsider.want(200, "", "GET", "/api/v1/sla/versions", nil), "id"), own["id"].(string)) {
		t.Error("another plant's version is visible")
	}
	outsider.want(404, "not_found", "GET", "/api/v1/sla/effective?plant_id="+dap, nil)
}
