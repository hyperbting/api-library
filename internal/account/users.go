package account

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"

	appauth "api-library/internal/auth"
	"api-library/internal/user"

	"firebase.google.com/go/v4/auth"
	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// UserLister is the Firestore users collection (user.FirestoreUserRepository in production).
type UserLister interface {
	List(ctx context.Context, q user.ListQuery) (*user.Page, error)
	UpdateRoles(ctx context.Context, uid string, roles []string) error
}

// AuthLookup reads Firebase Auth accounts by uid, at most authLookupBatch per call. Unknown uids are left out.
type AuthLookup interface {
	Lookup(ctx context.Context, uids []string) ([]*auth.UserRecord, error)
}

// FirebaseLookup reads accounts with the Firebase Admin Auth client.
type FirebaseLookup struct{ Client *auth.Client }

func (l FirebaseLookup) Lookup(ctx context.Context, uids []string) ([]*auth.UserRecord, error) {
	ids := make([]auth.UserIdentifier, len(uids))
	for i, uid := range uids {
		ids[i] = auth.UIDIdentifier{UID: uid}
	}
	res, err := l.Client.GetUsers(ctx, ids)
	if err != nil {
		return nil, err
	}
	return res.Users, nil
}

const authLookupBatch = 100 // the GetUsers limit

// Users builds the admin Users page: every document of the users collection, with the platform links of the
// player's Firebase Auth account added.
type Users struct {
	list UserLister
	auth AuthLookup
}

func NewUsers(list UserLister, lookup AuthLookup) *Users { return &Users{list: list, auth: lookup} }

// Page returns one page of the users collection (q.Role: only the users with that role). registeredOnly keeps the players linked to an email account
// (stored in Firestore) or to Play Games / Game Center / Apple / Google (in Firebase Auth); guests are left out, so
// a page can hold few or no rows and still have a next one. Scanned always counts the whole page.
func (s *Users) Page(ctx context.Context, q user.ListQuery, registeredOnly bool) (*user.Page, error) {
	page, err := s.list.List(ctx, q)
	if err != nil {
		return nil, err
	}
	if err := s.addAuthLinks(ctx, page.Accounts); err != nil {
		return nil, err
	}
	if registeredOnly {
		page.Accounts = slices.DeleteFunc(page.Accounts, func(r user.Row) bool { return len(r.Providers) == 0 })
	}
	return page, nil
}

func (s *Users) addAuthLinks(ctx context.Context, rows []user.Row) error {
	if s.auth == nil {
		return nil
	}
	index := make(map[string]int, len(rows))
	uids := make([]string, 0, len(rows))
	for i, r := range rows {
		if isFirebaseUID(r.UID) {
			index[r.UID] = i
			uids = append(uids, r.UID)
		}
	}
	for start := 0; start < len(uids); start += authLookupBatch {
		recs, err := s.auth.Lookup(ctx, uids[start:min(start+authLookupBatch, len(uids))])
		if err != nil {
			return err
		}
		for _, rec := range recs {
			if rec == nil || rec.UserInfo == nil {
				continue
			}
			if i, ok := index[rec.UID]; ok {
				addAuth(&rows[i], rec)
			}
		}
	}
	return nil
}

// isFirebaseUID: email players' documents use the identity string ("e|<email>"), which has no Auth account.
func isFirebaseUID(id string) bool {
	return id != "" && len(id) <= 128 && !strings.Contains(id, "|")
}

func addAuth(row *user.Row, rec *auth.UserRecord) {
	for _, p := range platformLinks(rec.ProviderUserInfo) {
		row.Providers = append(row.Providers, user.Provider(p))
	}
	if m := rec.UserMetadata; m != nil {
		if row.CreatedAt == nil {
			row.CreatedAt = millis(m.CreationTimestamp)
		}
		row.LastSignIn = millis(m.LastLogInTimestamp)
		row.LastRefresh = millis(m.LastRefreshTimestamp)
	}
}

// UsersHandler serves the admin Users page.
type UsersHandler struct {
	srv       *Users
	callerUID func(c fiber.Ctx) string // the signed-in admin (replaced in tests)
}

func NewUsersHandler(srv *Users) *UsersHandler {
	return &UsersHandler{srv: srv, callerUID: func(c fiber.Ctx) string {
		u, _ := appauth.GetUser(c)
		return u.UserID
	}}
}

// AdminList answers GET /admin/users?pageSize=&pageToken=&search=&role=&registered=true.
func (h *UsersHandler) AdminList(c fiber.Ctx) error {
	q := user.ListQuery{
		PageSize:  fiber.Query[int](c, "pageSize", 0),
		PageToken: c.Query("pageToken"),
		Search:    strings.TrimSpace(c.Query("search")),
		Role:      c.Query("role"),
	}
	if q.Role != "" && !slices.Contains(knownRoles, user.UserRoleType(q.Role)) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "unknown role: " + q.Role})
	}
	page, err := h.srv.Page(c.Context(), q, fiber.Query[bool](c, "registered", false))
	if err != nil {
		log.Printf("[admin] users list: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to list users"})
	}
	return c.JSON(page)
}

// knownRoles are the roles the panel may set.
var knownRoles = []user.UserRoleType{
	user.UserRoleAdmin, user.UserRoleDeveloper, user.UserRoleModerator,
	user.UserRoleWorker, user.UserRolePlayer, user.UserRoleGuest,
}

// AdminSetRoles answers PUT /admin/users/:uid {"roles": [...]}: replaces the user's roles. An admin cannot take
// the admin role off their own account, so the panel can never lock out its last admin by a misclick.
func (h *UsersHandler) AdminSetRoles(c fiber.Ctx) error {
	uid := c.Params("uid")
	var req struct {
		Roles []string `json:"roles"`
	}
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request"})
	}
	roles := make([]string, 0, len(req.Roles))
	for _, r := range req.Roles {
		if !slices.Contains(knownRoles, user.UserRoleType(r)) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "unknown role: " + r})
		}
		if !slices.Contains(roles, r) {
			roles = append(roles, r)
		}
	}
	if h.callerUID(c) == uid && !slices.Contains(roles, string(user.UserRoleAdmin)) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "you cannot remove your own admin role"})
	}
	switch err := h.srv.list.UpdateRoles(c.Context(), uid, roles); {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "user not found"})
	case err != nil:
		log.Printf("[admin] user roles uid=%s: %v", uid, err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to update roles"})
	}
	return c.JSON(fiber.Map{"uid": uid, "roles": roles})
}
