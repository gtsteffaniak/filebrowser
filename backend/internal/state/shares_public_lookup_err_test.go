package state

import (
	"errors"
	"testing"

	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
)

func TestPublicShareLookupErr(t *testing.T) {
	if got := PublicShareLookupErr(liberrors.ErrShareDisabled); !errors.Is(got, liberrors.ErrShareNotFound) {
		t.Fatalf("disabled share must map to ErrShareNotFound for public, got %v", got)
	}
	if got := PublicShareLookupErr(liberrors.ErrShareNotFound); !errors.Is(got, liberrors.ErrShareNotFound) {
		t.Fatalf("missing share stays ErrShareNotFound, got %v", got)
	}
	if got := PublicShareLookupErr(nil); got != nil {
		t.Fatalf("nil in nil out, got %v", got)
	}
}