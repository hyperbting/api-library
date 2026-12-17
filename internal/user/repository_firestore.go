package user

import (
	"context"
	"errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"time"

	"cloud.google.com/go/firestore"
	"gorm.io/gorm"
)

// UsersCollection holds one document per player. Firebase players use their Firebase UID as the document ID
// (written by the quest service); email players use their identity string ("e|<email>"), which can never equal
// a Firebase UID, so the Firestore rule "a client reads users/{its own uid}" never exposes an email player.
const UsersCollection = "users"

// FirestoreUserRepository stores email players in Firestore, for the Cloud Run service that has no SQL database.
// Only the lookups the email login and register flows use are supported; lookups by numeric ID are not.
type FirestoreUserRepository struct {
	col *firestore.CollectionRef
}

// NewFirestoreRepository stores email players in Firestore, for the Cloud Run service that has no SQL database.
// Only the lookups the email login and register flows use are supported; lookups by numeric ID are not.
func NewFirestoreRepository(client *firestore.Client) UserRepository {
	return &FirestoreUserRepository{col: client.Collection(UsersCollection)}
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

// Row represents a linked user account.
type Row struct {
	UID         string     `json:"uid"`
	Providers   []Provider `json:"providers"`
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

// defaultPageSize and maxPageSize are constants for pagination limits.
const (
	defaultPageSize = 500
	maxPageSize     = 1000
)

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

// List returns a paginated page of users. pageToken is the document ID to start after.
// When searchUID is non-empty, only the matching user document is returned (client‑side filter,
// since Firestore cannot query by document ID directly in a collection query).
func (r *FirestoreUserRepository) List(ctx context.Context, pageSize int, pageToken string, searchUID string) (*Page, error) {
	if searchUID != "" {
		// Direct lookup by document ID.
		snap, err := r.col.Doc(searchUID).Get(ctx)
		if status.Code(err) == codes.NotFound {
			return &Page{Accounts: []Row{}, Scanned: 0, NextPageToken: ""}, nil
		}
		if err != nil {
			return nil, err
		}
		data := snap.Data()
		createdAt := extractTime(data, fCreatedAt)
		row := Row{UID: searchUID, CreatedAt: createdAt}
		if user := fromDoc(data); user != nil && user.UserIdentity.Platform != "" {
			switch user.UserIdentity.Platform {
			case DevicePlatformGOOGLE:
				row.Providers = []Provider{{ProviderID: "google", Label: "Google", PlatformUID: user.UserIdentity.PlatformUUID}}
			case DevicePlatformAPPLE:
				row.Providers = []Provider{{ProviderID: "apple", Label: "Apple", PlatformUID: user.UserIdentity.PlatformUUID}}
			case DevicePlatformSTEAM:
				row.Providers = []Provider{{ProviderID: "steam", Label: "Steam", PlatformUID: user.UserIdentity.PlatformUUID}}
			case DevicePlatformPICO:
				row.Providers = []Provider{{ProviderID: "pico", Label: "Pico", PlatformUID: user.UserIdentity.PlatformUUID}}
			case DevicePlatformWORKER:
				row.Providers = []Provider{{ProviderID: "worker", Label: "Worker", PlatformUID: user.UserIdentity.PlatformUUID}}
			}
		}
		return &Page{
			Accounts: []Row{row},
			Scanned:  1,
		}, nil
	}
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}
	q := r.col.OrderBy(fCreatedAt, firestore.Desc).Limit(pageSize)
	if pageToken != "" {
		prevDoc, err := r.col.Doc(pageToken).Get(ctx)
		if status.Code(err) == codes.NotFound {
			return nil, gorm.ErrRecordNotFound
		}
		if err != nil {
			return nil, err
		}
		q = q.StartAfter(prevDoc)
	}
	var docs []*firestore.DocumentSnapshot
	docIter := q.Documents(ctx)
	for {
		doc, err := docIter.Next()
		if err != nil {
			break
		}
		if doc == nil {
			break
		}
		docs = append(docs, doc)
	}
	if len(docs) == 0 {
		return &Page{Accounts: []Row{}, Scanned: 0, NextPageToken: ""}, nil
	}
	accounts := []Row{}
	for _, d := range docs {
		data := d.Data()
		createdAt := extractTime(data, fCreatedAt)
		row := Row{
			UID:         d.Ref.ID,
			CreatedAt:   createdAt,
		}
		if user := fromDoc(data); user != nil && user.UserIdentity.Platform != "" {
			switch user.UserIdentity.Platform {
			case DevicePlatformGOOGLE:
				row.Providers = []Provider{{ProviderID: "google", Label: "Google", PlatformUID: user.UserIdentity.PlatformUUID}}
			case DevicePlatformAPPLE:
				row.Providers = []Provider{{ProviderID: "apple", Label: "Apple", PlatformUID: user.UserIdentity.PlatformUUID}}
			case DevicePlatformSTEAM:
				row.Providers = []Provider{{ProviderID: "steam", Label: "Steam", PlatformUID: user.UserIdentity.PlatformUUID}}
			case DevicePlatformPICO:
				row.Providers = []Provider{{ProviderID: "pico", Label: "Pico", PlatformUID: user.UserIdentity.PlatformUUID}}
			case DevicePlatformWORKER:
				row.Providers = []Provider{{ProviderID: "worker", Label: "Worker", PlatformUID: user.UserIdentity.PlatformUUID}}
			}
		}
		accounts = append(accounts, row)
	}
	nextPageToken := docs[len(docs)-1].Ref.ID
	return &Page{
		Accounts:      accounts,
		Scanned:       len(accounts),
		NextPageToken: nextPageToken,
	}, nil
}

// UpdateRoles updates the UserRoles field for a user document by UID.
func (r *FirestoreUserRepository) UpdateRoles(ctx context.Context, uid string, roles []string) error {
	_, err := r.col.Doc(uid).Update(ctx, []firestore.Update{{Path: fRoles, Value: roles}})
	return err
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