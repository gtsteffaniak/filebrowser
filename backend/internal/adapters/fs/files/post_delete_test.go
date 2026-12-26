package files

import (
	stderrors "errors"
	"fmt"
	"testing"
)

func TestPostDeleteRefreshErrorPreservesCause(t *testing.T) {
	cause := stderrors.New("index unavailable")
	err := fmt.Errorf("%w: %w", ErrPostDeleteRefresh, cause)
	if !IsPostDeleteRefreshError(err) {
		t.Fatal("expected post-delete refresh error classification")
	}
	if !stderrors.Is(err, cause) {
		t.Fatal("expected original refresh error to remain wrapped")
	}
}
