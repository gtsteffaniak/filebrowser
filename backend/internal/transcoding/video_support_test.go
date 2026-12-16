package transcoding

import (
	"os"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/mediacache"
)

func TestVideoRevisionScopesSessionReuse(t *testing.T) {
	mgr, _ := newTestManager(t, nil)
	in := testInput(t, "u", "/movie.mkv")
	in.UserLimit = 3
	if err := os.WriteFile(in.RealPath, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	original := mustStart(t, mgr, in)
	key, err := mediacache.Stat(in.RealPath)
	if err != nil {
		t.Fatal(err)
	}
	in.CopyVideoRevision = videoRevision(key)
	in.ClientID = "other"
	copySession := mustStart(t, mgr, in)
	if original.ID == copySession.ID || mustStart(t, mgr, in).ID != copySession.ID {
		t.Fatal("session reuse must respect video support")
	}
	in.Profile = ProfileBalanced
	if in.validVideoRevision() != "" {
		t.Fatal("balanced must encode")
	}
	in.Profile = ProfileQuality
	if err := os.WriteFile(in.RealPath, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if in.validVideoRevision() != "" {
		t.Fatal("stale revision accepted")
	}
}
