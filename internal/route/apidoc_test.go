package route

import (
	"context"
	"flag"
	"fmt"
	"html"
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
		Firestore:      &firestore.Client{},
		FirebaseAuthMw: docAuthMw,
		QuestHdl:       &quest.Handler{},
		NewsHdl:        &news.Handler{},
		SaveHdl:        &save.Handler{},
		RedeemHdl:      &redeem.Handler{},
		GemHdl:         &gem.Handler{},
		GachaHdl:       &gacha.Handler{},
		AdSsvHdl:       &adssv.Handler{},
		IapHdl:         &iap.Handler{},
		PetHdl:         &pet.Handler{},
		PetAdmin:       &pet.AdminHandler{},
		BondHdl:        &bond.Handler{},
		InfoHdl:        &apiinfo.Handler{},
		CatalogsHdl:    &apiinfo.CatalogsHandler{},
		AccountHdl:     &account.Handler{},
		UsersHdl:       &account.UsersHandler{},
		UserHdl:        &user.Handler{},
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

// apiRow is one route as the docs show it.
type apiRow struct {
	Area, Method, Path, Who, Service, Handler string
	Limited                                   bool
}

// apiRows lists the routes of the admin service (a superset of the public one), grouped by area and sorted.
func apiRows() []apiRow {
	base := func(admin bool) *config.AppConfig {
		return &config.AppConfig{
			App:   config.AppDetail{Version: "v0", RegisterEnabled: true},
			Admin: config.AdminConfig{Enabled: admin, LoginEmail: true, LoginGoogle: true, RegisterEmail: true, AcceptCustomToken: true},
		}
	}
	inPublic := map[string]bool{}
	for _, r := range collectDocRoutes(base(false)) {
		inPublic[r.Method+" "+r.Path] = true
	}

	var rows []apiRow
	for _, r := range collectDocRoutes(base(true)) {
		area := strings.TrimPrefix(r.Path, "/api/<version>/")
		if area == r.Path {
			area = "service" // /version
		}
		area = strings.SplitN(area, "/", 2)[0]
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
		rows = append(rows, apiRow{Area: area, Method: r.Method, Path: r.Path, Who: who, Service: svc, Handler: strings.TrimSpace(r.Handler), Limited: r.Limited})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Area != rows[j].Area {
			return rows[i].Area < rows[j].Area
		}
		if rows[i].Path != rows[j].Path {
			return rows[i].Path < rows[j].Path
		}
		return rows[i].Method < rows[j].Method
	})
	return rows
}

var apiDocNotes = []string{
	"**Who**: `public` needs nothing; `token` needs a Firebase ID token; `admin` also needs the `admin` role in `users/{uid}.UserRoles`.",
	"**Service**: `both` is on the public service and the admin service (same image); `admin service` only when `ADMIN_ENABLED=true`.",
	"**Limit**: a per-player (or per-IP) rate limiter is in the chain. The numbers are in `internal/route/route_firebase.go`.",
	"Routes behind a missing handler or a switch (`bond.enabled`, `ADS_SSV_AD_UNITS`, `ADMIN_REGISTER_EMAIL`, `app.register_enabled`) are listed as if the switch were on.",
	"The request and response shapes are the Go types in each package's `model.go`; the Unity client mirrors them in its `DTO` classes.",
}

func renderAPIMarkdown(rows []apiRow) string {
	var b strings.Builder
	b.WriteString("# API routes\n\n")
	b.WriteString("Generated from the registered routes by `make api-doc`; do not edit by hand (a test fails when this file is stale). A searchable version is in [API.html](API.html).\n\n")
	for _, n := range apiDocNotes {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	b.WriteString("\n")
	area := ""
	for _, r := range rows {
		if r.Area != area {
			if area != "" {
				b.WriteString("\n")
			}
			area = r.Area
			fmt.Fprintf(&b, "## %s\n\n| Method | Path | Who | Service | Limit | Handler |\n|---|---|---|---|---|---|\n", area)
		}
		lim := ""
		if r.Limited {
			lim = "yes"
		}
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s | %s | `%s` |\n", r.Method, r.Path, r.Who, r.Service, lim, r.Handler)
	}
	b.WriteString("\n")
	return b.String()
}

// inlineCode turns `x` spans in a note into <code>, escaping the rest.
func inlineCode(s string) string {
	parts := strings.Split(s, "`")
	var b strings.Builder
	for i, p := range parts {
		switch {
		case i%2 == 1:
			b.WriteString("<code>" + html.EscapeString(p) + "</code>")
		default:
			b.WriteString(strings.NewReplacer("**", "").Replace(html.EscapeString(p)))
		}
	}
	return b.String()
}

func renderAPIHTML(rows []apiRow) string {
	opts := func(vals []string, all string) string {
		var b strings.Builder
		fmt.Fprintf(&b, `<option value="">%s</option>`, all)
		for _, v := range vals {
			fmt.Fprintf(&b, `<option value="%s">%s</option>`, html.EscapeString(v), html.EscapeString(v))
		}
		return b.String()
	}
	var areas []string
	for _, r := range rows {
		if len(areas) == 0 || areas[len(areas)-1] != r.Area {
			areas = append(areas, r.Area)
		}
	}

	var b strings.Builder
	b.WriteString(apiHTMLHead)
	b.WriteString("<h1>API routes</h1>\n")
	b.WriteString("<p class=\"sub\">Generated from the registered routes by <code>make api-doc</code>; do not edit by hand (a test fails when this file is stale). Same data as <a href=\"API.md\">API.md</a>.</p>\n")
	b.WriteString("<div class=\"tools\">\n")
	b.WriteString("<input id=\"q\" type=\"search\" placeholder=\"Search path, handler or method\" aria-label=\"Search routes\">\n")
	fmt.Fprintf(&b, "<select id=\"area\" aria-label=\"Area\">%s</select>\n", opts(areas, "All areas"))
	fmt.Fprintf(&b, "<select id=\"who\" aria-label=\"Who can call\">%s</select>\n", opts([]string{"public", "token", "admin"}, "Anyone"))
	fmt.Fprintf(&b, "<select id=\"svc\" aria-label=\"Service\">%s</select>\n", opts([]string{"both", "admin service"}, "Both services"))
	b.WriteString("<label class=\"chk\"><input id=\"lim\" type=\"checkbox\"> Rate limited</label>\n</div>\n")
	b.WriteString("<p id=\"count\" class=\"count\" aria-live=\"polite\"></p>\n")
	b.WriteString("<div class=\"wrap\"><table>\n<thead><tr><th>Area</th><th>Method</th><th>Path</th><th>Who</th><th>Service</th><th>Limit</th><th>Handler</th></tr></thead>\n<tbody>\n")
	for _, r := range rows {
		lim, limAttr := "", "0"
		if r.Limited {
			lim, limAttr = "yes", "1"
		}
		text := strings.ToLower(r.Method + " " + r.Path + " " + r.Handler)
		fmt.Fprintf(&b, "<tr data-area=\"%s\" data-who=\"%s\" data-svc=\"%s\" data-lim=\"%s\" data-text=\"%s\">",
			html.EscapeString(r.Area), r.Who, html.EscapeString(r.Service), limAttr, html.EscapeString(text))
		fmt.Fprintf(&b, "<td>%s</td><td><span class=\"m m-%s\">%s</span></td><td class=\"path\">%s</td><td><span class=\"w w-%s\">%s</span></td><td>%s</td><td>%s</td><td class=\"h\">%s</td></tr>\n",
			html.EscapeString(r.Area), strings.ToLower(r.Method), r.Method, html.EscapeString(r.Path), r.Who, r.Who,
			html.EscapeString(r.Service), lim, html.EscapeString(r.Handler))
	}
	b.WriteString("</tbody>\n</table></div>\n<ul class=\"notes\">\n")
	for _, n := range apiDocNotes {
		fmt.Fprintf(&b, "<li>%s</li>\n", inlineCode(n))
	}
	b.WriteString("</ul>\n")
	b.WriteString(apiHTMLTail)
	return b.String()
}

const apiHTMLHead = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>API routes</title>
<style>
:root {
  --bg: #fafaf9; --surface: #ffffff; --text: #1c1917; --muted: #57534e; --line: #e7e5e4; --accent: #0f766e;
  --get: #1d4ed8; --post: #15803d; --put: #b45309; --del: #b91c1c;
  --w-public: #57534e; --w-token: #0f766e; --w-admin: #9333ea;
}
@media (prefers-color-scheme: dark) {
  :root:not([data-theme="light"]) {
    --bg: #0c0a09; --surface: #1c1917; --text: #f5f5f4; --muted: #a8a29e; --line: #292524; --accent: #2dd4bf;
    --get: #93c5fd; --post: #86efac; --put: #fcd34d; --del: #fca5a5;
    --w-public: #a8a29e; --w-token: #2dd4bf; --w-admin: #d8b4fe;
  }
}
:root[data-theme="dark"] {
  --bg: #0c0a09; --surface: #1c1917; --text: #f5f5f4; --muted: #a8a29e; --line: #292524; --accent: #2dd4bf;
  --get: #93c5fd; --post: #86efac; --put: #fcd34d; --del: #fca5a5;
  --w-public: #a8a29e; --w-token: #2dd4bf; --w-admin: #d8b4fe;
}
* { box-sizing: border-box; }
body { margin: 0; background: var(--bg); color: var(--text); font: 15px/1.5 system-ui, -apple-system, "Segoe UI", sans-serif; }
main { max-width: 1120px; margin: 0 auto; padding: 24px 16px 48px; }
h1 { margin: 0 0 4px; font-size: 1.6rem; }
.sub, .count { color: var(--muted); margin: 0 0 16px; }
.count { margin: 12px 0 8px; font-size: 0.9rem; }
a { color: var(--accent); }
code { font: 0.9em ui-monospace, SFMono-Regular, Menlo, monospace; background: var(--surface); border: 1px solid var(--line); border-radius: 4px; padding: 0 4px; }
.tools { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.tools input[type="search"] { flex: 1 1 240px; min-width: 0; }
input[type="search"], select { font: inherit; color: var(--text); background: var(--surface); border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; }
input:focus-visible, select:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.chk { display: flex; gap: 6px; align-items: center; color: var(--muted); }
.wrap { overflow-x: auto; background: var(--surface); border: 1px solid var(--line); border-radius: 10px; }
table { width: 100%; border-collapse: collapse; min-width: 760px; }
th, td { text-align: left; padding: 8px 12px; border-bottom: 1px solid var(--line); vertical-align: top; }
th { position: sticky; top: 0; background: var(--surface); font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); }
tbody tr:last-child td { border-bottom: 0; }
tbody tr:hover { background: color-mix(in srgb, var(--accent) 7%, transparent); }
tr[hidden] { display: none; }
.path, .h { font: 0.85rem ui-monospace, SFMono-Regular, Menlo, monospace; word-break: break-all; }
.h { color: var(--muted); }
.m { font: 600 0.75rem ui-monospace, SFMono-Regular, Menlo, monospace; }
.m-get { color: var(--get); } .m-post { color: var(--post); } .m-put { color: var(--put); } .m-delete { color: var(--del); }
.w { font-weight: 600; font-size: 0.85rem; }
.w-public { color: var(--w-public); } .w-token { color: var(--w-token); } .w-admin { color: var(--w-admin); }
.notes { color: var(--muted); font-size: 0.9rem; padding-left: 20px; margin-top: 20px; }
</style>
</head>
<body>
<main>
`

const apiHTMLTail = `<script>
(function () {
  var q = document.getElementById('q'), area = document.getElementById('area'), who = document.getElementById('who');
  var svc = document.getElementById('svc'), lim = document.getElementById('lim'), count = document.getElementById('count');
  var rows = Array.prototype.slice.call(document.querySelectorAll('tbody tr'));
  function apply() {
    var t = q.value.trim().toLowerCase(), n = 0;
    rows.forEach(function (r) {
      var ok = (!t || r.getAttribute('data-text').indexOf(t) > -1) &&
        (!area.value || r.getAttribute('data-area') === area.value) &&
        (!who.value || r.getAttribute('data-who') === who.value) &&
        (!svc.value || r.getAttribute('data-svc') === svc.value) &&
        (!lim.checked || r.getAttribute('data-lim') === '1');
      r.hidden = !ok;
      if (ok) n++;
    });
    count.textContent = n + ' of ' + rows.length + ' routes';
  }
  [q, area, who, svc, lim].forEach(function (el) { el.addEventListener('input', apply); el.addEventListener('change', apply); });
  apply();
})();
</script>
</main>
</body>
</html>
`

const apiDocHTMLPath = "../../docs/API.html"

func TestAPIDoc(t *testing.T) {
	rows := apiRows()
	files := map[string]string{apiDocPath: renderAPIMarkdown(rows), apiDocHTMLPath: renderAPIHTML(rows)}
	for path, got := range files {
		if *updateAPIDoc {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v (run `make api-doc`)", path, err)
		}
		if string(want) != got {
			t.Errorf("%s is out of date with the registered routes; run `make api-doc`", path)
		}
	}
}
