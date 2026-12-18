package route

import (
	"context"
	"flag"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"api-library/internal/account"
	"api-library/internal/adssv"
	"api-library/internal/apiinfo"
	"api-library/internal/app"
	"api-library/internal/bond"
	"api-library/internal/config"
	"api-library/internal/gacha"
	"api-library/internal/gem"
	"api-library/internal/iap"
	"api-library/internal/news"
	"api-library/internal/pet"
	"api-library/internal/quest"
	"api-library/internal/redeem"
	"api-library/internal/save"
	"api-library/internal/user"

	"cloud.google.com/go/firestore"
	"github.com/gofiber/fiber/v3"
)

// docs/API.md is generated from the real route registration, so it cannot drift: this test fails when the file is
// stale. Regenerate with `make api-doc` (go test ./internal/route -run TestAPIDoc -update-api-doc).
var updateAPIDoc = flag.Bool("update-api-doc", false, "rewrite docs/API.md from the registered routes")

const apiDocPath = "../../docs/API.md"

// docAuthMw stands in for the Firebase ID token middleware; routes are marked "token" by finding it in their chain.
func docAuthMw(c fiber.Ctx) error { return c.Next() }

// docContainer has every handler set (zero values: no route is ever called) so every route registers.
func docContainer() *app.FirebaseContainer {
	return &app.FirebaseContainer{
		Firestore:        &firestore.Client{},
		FirebaseAuthMw:   docAuthMw,
		QuestHdl:         &quest.Handler{},
		NewsHdl:          &news.Handler{},
		SaveHdl:          &save.Handler{},
		RedeemHdl:        &redeem.Handler{},
		GemHdl:           &gem.Handler{},
		GachaHdl:         &gacha.Handler{},
		AdSsvHdl:         &adssv.Handler{},
		IapHdl:           &iap.Handler{},
		PetHdl:           &pet.Handler{},
		PetAdmin:         &pet.AdminHandler{},
		BondHdl:          &bond.Handler{},
		InfoHdl:          &apiinfo.Handler{},
		CatalogsHdl:      &apiinfo.CatalogsHandler{},
		AccountHdl:       &account.Handler{},
		UsersHdl:         &account.UsersHandler{},
		UserHdl:          &user.Handler{},
	}
}

type docRoute struct {
	Method, Path, Auth, Handler string
	Limited                     bool
	AdminOnly                   bool // present only when ADMIN_ENABLED
}

func handlerName(h fiber.Handler) string {
	fn := runtime.FuncForPC(reflect.ValueOf(h).Pointer())
	if fn == nil {
		return "?"
	}
	return fn.Name()
}

func shortHandler(name string) string {
	// A closure's name depends on what the compiler inlined (-gcflags=-l, -race, -cover change it), so it would make
	// the file flip between builds. Name the kind instead.
	if strings.Contains(name, ".func") {
		return "(inline handler)"
	}
	name = strings.TrimPrefix(name, "api-library/internal/")
	name = strings.TrimSuffix(name, "-fm")
	return strings.NewReplacer("(*", "", ")", "").Replace(name)
}

// collectDocRoutes registers the routes under cfg and reads the chain of every route (its own handlers plus the
// middleware of the groups above it) to say who may call it.
func collectDocRoutes(cfg *config.AppConfig) []docRoute {
	fc := docContainer()
	fc.EmailUserCreator = func(context.Context, string, string) (string, error) { return "", nil }
	a := fiber.New()
	RegisterFirebaseCloudFunctionRoutes(a, cfg, fc)

	chain := func(r fiber.Route) []string {
		var names []string
		for _, h := range r.Handlers {
			names = append(names, handlerName(h))
		}
		return names
	}
	key := func(r fiber.Route) string { return r.Method + "|" + r.Path + "|" + strings.Join(chain(r), ",") }

	real := map[string]bool{}
	for _, r := range a.GetRoutes(true) {
		real[key(r)] = true
	}
	// Walk each method's stack in registration order: a middleware only runs for routes registered after it.
	var out []docRoute
	use := map[string][]fiber.Route{}
	for _, r := range a.GetRoutes(false) {
		if r.Method == fiber.MethodHead {
			continue
		}
		if !real[key(r)] {
			use[r.Method] = append(use[r.Method], r)
			continue
		}
		names := chain(r)
		for _, u := range use[r.Method] {
			p := strings.TrimSuffix(u.Path, "/")
			if r.Path == u.Path || strings.HasPrefix(r.Path, p+"/") {
				names = append(names, chain(u)...)
			}
		}
		dr := docRoute{Method: r.Method, Path: strings.Replace(r.Path, "/api/v0", "/api/<version>", 1)}
		if len(r.Handlers) > 0 {
			dr.Handler = shortHandler(handlerName(r.Handlers[len(r.Handlers)-1]))
		}
		for _, n := range names {
			switch {
			case strings.HasSuffix(n, "route.docAuthMw"):
				dr.Auth = "token"
			case strings.Contains(n, "RequireAdmin"): // the compiler may inline it: route.setupX.RequireAdmin.func1
				dr.AdminOnly = true
			case strings.Contains(n, "limiter"):
				dr.Limited = true
			}
		}
		out = append(out, dr)
	}
	return out
}

func renderAPIDoc() string {
	base := func(admin bool) *config.AppConfig {
		return &config.AppConfig{
			App:    config.AppDetail{Version: "v0", RegisterEnabled: true},
			Admin: config.AdminConfig{Enabled: admin, LoginEmail: true, LoginGoogle: true, RegisterEmail: true, AcceptCustomToken: true},
		}
	}
	public := collectDocRoutes(base(false))
	full := collectDocRoutes(base(true))

	inPublic := map[string]bool{}
	for _, r := range public {
		inPublic[r.Method+" "+r.Path] = true
	}

	groups := map[string][]docRoute{}
	for _, r := range full {
		seg := strings.TrimPrefix(r.Path, "/api/<version>/")
		if seg == r.Path {
			seg = "service" // /version
		}
		seg = strings.SplitN(seg, "/", 2)[0]
		r.Handler = strings.TrimSpace(r.Handler)
		groups[seg] = append(groups[seg], r)
	}
	names := make([]string, 0, len(groups))
	for n := range groups {
		names = append(names, n)
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString("# API routes\n\n")
	b.WriteString("Generated from the registered routes by `make api-doc`; do not edit by hand (a test fails when this file is stale).\n\n")
	b.WriteString("- **Who**: `public` needs nothing; `token` needs a Firebase ID token; `admin` also needs the `admin` role in `users/{uid}.UserRoles`.\n")
	b.WriteString("- **Service**: `both` is on the public service and the admin service (same image); `admin service` only when `ADMIN_ENABLED=true`.\n")
	b.WriteString("- **Limit**: a per-player (or per-IP) rate limiter is in the chain. The numbers are in `internal/route/route_firebase.go`.\n")
	b.WriteString("- Routes behind a missing handler or a switch (`bond.enabled`, `ADS_SSV_AD_UNITS`, `ADMIN_REGISTER_EMAIL`, `app.register_enabled`) are listed as if the switch were on.\n")
	b.WriteString("- The request and response shapes are the Go types in each package's `model.go`; the Unity client mirrors them in its `DTO` classes.\n\n")
	for _, n := range names {
		rs := groups[n]
		sort.Slice(rs, func(i, j int) bool {
			if rs[i].Path != rs[j].Path {
				return rs[i].Path < rs[j].Path
			}
			return rs[i].Method < rs[j].Method
		})
		fmt.Fprintf(&b, "## %s\n\n| Method | Path | Who | Service | Limit | Handler |\n|---|---|---|---|---|---|\n", n)
		for _, r := range rs {
			who := "public"
			switch {
			case r.AdminOnly:
				who = "admin"
			case r.Auth == "token":
				who = "token"
			}
			svc := "admin service"
			if inPublic[r.Method+" "+r.Path] {
				svc = "both"
			}
			lim := ""
			if r.Limited {
				lim = "yes"
			}
			fmt.Fprintf(&b, "| %s | `%s` | %s | %s | %s | `%s` |\n", r.Method, r.Path, who, svc, lim, r.Handler)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestAPIDoc(t *testing.T) {
	got := renderAPIDoc()
	if *updateAPIDoc {
		if err := os.WriteFile(apiDocPath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(apiDocPath)
	if err != nil {
		t.Fatalf("read %s: %v (run `make api-doc`)", apiDocPath, err)
	}
	if string(want) != got {
		t.Fatalf("docs/API.md is out of date with the registered routes; run `make api-doc`")
	}
}
