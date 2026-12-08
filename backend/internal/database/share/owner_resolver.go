package share

import "github.com/gtsteffaniak/filebrowser/backend/internal/database/users"

// OwnerUserResolver loads a share owner by stable user id.
type OwnerUserResolver func(userID uint64) (*users.User, error)

var ownerUserResolver OwnerUserResolver

// SetOwnerUserResolver wires owner lookup for computed share access checks (e.g. IsDisabled).
func SetOwnerUserResolver(r OwnerUserResolver) {
	ownerUserResolver = r
}

func (l *Share) ownerHasSharePermission() bool {
	if l == nil || l.UserID == 0 {
		return false
	}
	if ownerUserResolver == nil {
		return true
	}
	owner, err := ownerUserResolver(l.UserID)
	if err != nil || owner == nil {
		return false
	}
	return owner.Permissions.Share
}