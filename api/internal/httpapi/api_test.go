package httpapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gofiber/fiber/v2"

	"github.com/thronejuice/cmms-portfolio/api/internal/config"
	"github.com/thronejuice/cmms-portfolio/api/internal/httpapi"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/seed"
	"github.com/thronejuice/cmms-portfolio/api/internal/service"
	"github.com/thronejuice/cmms-portfolio/api/internal/storage"
	"github.com/thronejuice/cmms-portfolio/api/internal/testdb"
)

const pw = "demo-password"

type M = map[string]any

type env struct {
	t      *testing.T
	app    *fiber.App
	db     *sql.DB
	router routers.Router
	svc    *service.Service
}

// client is one browser: a cookie and a CSRF token.
type client struct {
	*env
	cookie, csrf string
}

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../openapi/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return doc
}

func setup(t *testing.T) *env {
	t.Helper()
	t.Parallel()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	url := testdb.New(t)
	store, err := repo.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	files, err := storage.NewDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(store, files, time.Hour)
	if added, err := seed.Demo(t.Context(), store, svc, pw); err != nil || !added {
		t.Fatal(added, err)
	}
	router, err := gorillamux.NewRouter(loadSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &env{t, httpapi.New(svc, config.Config{CookieSecure: true, SessionTTL: time.Hour}), db, router, svc}
}

// call sends JSON and reads JSON.
func (c *client) call(method, path string, in any) (int, M) {
	c.t.Helper()
	var payload []byte
	if in != nil {
		payload, _ = json.Marshal(in)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	status, raw := c.send(req)
	out := M{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			c.t.Errorf("%s %s: %v", method, path, err)
		}
	}
	return status, out
}

// send adds the session to the request and checks the response against the OpenAPI contract.
func (c *client) send(req *http.Request) (int, []byte) {
	c.t.Helper()
	method, path := req.Method, req.URL.Path
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	res, err := c.app.Test(req, -1)
	if err != nil {
		c.t.Error(err)
		return 0, nil
	}
	raw, _ := io.ReadAll(res.Body)
	route, params, err := c.router.FindRoute(req)
	if err != nil {
		c.t.Errorf("%s %s is not in the contract: %v", method, path, err)
		return res.StatusCode, raw
	}
	check := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 res.StatusCode, Header: res.Header, Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	if err := openapi3filter.ValidateResponse(c.t.Context(), check.SetBodyBytes(raw)); err != nil {
		c.t.Errorf("%s %s: response breaks the contract: %v", method, path, err)
	}
	for _, ck := range res.Cookies() {
		if ck.Name != "__Host-cmms_session" || !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" || ck.Domain != "" {
			c.t.Errorf("unsafe cookie: %v", ck)
		}
		c.cookie = ck.Name + "=" + ck.Value
	}
	return res.StatusCode, raw
}

func (c *client) want(status int, code, method, path string, in any) M {
	c.t.Helper()
	got, out := c.call(method, path, in)
	if got != status || (code != "" && out["code"] != code) {
		c.t.Fatalf("%s %s = %d %v, want %d %s", method, path, got, out, status, code)
	}
	return out
}

func (e *env) anon() *client { return &client{env: e} }

func (e *env) loginWith(code, password string) *client {
	e.t.Helper()
	c := e.anon()
	c.csrf = c.want(200, "", "POST", "/api/v1/auth/login", M{"employee_code": code, "password": password})["csrf_token"].(string)
	return c
}

func (e *env) login(code string) *client { e.t.Helper(); return e.loginWith(code, pw) }

func (e *env) userID(code string) (id string) {
	e.t.Helper()
	if err := e.db.QueryRow("SELECT id FROM users WHERE employee_code = $1", code).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return
}

func (e *env) count(query string, args ...any) (n int) {
	e.t.Helper()
	if err := e.db.QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return
}

func TestEveryRouteIsInTheContract(t *testing.T) {
	doc := loadSpec(t)
	app := httpapi.New(service.New(nil, nil, time.Hour), config.Config{})
	have := map[string]bool{}
	for _, r := range app.GetRoutes(true) {
		if r.Method == "HEAD" {
			continue
		}
		have[r.Method+" "+strings.NewReplacer(":id", "{id}", ":value", "{value}").Replace(r.Path)] = true
	}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			if key := method + " " + path; have[key] {
				delete(have, key)
			} else {
				t.Errorf("%s is documented but not served", key)
			}
		}
	}
	for key := range have {
		t.Errorf("%s is served but not documented", key)
	}
}

func TestSignInAndOut(t *testing.T) {
	e := setup(t)
	e.anon().want(200, "", "GET", "/healthz", nil)
	e.anon().want(200, "", "GET", "/readyz", nil)
	e.anon().want(401, "unauthenticated", "GET", "/api/v1/me", nil)

	c := e.loginWith(" e1001 ", pw)
	me := c.want(200, "", "GET", "/api/v1/me", nil)
	if me["name"] != "สมชาย ใจดี" || me["must_change_password"] != false {
		t.Fatalf("me = %v", me)
	}
	stale := *c
	c.want(204, "", "POST", "/api/v1/auth/logout", nil)
	stale.want(401, "unauthenticated", "GET", "/api/v1/me", nil)
	if n := e.count("SELECT count(*) FROM sessions WHERE token_hash = convert_to($1, 'UTF8')", strings.SplitN(stale.cookie, "=", 2)[1]); n != 0 {
		t.Error("the token itself is stored")
	}

	expired := e.login("E1001")
	if _, err := e.db.Exec("UPDATE sessions SET expires_at = now() WHERE revoked_at IS NULL"); err != nil {
		t.Fatal(err)
	}
	expired.want(401, "unauthenticated", "GET", "/api/v1/me", nil)
}

func TestChangesNeedTheCSRFTokenAndJSON(t *testing.T) {
	e := setup(t)
	c := e.login("A0001")
	path := "/api/v1/users/" + e.userID("E1001")
	for _, token := range []string{"", "guess", e.login("A0001").csrf} {
		forged := &client{e, c.cookie, token}
		forged.want(403, "csrf_failed", "PATCH", path, M{"name": "x"})
	}
	c.want(400, "bad_request", "PATCH", path, M{"nmae": "x"})
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"employee_code":"E1001","password":"`+pw+`"}`))
	req.Header.Set("Content-Type", "text/plain")
	if res, err := e.app.Test(req, -1); err != nil || res.StatusCode != 415 {
		t.Fatal(res, err)
	}
}

func TestSignInLimit(t *testing.T) {
	e := setup(t)
	try := func(code, password string) (int, M) {
		return e.anon().call("POST", "/api/v1/auth/login", M{"employee_code": code, "password": password})
	}
	// Sent together, the guesses still cannot pass the limit of five.
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[int]int{}
	for range 12 {
		wg.Go(func() {
			status, _ := try("M2001", "wrong-password")
			mu.Lock()
			got[status]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if got[401] != 5 || got[429] != 7 {
		t.Fatalf("got %v", got)
	}
	if status, _ := try("m2001", pw); status != 429 {
		t.Errorf("the right password got in while locked: %d", status)
	}
	if status, _ := try("M2002", pw); status != 200 {
		t.Errorf("someone else was locked out: %d", status)
	}
	if _, err := e.db.Exec("UPDATE login_attempts SET at = at - interval '16 minutes'"); err != nil {
		t.Fatal(err)
	}
	if status, _ := try("M2001", pw); status != 200 {
		t.Errorf("still locked after the window: %d", status)
	}

	// A success starts the count again. An unknown account answers like a known one.
	for range 4 {
		try("E1001", "wrong-password")
	}
	try("E1001", pw)
	if status, out := try("E1001", "wrong-password"); status != 401 || out["code"] != "bad_credentials" {
		t.Error(status, out)
	}
	if status, out := try("X9999", "wrong-password"); status != 401 || out["code"] != "bad_credentials" {
		t.Error(status, out)
	}
	if n := e.count("SELECT count(*) FROM audit_logs WHERE action = 'login_failed'"); n != 11 {
		t.Errorf("%d failures in the audit log", n)
	}
}

func TestPermissionsByRole(t *testing.T) {
	e := setup(t)
	nobody := "00000000-0000-0000-0000-000000000000"
	all := []string{"operator", "technician", "supervisor", "manager", "prod_supervisor", "admin", "viewer"}
	routes := []struct {
		method, path string
		in           any
		allowed      []string
	}{
		{"GET", "/api/v1/me", nil, all},
		{"GET", "/api/v1/plants", nil, all},
		{"POST", "/api/v1/plants", M{}, []string{"admin"}},
		{"PATCH", "/api/v1/plants/" + nobody, M{}, []string{"admin"}},
		{"GET", "/api/v1/areas", nil, all},
		{"POST", "/api/v1/areas", M{}, []string{"admin"}},
		{"PATCH", "/api/v1/areas/" + nobody, M{}, []string{"admin"}},
		{"GET", "/api/v1/lines", nil, all},
		{"POST", "/api/v1/lines", M{}, []string{"admin"}},
		{"PATCH", "/api/v1/lines/" + nobody, M{}, []string{"admin"}},
		{"GET", "/api/v1/assets", nil, all},
		{"GET", "/api/v1/assets/" + nobody, nil, all},
		{"GET", "/api/v1/assets/by-qr/x", nil, all},
		{"POST", "/api/v1/assets", M{}, []string{"admin"}},
		{"PATCH", "/api/v1/assets/" + nobody, M{}, []string{"admin"}},
		{"GET", "/api/v1/taxonomy", nil, all},
		{"POST", "/api/v1/taxonomy", M{}, []string{"admin"}},
		{"PATCH", "/api/v1/taxonomy/" + nobody, M{}, []string{"admin"}},
		{"GET", "/api/v1/sla/versions", nil, []string{"admin", "manager", "supervisor"}},
		{"GET", "/api/v1/sla/effective?plant_id=" + nobody, nil, []string{"admin", "manager", "supervisor"}},
		{"POST", "/api/v1/sla/versions", M{}, []string{"admin"}},
		{"DELETE", "/api/v1/sla/versions/" + nobody, nil, []string{"admin"}},
		{"POST", "/api/v1/breakdowns", M{}, []string{"operator", "technician", "supervisor", "manager", "prod_supervisor", "admin"}},
		{"GET", "/api/v1/work-orders", nil, all},
		{"GET", "/api/v1/work-orders/" + nobody, nil, all},
		// Who may change a job depends on the job: see the tests of each step.
		{"POST", "/api/v1/work-orders/" + nobody + "/triage", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/transitions", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/request-cancel", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/decline-cancel", M{}, all},
		{"GET", "/api/v1/work-orders/" + nobody + "/technicians", nil, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/assignments", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/dispatch", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/request-help", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/close-help", nil, all},
		{"PUT", "/api/v1/work-orders/" + nobody + "/classification", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/work-logs", M{}, all},
		{"PUT", "/api/v1/work-orders/" + nobody + "/parts", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/comments", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/machine-stopped", nil, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/correct-stop", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/correct-asset", M{}, all},
		{"PUT", "/api/v1/work-orders/" + nobody + "/parts-eta", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/production-ready", nil, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/request-pause", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/approve-pause", nil, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/decline-pause", M{}, all},
		{"POST", "/api/v1/work-orders/" + nobody + "/approve-unknown-cause", M{}, all},
		{"GET", "/api/v1/technicians", nil, []string{"supervisor", "manager", "prod_supervisor", "admin", "viewer"}},
		{"GET", "/api/v1/actings", nil, all},
		{"GET", "/api/v1/actings/deputies", nil, []string{"supervisor", "manager", "prod_supervisor", "admin"}},
		{"POST", "/api/v1/actings", M{}, []string{"supervisor", "manager", "prod_supervisor", "admin"}},
		{"POST", "/api/v1/actings/" + nobody + "/cancel", nil, []string{"supervisor", "manager", "prod_supervisor", "admin"}},
		{"POST", "/api/v1/work-orders/" + nobody + "/attachments", nil, all},
		{"GET", "/api/v1/attachments/" + nobody, nil, all},
		{"GET", "/api/v1/notifications", nil, all},
		{"POST", "/api/v1/notifications/read", M{}, all},
		{"PUT", "/api/v1/me/duty", M{}, []string{"technician"}},
		{"GET", "/api/v1/dashboard", nil, all},
		{"GET", "/api/v1/reports/kpis?from=2026-01-01&to=2026-01-31", nil, []string{"supervisor", "manager", "prod_supervisor", "admin", "viewer"}},
		{"GET", "/api/v1/reports/export?format=none&from=2026-01-01&to=2026-01-31", nil, []string{"supervisor", "manager", "prod_supervisor", "admin", "viewer"}},
		{"GET", "/api/v1/audit-logs", nil, []string{"admin", "manager", "viewer"}},
		{"GET", "/api/v1/users", nil, []string{"admin"}},
		{"POST", "/api/v1/users", M{}, []string{"admin"}},
		{"PATCH", "/api/v1/users/" + nobody, M{}, []string{"admin"}},
		{"POST", "/api/v1/users/" + nobody + "/reset-password", nil, []string{"admin"}},
	}
	codes := map[string]string{"operator": "E1001", "technician": "M2001", "supervisor": "M3001", "manager": "M4001", "prod_supervisor": "P3001", "admin": "A0001", "viewer": "Q5001"}
	covered := map[string]bool{}
	for _, r := range routes {
		path, _, _ := strings.Cut(r.path, "?")
		covered[r.method+" "+strings.NewReplacer(nobody, ":id", "by-qr/x", "by-qr/:value").Replace(path)] = true
	}
	for _, r := range e.app.GetRoutes(true) {
		if key := r.Method + " " + r.Path; strings.HasPrefix(r.Path, "/api/") && !strings.Contains(r.Path, "/auth/") && r.Method != "HEAD" && !covered[key] {
			t.Errorf("no permission test for %s", key)
		}
	}
	for _, r := range routes {
		e.anon().want(401, "unauthenticated", r.method, r.path, r.in)
	}
	for _, role := range all {
		c := e.login(codes[role])
		for _, r := range routes {
			status, _ := c.call(r.method, r.path, r.in)
			if allowed := slices.Contains(r.allowed, role); allowed == (status == 403) {
				t.Errorf("%s %s as %s = %d", r.method, r.path, role, status)
			}
		}
	}
}

func TestLinesStayInScope(t *testing.T) {
	e := setup(t)
	codes := func(c *client) (out []string) {
		for _, l := range c.want(200, "", "GET", "/api/v1/lines", nil)["items"].([]any) {
			out = append(out, l.(M)["plant_code"].(string)+"/"+l.(M)["code"].(string))
		}
		return
	}
	if _, err := e.db.Exec(`WITH p AS (INSERT INTO plants (code, name) VALUES ('P2', 'Second') RETURNING id), a AS (INSERT INTO areas (plant_id, code, name) SELECT id, 'A1', 'x' FROM p RETURNING id)
		INSERT INTO production_lines (area_id, code, name) SELECT id, 'LN01', 'x' FROM a`); err != nil {
		t.Fatal(err)
	}
	operator, admin := e.login("E1001"), e.login("A0001")
	if got := codes(operator); !slices.Equal(got, []string{"DAP/LN01"}) {
		t.Errorf("operator sees %v", got)
	}
	if got := codes(admin); len(got) != 5 || slices.Contains(got, "P2/LN01") {
		t.Errorf("admin sees %v", got)
	}

	// Changing scopes takes effect on the open session. No scope means nothing at all.
	line := admin.want(200, "", "GET", "/api/v1/lines", nil)["items"].([]any)[2].(M)
	path := "/api/v1/users/" + e.userID("E1001")
	admin.want(200, "", "PATCH", path, M{"scopes": []M{{"plant_id": line["plant_id"], "area_id": line["area_id"], "line_id": line["id"]}}})
	if got := codes(operator); !slices.Equal(got, []string{"DAP/LN03"}) {
		t.Errorf("operator sees %v", got)
	}
	admin.want(200, "", "PATCH", path, M{"scopes": []M{{"plant_id": line["plant_id"], "area_id": line["area_id"]}}})
	if got := codes(operator); len(got) != 5 {
		t.Errorf("area scope sees %v", got)
	}
	admin.want(200, "", "PATCH", path, M{"scopes": []M{}})
	if got := codes(operator); len(got) != 0 {
		t.Errorf("no scope sees %v", got)
	}
	var otherPlant string
	if err := e.db.QueryRow("SELECT id FROM plants WHERE code = 'P2'").Scan(&otherPlant); err != nil {
		t.Fatal(err)
	}
	admin.want(422, "validation_failed", "PATCH", path, M{"scopes": []M{{"plant_id": otherPlant, "area_id": line["area_id"]}}})
	admin.want(422, "validation_failed", "PATCH", path, M{"scopes": []M{{"plant_id": line["plant_id"], "line_id": line["id"]}}})
}

func TestNewUserMustReplaceTheTemporaryPassword(t *testing.T) {
	e := setup(t)
	admin := e.login("A0001")
	in := M{"employee_code": "m2003", "name": "กิตติ ทดสอบ", "email": "", "roles": []string{"admin"}}
	made := admin.want(201, "", "POST", "/api/v1/users", in)
	temp := made["temporary_password"].(string)
	admin.want(409, "employee_code_taken", "POST", "/api/v1/users", in)
	admin.want(422, "validation_failed", "POST", "/api/v1/users", M{"employee_code": "M2004", "name": "ก", "roles": []string{"boss"}})
	if out := admin.want(422, "validation_failed", "POST", "/api/v1/users", M{"employee_code": "x!", "name": " ", "email": "nope", "roles": []string{}}); len(out["details"].([]any)) != 4 {
		t.Error(out)
	}

	c, other := e.loginWith("M2003", temp), e.loginWith("M2003", temp)
	c.want(403, "password_change_required", "GET", "/api/v1/users", nil)
	change := func(status int, from, to string) {
		t.Helper()
		c.want(status, "", "POST", "/api/v1/auth/change-password", M{"current_password": from, "new_password": to})
	}
	change(422, temp, "short")
	change(422, temp, temp)
	change(422, "wrong-password", "a-new-password")
	change(204, temp, "a-new-password")
	c.want(200, "", "GET", "/api/v1/users", nil)
	other.want(401, "unauthenticated", "GET", "/api/v1/me", nil)
	e.anon().want(401, "bad_credentials", "POST", "/api/v1/auth/login", M{"employee_code": "M2003", "password": temp})
	e.loginWith("M2003", "a-new-password")
}

func TestAccessEndsAtOnce(t *testing.T) {
	e := setup(t)
	admin, tech, manager := e.login("A0001"), e.login("M2001"), e.login("M4001")
	admin.want(200, "", "PATCH", "/api/v1/users/"+e.userID("M2001"), M{"status": "inactive"})
	tech.want(401, "unauthenticated", "GET", "/api/v1/me", nil)
	e.anon().want(401, "bad_credentials", "POST", "/api/v1/auth/login", M{"employee_code": "M2001", "password": pw})
	admin.want(200, "", "PATCH", "/api/v1/users/"+e.userID("M2001"), M{"status": "active"})
	tech.want(401, "unauthenticated", "GET", "/api/v1/me", nil) // an old session does not come back

	manager.want(200, "", "GET", "/api/v1/audit-logs", nil)
	admin.want(200, "", "PATCH", "/api/v1/users/"+e.userID("M4001"), M{"roles": []string{"technician"}})
	manager.want(403, "forbidden", "GET", "/api/v1/audit-logs", nil)

	temp := admin.want(200, "", "POST", "/api/v1/users/"+e.userID("M4001")+"/reset-password", nil)["temporary_password"].(string)
	manager.want(401, "unauthenticated", "GET", "/api/v1/me", nil)
	if me := e.loginWith("M4001", temp).want(200, "", "GET", "/api/v1/me", nil); me["must_change_password"] != true {
		t.Error(me)
	}
	admin.want(404, "not_found", "PATCH", "/api/v1/users/nope", M{})
}

func TestAnAdministratorAlwaysRemains(t *testing.T) {
	e := setup(t)
	first := e.login("A0001")
	first.want(409, "last_admin", "PATCH", "/api/v1/users/"+e.userID("A0001"), M{"status": "inactive"})
	first.want(409, "last_admin", "PATCH", "/api/v1/users/"+e.userID("A0001"), M{"roles": []string{"viewer"}})
	first.want(200, "", "GET", "/api/v1/users", nil) // refused changes left nothing behind

	first.want(200, "", "PATCH", "/api/v1/users/"+e.userID("M4001"), M{"roles": []string{"admin"}})
	second := e.login("M4001")
	a, b := e.userID("A0001"), e.userID("M4001")
	var wg sync.WaitGroup
	wg.Go(func() { first.call("PATCH", "/api/v1/users/"+b, M{"status": "inactive"}) })
	wg.Go(func() { second.call("PATCH", "/api/v1/users/"+a, M{"status": "inactive"}) })
	wg.Wait()
	if n := e.count("SELECT count(*) FROM users JOIN user_roles ON user_id = id WHERE role_code = 'admin' AND status = 'active'"); n != 1 {
		t.Errorf("%d administrators left", n)
	}
}

func TestUserListAndAudit(t *testing.T) {
	e := setup(t)
	admin := e.login("A0001")
	if out := admin.want(200, "", "GET", "/api/v1/users?page=2&page_size=3", nil); out["total"] != 8.0 || len(out["items"].([]any)) != 3 {
		t.Error(out)
	}
	// % and _ are ordinary characters in a search.
	if out := admin.want(200, "", "GET", "/api/v1/users?q=%25", nil); out["total"] != 0.0 {
		t.Error(out)
	}
	if out := admin.want(200, "", "GET", "/api/v1/users?q=m200", nil); out["total"] != 2.0 {
		t.Error(out)
	}
	admin.want(400, "bad_request", "GET", "/api/v1/users?page_size=101", nil)

	id := e.userID("E1001")
	admin.want(200, "", "PATCH", "/api/v1/users/"+id, M{"name": "ชื่อใหม่"})
	logs := admin.want(200, "", "GET", "/api/v1/audit-logs?entity_type=user&entity_id="+id, nil)["items"].([]any)
	entry := logs[0].(M)
	if entry["action"] != "update" || entry["actor_name"] != "ผู้ดูแลระบบ" || entry["before"].(M)["name"] != "สมชาย ใจดี" || entry["after"].(M)["name"] != "ชื่อใหม่" {
		t.Errorf("entry = %v", entry)
	}
	if out := admin.want(200, "", "GET", "/api/v1/audit-logs?to=2020-01-01T00:00:00Z", nil); out["total"] != 0.0 {
		t.Error(out)
	}
	admin.want(400, "bad_request", "GET", "/api/v1/audit-logs?from=yesterday", nil)
	if n := e.count("SELECT count(*) FROM audit_logs WHERE before_json::text || after_json::text ILIKE '%argon2%'"); n != 0 {
		t.Error("a password hash reached the audit log")
	}
	for _, q := range []string{"UPDATE audit_logs SET action = 'x'", "DELETE FROM audit_logs"} {
		if _, err := e.db.Exec(q); err == nil {
			t.Errorf("%s was allowed", q)
		}
	}
}

func jsonBody(v any) io.Reader { raw, _ := json.Marshal(v); return bytes.NewReader(raw) }

func parse(t *testing.T, raw []byte) M {
	t.Helper()
	out := M{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Errorf("not JSON: %.80q", raw)
	}
	return out
}
