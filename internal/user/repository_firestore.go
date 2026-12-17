package user

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

// UsersCollection holds one document per player. Firebase players use their Firebase UID as the document ID
// (written by the quest service); email players use their identity string ("e|<email>"), which can never equal
// a Firebase UID, so the Firestore rule "a client reads users/{its own uid}" never exposes an email player.
const UsersCollection = "users"

// FirestoreUserRepository stores email players in Firestore, for the Cloud Run service that has no SQL database.
// Only the lookups the email login and register flows use are supported; lookups by numeric ID are not.
type FirestoreUserRepository struct {
	client *firestore.Client
	col    *firestore.CollectionRef
}

// NewFirestoreRepository stores email players in Firestore, for the Cloud Run service that has no SQL database.
// Only the lookups the email login and register flows use are supported; lookups by numeric ID are not.
func NewFirestoreRepository(client *firestore.Client) UserRepository {
	return NewFirestoreUsers(client)
}

// NewFirestoreUsers is NewFirestoreRepository with the admin listing methods (ListPlatform, Rows) in reach.
func NewFirestoreUsers(client *firestore.Client) *FirestoreUserRepository {
	return &FirestoreUserRepository{client: client, col: client.Collection(UsersCollection)}
}

// Field names. The roles field is shared with the quest admin check (auth.FirestoreAdminChecker).
const (
	fPlatform     = "platform"
	fPlatformUUID = "platformUUID"
	fName         = "name"
	fRoles        = "UserRoles"
	fEmail        = "email"
	fVerifiedAt   = "emailVerifiedAt"
	fPasswordHash = "passwordHash"
	fStatus       = "status"
	fCreatedAt    = "createdAt"
)

// Page is the response format for listing users.
type Page struct {
	Accounts      []Row  `json:"accounts"`
	Scanned       int    `json:"scanned"`
	NextPageToken string `json:"nextPageToken,omitempty"`
}

// Row is one user in the admin list. Providers holds the linked identities: the email or platform account stored
// in Firestore, plus (added by the admin handler) the Play Games / Game Center / Apple / Google links in Firebase Auth.
type Row struct {
	UID         string     `json:"uid"`
	Providers   []Provider `json:"providers"`
	Roles       []string   `json:"roles"`
	CreatedAt   *time.Time `json:"createdAt,omitempty"`
	LastSignIn  *time.Time `json:"lastSignIn,omitempty"`
	LastRefresh *time.Time `json:"lastRefresh,omitempty"`
}

// Provider represents a linked identity provider.
type Provider struct {
	ProviderID  string `json:"providerId"`
	Label       string `json:"label"`
	PlatformUID string `json:"platformUid"`
	DisplayName string `json:"displayName,omitempty"`
}

// Page sizes of the admin list. One page costs a ListDocuments call, a batch get and the Auth lookups.
const (
	defaultPageSize = 100
	maxPageSize     = 300
)

func clampPageSize(n int) int {
	if n <= 0 {
		return defaultPageSize
	}
	return min(n, maxPageSize)
}

// platformLabels names the platforms a users document can be linked to.
var platformLabels = map[DevicePlatform]string{
	DevicePlatformEMAIL:  "Email",
	DevicePlatformWeb:    "Web",
	DevicePlatformGOOGLE: "Google",
	DevicePlatformAPPLE:  "Apple",
	DevicePlatformOCULUS: "Oculus",
	DevicePlatformSTEAM:  "Steam",
	DevicePlatformPICO:   "Pico",
	DevicePlatformWORKER: "Worker",
}

func platformProvider(platform DevicePlatform, platformUID string) (Provider, bool) {
	label, ok := platformLabels[platform]
	if !ok {
		return Provider{}, false
	}
	return Provider{ProviderID: string(platform), Label: label, PlatformUID: platformUID}, true
}

// docID generates a document ID for a user based on platform and platform UUID.
func docID(platform DevicePlatform, platformUUID string) string {
	id := UserIdentity{Platform: platform, PlatformUUID: platformUUID}
	return id.String()
}

// Create fails with gorm.ErrDuplicatedKey when the identity exists, so the service reports "email already registered".
func (r *FirestoreUserRepository) Create(ctx context.Context, u *User) error {
	if u.Status == "" {
		u.Status = AccountStatusActive
	}
	_, err := r.col.Doc(docID(u.Platform, u.PlatformUUID)).Create(ctx, toDoc(u))
	if status.Code(err) == codes.AlreadyExists {
		return gorm.ErrDuplicatedKey
	}
	return err
}

// FindByID fails with gorm.ErrRecordNotFound when the user is not found.
func (r *FirestoreUserRepository) FindByID(ctx context.Context, id uint) (*User, error) {
	return nil, errors.New("user: lookup by numeric ID is not supported with Firestore")
}

// FindByEmail finds a user by email address.
func (r *FirestoreUserRepository) FindByEmail(ctx context.Context, email string) (*User, error) {
	return r.get(ctx, docID(DevicePlatformEMAIL, email))
}

// FindByIdentity finds a user by platform and platform UUID.
func (r *FirestoreUserRepository) FindByIdentity(ctx context.Context, platform DevicePlatform, platformUUID string) (*User, error) {
	return r.get(ctx, docID(platform, platformUUID))
}

// get finds a user by document ID.
func (r *FirestoreUserRepository) get(ctx context.Context, id string) (*User, error) {
	snap, err := r.col.Doc(id).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return nil, gorm.ErrRecordNotFound
	}
	if err != nil {
		return nil, err
	}
	return fromDoc(snap.Data()), nil
}

// Update sets the user data in Firestore.
func (r *FirestoreUserRepository) Update(ctx context.Context, u *User) error {
	_, err := r.col.Doc(docID(u.Platform, u.PlatformUUID)).Set(ctx, toDoc(u))
	return err
}

// UpdatePassword updates the password hash for a user.
func (r *FirestoreUserRepository) UpdatePassword(ctx context.Context, userID string, passwordHash string) error {
	_, err := r.col.Doc(userID).Update(ctx, []firestore.Update{{Path: fPasswordHash, Value: passwordHash}})
	return err
}

// Delete deletes a user document by ID.
func (r *FirestoreUserRepository) Delete(ctx context.Context, id string) error {
	_, err := r.col.Doc(id).Delete(ctx)
	return err
}

// ListQuery selects one page of the admin list. Search is an exact document id. Role keeps only the users that
// have that role; PageToken is the previous page's NextPageToken (a token from a list without Role does not carry
// over to one with Role, and back).
type ListQuery struct {
	PageSize  int
	PageToken string
	Search    string
	Role      string
}

// List returns one page of the users collection in document-ID order, for the admin panel. It includes the players
// whose users/{uid} document does not exist (their data lives only in sub-collections such as private/save): a
// collection query skips those, so the page comes from ListDocuments with missing documents shown. With a Role, the
// page comes from a query on UserRoles instead: only a users document can hold roles, so nothing is skipped.
func (r *FirestoreUserRepository) List(ctx context.Context, q ListQuery) (*Page, error) {
	pageSize, pageToken, searchUID := clampPageSize(q.PageSize), q.PageToken, q.Search
	if searchUID != "" {
		row, found, err := r.lookup(ctx, searchUID)
		if err != nil {
			return nil, err
		}
		page := &Page{Accounts: []Row{}}
		if found && (q.Role == "" || slices.Contains(row.Roles, q.Role)) {
			page.Accounts = append(page.Accounts, row)
			page.Scanned = 1
		}
		return page, nil
	}
	if q.Role != "" {
		return r.listByRole(ctx, q.Role, pageSize, pageToken)
	}
	var refs []*firestore.DocumentRef
	next, err := iterator.NewPager(r.col.DocumentRefs(ctx), pageSize, pageToken).NextPage(&refs)
	if err != nil {
		return nil, err
	}
	page := &Page{Accounts: make([]Row, 0, len(refs)), Scanned: len(refs), NextPageToken: next}
	if len(refs) == 0 {
		return page, nil
	}
	snaps, err := r.client.GetAll(ctx, refs) // same order as refs; a missing document comes back with Exists() false
	if err != nil {
		return nil, err
	}
	for i, snap := range snaps {
		var data map[string]any
		if snap != nil && snap.Exists() {
			data = snap.Data()
		}
		page.Accounts = append(page.Accounts, rowFromDoc(refs[i].ID, data))
	}
	return page, nil
}

// listByRole pages through the users documents whose UserRoles contains role, by document id. The page token is
// the last document id of the previous page.
func (r *FirestoreUserRepository) listByRole(ctx context.Context, role string, pageSize int, pageToken string) (*Page, error) {
	return r.queryPage(ctx, r.col.Where(fRoles, "array-contains", role), pageSize, pageToken)
}

// ListPlatform returns one page of the users documents of one platform (the email players: DevicePlatformEMAIL),
// by document id. It reads only those documents. afterID is the previous page's NextPageToken.
func (r *FirestoreUserRepository) ListPlatform(ctx context.Context, platform DevicePlatform, pageSize int, afterID string) (*Page, error) {
	return r.queryPage(ctx, r.col.Where(fPlatform, "==", string(platform)), clampPageSize(pageSize), afterID)
}

// queryPage runs q in document-id order after afterID; NextPageToken is the last id of a full page.
func (r *FirestoreUserRepository) queryPage(ctx context.Context, q firestore.Query, pageSize int, afterID string) (*Page, error) {
	q = q.OrderBy(firestore.DocumentID, firestore.Asc).Limit(pageSize)
	if afterID != "" {
		q = q.StartAfter(afterID)
	}
	snaps, err := q.Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	page := &Page{Accounts: make([]Row, 0, len(snaps)), Scanned: len(snaps)}
	for _, snap := range snaps {
		page.Accounts = append(page.Accounts, rowFromDoc(snap.Ref.ID, snap.Data()))
	}
	if len(snaps) == pageSize { // a short page is the last one
		page.NextPageToken = snaps[len(snaps)-1].Ref.ID
	}
	return page, nil
}

// Rows reads the users documents of the given ids in one batch get (one read each), in the same order. An id
// without a document gives a row with no roles and no links.
func (r *FirestoreUserRepository) Rows(ctx context.Context, ids []string) ([]Row, error) {
	rows := make([]Row, len(ids))
	refs := make([]*firestore.DocumentRef, 0, len(ids))
	at := make([]int, 0, len(ids))
	for i, id := range ids {
		rows[i] = rowFromDoc(id, nil)
		if validDocID(id) {
			refs = append(refs, r.col.Doc(id))
			at = append(at, i)
		}
	}
	if len(refs) == 0 {
		return rows, nil
	}
	snaps, err := r.client.GetAll(ctx, refs)
	if err != nil {
		return nil, err
	}
	for j, snap := range snaps {
		if snap != nil && snap.Exists() {
			rows[at[j]] = rowFromDoc(ids[at[j]], snap.Data())
		}
	}
	return rows, nil
}

// UpdateRoles replaces UserRoles on users/{uid}. A player with sub-collections but no document gets the document
// (with only UserRoles), the same as granting admin by hand in the console. An unknown uid is gorm.ErrRecordNotFound.
func (r *FirestoreUserRepository) UpdateRoles(ctx context.Context, uid string, roles []string) error {
	if _, found, err := r.lookup(ctx, uid); err != nil {
		return err
	} else if !found {
		return gorm.ErrRecordNotFound
	}
	if roles == nil {
		roles = []string{}
	}
	_, err := r.col.Doc(uid).Set(ctx, map[string]any{fRoles: roles}, firestore.MergeAll)
	return err
}

// lookup reads one player: found when users/{id} exists or has sub-collections.
func (r *FirestoreUserRepository) lookup(ctx context.Context, id string) (Row, bool, error) {
	if !validDocID(id) {
		return Row{}, false, nil
	}
	ref := r.col.Doc(id)
	snap, err := ref.Get(ctx)
	if err == nil {
		return rowFromDoc(id, snap.Data()), true, nil
	}
	if status.Code(err) != codes.NotFound {
		return Row{}, false, err
	}
	if _, err := ref.Collections(ctx).Next(); err == iterator.Done {
		return Row{}, false, nil
	} else if err != nil {
		return Row{}, false, err
	}
	return rowFromDoc(id, nil), true, nil
}

// validDocID rejects IDs that CollectionRef.Doc cannot address (it returns nil for an ID with a slash).
func validDocID(id string) bool {
	return id != "" && id != "." && id != ".." && len(id) <= 1500 && !strings.Contains(id, "/")
}

// rowFromDoc builds a list row from a users document; data is nil when the document does not exist.
func rowFromDoc(id string, data map[string]any) Row {
	row := Row{UID: id, Providers: []Provider{}, Roles: []string{}}
	if data == nil {
		return row
	}
	u := fromDoc(data)
	platformUID := u.PlatformUUID
	if u.Email != nil {
		platformUID = *u.Email
	}
	if p, ok := platformProvider(u.Platform, platformUID); ok {
		p.DisplayName = u.Name
		row.Providers = append(row.Providers, p)
	}
	row.Roles = u.Roles.Strings()
	row.CreatedAt = extractTime(data, fCreatedAt)
	return row
}

func extractTime(data map[string]any, key string) *time.Time {
	if t, ok := data[key].(time.Time); ok {
		return &t
	}
	return nil
}

func toDoc(u *User) map[string]any {
	doc := map[string]any{
		fPlatform:     string(u.Platform),
		fPlatformUUID: u.PlatformUUID,
		fName:         u.Name,
		fRoles:        u.Roles.Strings(),
		fStatus:       string(u.Status),
		fCreatedAt:    time.Now().UTC(),
	}
	if u.Email != nil {
		doc[fEmail] = *u.Email
	}
	if u.EmailVerifiedAt != nil {
		doc[fVerifiedAt] = *u.EmailVerifiedAt
	}
	if u.PasswordHash != nil {
		doc[fPasswordHash] = *u.PasswordHash
	}
	return doc
}

func fromDoc(data map[string]any) *User {
	str := func(key string) string {
		s, _ := data[key].(string)
		return s
	}
	u := &User{
		Name:         str(fName),
		Status:       AccountStatus(str(fStatus)),
		UserIdentity: UserIdentity{Platform: DevicePlatform(str(fPlatform)), PlatformUUID: str(fPlatformUUID)},
	}
	if roles, ok := data[fRoles].([]any); ok {
		for _, r := range roles {
			if name, ok := r.(string); ok {
				u.Roles = append(u.Roles, UserRoleType(name))
			}
		}
	}
	if email := str(fEmail); email != "" {
		u.Email = &email
	}
	if hash := str(fPasswordHash); hash != "" {
		u.PasswordHash = &hash
	}
	if t, ok := data[fVerifiedAt].(time.Time); ok {
		u.EmailVerifiedAt = &t
	}
	return u
}
