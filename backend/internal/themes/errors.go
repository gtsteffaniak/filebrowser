package themes

import "errors"

var (
	ErrNotFound       = errors.New("theme not found")
	ErrNameConflict   = errors.New("theme name already exists")
	ErrQuota          = errors.New("theme quota exceeded")
	ErrBudget         = errors.New("theme storage budget exceeded")
	ErrTooLarge       = errors.New("theme is too large")
	ErrInvalidCSS     = errors.New("theme CSS is invalid")
	ErrStaleRevision  = errors.New("theme revision conflict")
	ErrDisabled       = errors.New("personal theming is disabled")
	ErrSystemInUse    = errors.New("system theme is in use")
	ErrForbidden      = errors.New("theme operation not allowed")
	ErrInvalidName    = errors.New("invalid theme name")
	ErrCorrupt        = errors.New("theme data is corrupt")
)
