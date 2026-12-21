package share

import (
	"fmt"

	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

// OwnerUserResolver loads a share owner by stable user id.
type OwnerUserResolver func(userID uint64) (*users.User, error)

var ownerUserResolver OwnerUserResolver

// SetOwnerUserResolver wires owner lookup for computed share access checks (e.g. IsDisabled).
func SetOwnerUserResolver(r OwnerUserResolver) {
	ownerUserResolver = r
}

func (l *Share) resolveShareOwner() (*users.User, error) {
	if l == nil || l.UserID == 0 {
		return nil, fmt.Errorf("missing share owner")
	}
	if ownerUserResolver == nil {
		return nil, liberrors.ErrShareOwnerResolverUnconfigured
	}
	owner, err := ownerUserResolver(l.UserID)
	if err != nil || owner == nil {
		return nil, fmt.Errorf("share owner not found")
	}
	return owner, nil
}
