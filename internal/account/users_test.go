package account

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"api-library/internal/user"

	"firebase.google.com/go/v4/auth"
	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

type fakeLister struct {
	page     *user.Page
	gotToken string
	gotRole  string
	setUID   string
	setRoles []string
	setErr   error

	email     map[string]*user.Page // ListPlatform pages by afterID
	docs      map[string]user.Row   // Rows: documents that exist
	listCalls int
	rowCalls  [][]string
}

func (f *fakeLister) ListPlatform(_ context.Context, platform user.DevicePlatform, _ int, afterID string) (*user.Page, error) {
	if platform != user.DevicePlatformEMAIL {
		return nil, fmt.Errorf("platform %q", platform)
	}
	if p, ok := f.email[afterID]; ok {
		return p, nil
	}
	return &user.Page{Accounts: []user.Row{}}, nil
}

func (f *fakeLister) Rows(_ context.Context, ids []string) ([]user.Row, error) {
	f.rowCalls = append(f.rowCalls, ids)
	rows := make([]user.Row, len(ids))
	for i, id := range ids {
		if d, ok := f.docs[id]; ok {
			rows[i] = d
		} else {
			rows[i] = row(id)
		}
	}
	return rows, nil
}

func (f *fakeLister) List(_ context.Context, q user.ListQuery) (*user.Page, error) {
	f.listCalls++
	f.gotToken, f.gotRole = q.PageToken, q.Role
	return f.page, nil
}

func (f *fakeLister) UpdateRoles(_ context.Context, uid string, roles []string) error {
	f.setUID, f.setRoles = uid, roles
	return f.setErr
}

type authPage struct {
	users []*auth.ExportedUserRecord
	next  string
}

type fakeLookup struct {
	recs  map[string]*auth.UserRecord
	calls [][]string
	pages map[string]authPage // Users pages by token
}

func (f *fakeLookup) Users(_ context.Context, _ int, token string) ([]*auth.ExportedUserRecord, string, error) {
	p := f.pages[token]
	return p.users, p.next, nil
}

func (f *fakeLookup) Lookup(_ context.Context, uids []string) ([]*auth.UserRecord, error) {
	f.calls = append(f.calls, uids)
	var out []*auth.UserRecord
	for _, uid := range uids {
		if r, ok := f.recs[uid]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func authRec(uid string, providers ...*auth.UserInfo) *auth.UserRecord {
	return &auth.UserRecord{
		UserInfo:         &auth.UserInfo{UID: uid},
		ProviderUserInfo: providers,
		UserMetadata:     &auth.UserMetadata{CreationTimestamp: 1760000000000, LastLogInTimestamp: 1760000100000},
	}
}

func row(uid string, providers ...user.Provider) user.Row {
	if providers == nil {
		providers = []user.Provider{}
	}
	return user.Row{UID: uid, Providers: providers, Roles: []string{}}
}

func samplePage() *user.Page {
	return &user.Page{Scanned: 4, NextPageToken: "next", Accounts: []user.Row{
		row("guest"), // a Firebase guest: no document fields, no Auth link
		row("pgs"),   // a Play Games player with no users document
		row("e|a@b.c", user.Provider{ProviderID: "email", Label: "Email", PlatformUID: "a@b.c"}),
		row("admin"), // signs in to the panel with email/password: not a player link
	}}
}

func sampleLookup() *fakeLookup {
	return &fakeLookup{recs: map[string]*auth.UserRecord{
		"guest": authRec("guest"),
		"pgs":   authRec("pgs", &auth.UserInfo{ProviderID: "playgames.google.com", UID: "g1", DisplayName: " Tortoise "}),
		"admin": authRec("admin", &auth.UserInfo{ProviderID: "password", UID: "admin@x.y"}),
	}}
}

func TestUsersPageListsEveryDocument(t *testing.T) {
	lookup := sampleLookup()
	page, err := NewUsers(&fakeLister{page: samplePage()}, lookup).Page(context.Background(), user.ListQuery{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Accounts) != 4 || page.Scanned != 4 || page.NextPageToken != "next" {
		t.Fatalf("page: %+v", page)
	}
	pgs := page.Accounts[1]
	if len(pgs.Providers) != 1 || pgs.Providers[0].Label != "Play Games" || pgs.Providers[0].DisplayName != "Tortoise" ||
		pgs.CreatedAt == nil || pgs.LastSignIn == nil {
		t.Fatalf("pgs row: %+v", pgs)
	}
	if len(page.Accounts[0].Providers) != 0 || page.Accounts[0].CreatedAt == nil {
		t.Fatalf("guest row: %+v", page.Accounts[0])
	}
	// The email player has no Auth account: its document id is never looked up.
	if len(lookup.calls) != 1 || strings.Join(lookup.calls[0], ",") != "guest,pgs,admin" {
		t.Fatalf("lookups: %v", lookup.calls)
	}
}

// With a role (or a search) the registered filter runs on the normal page.
func TestUsersPageRegisteredWithRole(t *testing.T) {
	page, err := NewUsers(&fakeLister{page: samplePage()}, sampleLookup()).Page(context.Background(), user.ListQuery{Role: "player"}, true)
	if err != nil {
		t.Fatal(err)
	}
	var uids []string
	for _, r := range page.Accounts {
		uids = append(uids, r.UID)
	}
	if strings.Join(uids, ",") != "pgs,e|a@b.c" || page.Scanned != 4 || page.NextPageToken != "next" {
		t.Fatalf("registered: %v, page %+v", uids, page)
	}
}

func TestUsersPageLooksUpAuthInBatches(t *testing.T) {
	page := &user.Page{}
	for i := range 250 {
		page.Accounts = append(page.Accounts, row(fmt.Sprintf("u%03d", i)))
	}
	lookup := &fakeLookup{}
	if _, err := NewUsers(&fakeLister{page: page}, lookup).Page(context.Background(), user.ListQuery{}, false); err != nil {
		t.Fatal(err)
	}
	if len(lookup.calls) != 3 || len(lookup.calls[0]) != 100 || len(lookup.calls[2]) != 50 {
		t.Fatalf("batches: %d", len(lookup.calls))
	}
}

func usersApp(h *UsersHandler) *fiber.App {
	app := fiber.New()
	app.Get("/admin/users", h.AdminList)
	app.Put("/admin/users/:uid", h.AdminSetRoles)
	return app
}

func putRoles(t *testing.T, app *fiber.App, uid, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("PUT", "/admin/users/"+uid, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestAdminSetRoles(t *testing.T) {
	lister := &fakeLister{}
	h := NewUsersHandler(NewUsers(lister, nil))
	h.callerUID = func(fiber.Ctx) string { return "me" }
	app := usersApp(h)

	if code, _ := putRoles(t, app, "pgs", `{"roles":["developer","admin","developer"]}`); code != 200 ||
		lister.setUID != "pgs" || strings.Join(lister.setRoles, ",") != "developer,admin" {
		t.Fatalf("set: %d uid=%q roles=%v", code, lister.setUID, lister.setRoles)
	}
	if code, _ := putRoles(t, app, "pgs", `{"roles":["owner"]}`); code != 400 {
		t.Fatalf("unknown role: %d", code)
	}
	if code, out := putRoles(t, app, "me", `{"roles":["developer"]}`); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "own admin") {
		t.Fatalf("own admin removed: %d %v", code, out)
	}
	if code, _ := putRoles(t, app, "me", `{"roles":["admin","developer"]}`); code != 200 {
		t.Fatalf("own roles kept admin: %d", code)
	}
	lister.setErr = gorm.ErrRecordNotFound
	if code, _ := putRoles(t, app, "nobody", `{"roles":[]}`); code != 404 {
		t.Fatalf("unknown user: %d", code)
	}
}

func TestAdminListPassesQuery(t *testing.T) {
	lister := &fakeLister{page: samplePage()}
	app := usersApp(NewUsersHandler(NewUsers(lister, sampleLookup())))
	res, err := app.Test(httptest.NewRequest("GET", "/admin/users?pageToken=tok&role=admin&registered=true", nil))
	if err != nil {
		t.Fatal(err)
	}
	var page user.Page
	if err := json.NewDecoder(res.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || lister.gotToken != "tok" || lister.gotRole != "admin" || len(page.Accounts) != 2 {
		t.Fatalf("list: %d token=%q role=%q rows=%d", res.StatusCode, lister.gotToken, lister.gotRole, len(page.Accounts))
	}
	bad, err := app.Test(httptest.NewRequest("GET", "/admin/users?role=owner", nil))
	if err != nil {
		t.Fatal(err)
	}
	if bad.StatusCode != 400 {
		t.Fatalf("unknown role filter: %d", bad.StatusCode)
	}
}

func exported(r *auth.UserRecord) *auth.ExportedUserRecord {
	return &auth.ExportedUserRecord{UserRecord: r}
}

// The registered list without a role: email players first (a query on platform), then the linked Firebase Auth
// accounts, whose documents are read only for them.
func TestRegisteredPageEmailThenAuth(t *testing.T) {
	email := func(id string) user.Row {
		return row(id, user.Provider{ProviderID: "email", Label: "Email", PlatformUID: strings.TrimPrefix(id, "e|")})
	}
	lister := &fakeLister{
		email: map[string]*user.Page{
			"":    {Accounts: []user.Row{email("e|a"), email("e|b")}, Scanned: 2, NextPageToken: "e|b"},
			"e|b": {Accounts: []user.Row{email("e|c")}, Scanned: 1},
		},
		docs: map[string]user.Row{"pgs": {UID: "pgs", Providers: []user.Provider{}, Roles: []string{"developer"}}},
	}
	lookup := &fakeLookup{pages: map[string]authPage{
		"": {next: "t2", users: []*auth.ExportedUserRecord{
			exported(authRec("guest")),
			exported(authRec("pgs", &auth.UserInfo{ProviderID: "playgames.google.com", UID: "g1"})),
			exported(authRec("admin", &auth.UserInfo{ProviderID: "password", UID: "admin@x.y"})),
		}},
		"t2": {users: []*auth.ExportedUserRecord{exported(authRec("gc", &auth.UserInfo{ProviderID: "gc.apple.com", UID: "G:9"}))}},
	}}
	svc := NewUsers(lister, lookup)
	uids := func(p *user.Page) string {
		var ids []string
		for _, r := range p.Accounts {
			ids = append(ids, r.UID)
		}
		return strings.Join(ids, ",")
	}
	ctx := context.Background()

	p1, err := svc.Page(ctx, user.ListQuery{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if uids(p1) != "e|a,e|b" || p1.NextPageToken != "e:e|b" || len(lookup.calls)+len(lister.rowCalls) != 0 {
		t.Fatalf("page 1: %s next=%q", uids(p1), p1.NextPageToken)
	}

	// The email players run out: the same page carries on into Auth.
	p2, err := svc.Page(ctx, user.ListQuery{PageToken: p1.NextPageToken}, true)
	if err != nil {
		t.Fatal(err)
	}
	if uids(p2) != "e|c,pgs" || p2.NextPageToken != "a:t2" || p2.Scanned != 4 {
		t.Fatalf("page 2: %s next=%q scanned=%d", uids(p2), p2.NextPageToken, p2.Scanned)
	}
	if len(lister.rowCalls) != 1 || strings.Join(lister.rowCalls[0], ",") != "pgs" {
		t.Fatalf("documents read: %v", lister.rowCalls)
	}
	pgs := p2.Accounts[1]
	if len(pgs.Roles) != 1 || pgs.Roles[0] != "developer" || len(pgs.Providers) != 1 || pgs.Providers[0].Label != "Play Games" || pgs.LastSignIn == nil {
		t.Fatalf("pgs row: %+v", pgs)
	}

	p3, err := svc.Page(ctx, user.ListQuery{PageToken: p2.NextPageToken}, true)
	if err != nil {
		t.Fatal(err)
	}
	if uids(p3) != "gc" || p3.NextPageToken != "" {
		t.Fatalf("page 3: %s next=%q", uids(p3), p3.NextPageToken)
	}
	if lister.listCalls != 0 {
		t.Fatalf("the full scan ran %d times", lister.listCalls)
	}

	app := usersApp(NewUsersHandler(svc))
	res, err := app.Test(httptest.NewRequest("GET", "/admin/users?registered=true&pageToken=zz", nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 400 {
		t.Fatalf("bad token: %d", res.StatusCode)
	}
}
