package user

import (
	"context"
	"fmt"
	"slices"

	"gorm.io/gorm"
)

type UserRepository interface {
	// Creation
	Create(ctx context.Context, user *User) error

	// Lookups (Used by Social & Email logins)
	FindByID(ctx context.Context, id uint) (*User, error)
	FindByEmail(ctx context.Context, email string) (*User, error)
	FindByIdentity(ctx context.Context, platform DevicePlatform, platformUUID string) (*User, error)

	// Updates
	Update(ctx context.Context, user *User) error
	UpdatePassword(ctx context.Context, id string, passwordHash string) error
	// UpdateLastIP(ctx context.Context, id string, ip string) error

	// Deletion / Unlinking
	Delete(ctx context.Context, id string) error

	// Admin list
	List(ctx context.Context, q ListQuery) (*Page, error)

	// Admin privileges
	UpdateRoles(ctx context.Context, uid string, roles []string) error
}

type userRepoImpl struct {
	readOnlyDB *gorm.DB
	writeDB    *gorm.DB
}

func NewRepository(readOnlyDB, writeDB *gorm.DB) UserRepository {
	return &userRepoImpl{readOnlyDB: readOnlyDB, writeDB: writeDB}
}

func (r *userRepoImpl) Create(ctx context.Context, user *User) error {
	return r.writeDB.WithContext(ctx).Create(user).Error
}

func (r *userRepoImpl) FindByID(ctx context.Context, id uint) (*User, error) {
	var usr User
	if err := r.readOnlyDB.WithContext(ctx).First(&usr, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &usr, nil
}

func (r *userRepoImpl) FindByEmail(ctx context.Context, email string) (*User, error) {
	var usr User
	if err := r.readOnlyDB.WithContext(ctx).Where("email = ?", email).First(&usr).Error; err != nil {
		return nil, err
	}
	return &usr, nil
}

func (r *userRepoImpl) FindByIdentity(ctx context.Context, platform DevicePlatform, platformUUID string) (*User, error) {
	var usr User
	if err := r.readOnlyDB.WithContext(ctx).Where("platform = ? AND platform_uuid = ?", platform, platformUUID).First(&usr).Error; err != nil {
		return nil, err
	}
	return &usr, nil
}

func (r *userRepoImpl) Update(ctx context.Context, user *User) error {
	return r.writeDB.WithContext(ctx).Save(user).Error
}

func (r *userRepoImpl) UpdatePassword(ctx context.Context, id string, passwordHash string) error {
	return r.writeDB.WithContext(ctx).Model(&User{}).Where("id = ?", id).Update("password_hash", passwordHash).Error
}

// func (r *userRepoImpl) UpdateLastIP(ctx context.Context, id string, ip string) error {
// 	return r.writeDB.WithContext(ctx).Model(&User{}).Where("id = ?", id).Update("last_ips", ip).Error
// }

func (r *userRepoImpl) Delete(ctx context.Context, id string) error {
	return r.writeDB.WithContext(ctx).Delete(&User{}, "id = ?", id).Error
}

// List pages through users by id. With q.Role, rows without the role are dropped after the read (roles are a JSON
// column), so a page can be short and still have a next one.
func (r *userRepoImpl) List(ctx context.Context, q ListQuery) (*Page, error) {
	pageSize, pageToken, searchUID := clampPageSize(q.PageSize), q.PageToken, q.Search
	query := r.readOnlyDB.WithContext(ctx).Model(&User{})
	if searchUID != "" {
		query = query.Where("id = ?", searchUID)
	} else if pageToken != "" {
		query = query.Where("id > ?", pageToken)
	}
	var users []User
	if err := query.Order("id").Limit(pageSize).Find(&users).Error; err != nil {
		return nil, err
	}
	page := &Page{Accounts: make([]Row, len(users)), Scanned: len(users)}
	for i := range users {
		u := &users[i]
		row := Row{UID: fmt.Sprintf("%d", u.ID), CreatedAt: &u.CreatedAt, Providers: []Provider{}, Roles: u.Roles.Strings()}
		if p, ok := platformProvider(u.Platform, u.PlatformUUID); ok {
			row.Providers = append(row.Providers, p)
		}
		page.Accounts[i] = row
	}
	if q.Role != "" {
		page.Accounts = slices.DeleteFunc(page.Accounts, func(r Row) bool { return !slices.Contains(r.Roles, q.Role) })
	}
	if len(users) == pageSize { // a short page is the last one
		page.NextPageToken = fmt.Sprintf("%d", users[len(users)-1].ID)
	}
	return page, nil
}

func (r *userRepoImpl) UpdateRoles(ctx context.Context, uid string, roles []string) error {
	var usr User
	if err := r.writeDB.WithContext(ctx).Model(&User{}).Where("id = ?", uid).First(&usr).Error; err != nil {
		return err
	}
	userRoles := make(UserRoles, len(roles))
	for i, role := range roles {
		userRoles[i] = UserRoleType(role)
	}
	usr.Roles = userRoles
	return r.writeDB.WithContext(ctx).Save(&usr).Error
}
