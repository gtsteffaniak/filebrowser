package access

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
)

func testPolicy() *PolicySnapshot {
	p := &PolicySnapshot{
		Sources: []AccessSource{
			{ID: "src-classes", CanonicalPath: "/srv/classes", DisplayName: "Classes", Active: true},
			{ID: "src-files", CanonicalPath: "/srv/files", DisplayName: "Files", Active: true},
		},
		Groups: []AccessGroup{
			{ID: "g-teachers", Name: "teachers", Origin: OriginOIDC, ProviderID: "school", ExternalKey: "teachers"},
			{ID: "g-alice", Name: "alice_team", Origin: OriginLocal},
			{ID: "g-catalog", Name: "catalog", Origin: OriginLocal},
			{ID: "g-internal", Name: "internal", Origin: OriginLDAP, ProviderID: "staff", ExternalKey: "cn=internal,ou=groups,dc=example,dc=com"},
		},
		Memberships: []AccessMembership{
			{UserID: "1", GroupID: "g-teachers", Provenance: OriginOIDC},
			{UserID: "2", GroupID: "g-teachers", Provenance: OriginOIDC},
			{UserID: "1", GroupID: "g-alice", Provenance: OriginLocal},
			{UserID: "3", GroupID: "g-catalog", Provenance: OriginLocal},
			{UserID: "4", GroupID: "g-internal", Provenance: OriginLDAP},
		},
		Bindings: []AccessBinding{
			{ID: "b1", SourceID: "src-classes", GroupID: "g-teachers", RootTemplate: "/", Actions: FileActions{Read: true}},
			{ID: "b2", SourceID: "src-classes", GroupID: "g-alice", RootTemplate: "/", Actions: FileActions{}},
			{ID: "b3", SourceID: "src-classes", GroupID: "g-catalog", RootTemplate: "/", Actions: FileActions{}},
			{ID: "b4", SourceID: "src-files", GroupID: "g-internal", RootTemplate: "/", Actions: FileActions{Read: true}},
		},
		Overrides: []AccessOverride{
			{
				SourceID: "src-classes", Path: "/classes/alice/", PrincipalKind: PrincipalGroup, PrincipalID: "g-alice",
				Actions: ActionOverride{Read: ChoiceAllow, Create: ChoiceAllow, Modify: ChoiceAllow, Delete: ChoiceAllow},
			},
		},
	}
	p.Index()
	return p
}

func alwaysVisible(string, utils.IndexPath, string) bool { return true }

func TestDecide_AliceVsAlice2(t *testing.T) {
	p := testPolicy()
	alicePath := utils.IndexPathFromNormalized("/classes/alice", true)
	alice2 := utils.IndexPathFromNormalized("/classes/alice2", true)

	alice := p.Decide("1", "alice", "/srv/classes", alicePath, alwaysVisible)
	if !alice.OK || !alice.Actions.Create || !alice.Actions.Read {
		t.Fatalf("alice at /classes/alice: %+v", alice)
	}
	bob := p.Decide("2", "bob", "/srv/classes", alicePath, alwaysVisible)
	if !bob.OK || bob.Actions.Create || !bob.Actions.Read {
		t.Fatalf("bob at /classes/alice should read-only: %+v", bob)
	}
	aliceSib := p.Decide("1", "alice", "/srv/classes", alice2, alwaysVisible)
	if !aliceSib.OK || aliceSib.Actions.Create {
		t.Fatalf("alice at alice2 should not write: %+v", aliceSib)
	}
}

func TestDecide_BrowseOnlyPat(t *testing.T) {
	p := testPolicy()
	d := p.Decide("3", "pat", "/srv/classes", utils.IndexPathFromNormalized("/", true), alwaysVisible)
	if !d.OK || d.Actions.Read || d.Actions.Download {
		t.Fatalf("pat should browse only: %+v", d)
	}
}

func TestDecide_UnionGroupActions(t *testing.T) {
	p := &PolicySnapshot{
		Sources: []AccessSource{
			{ID: "src-files", CanonicalPath: "/srv/files", DisplayName: "Files", Active: true},
		},
		Groups: []AccessGroup{
			{ID: "g-read", Name: "readers", Origin: OriginLocal},
			{ID: "g-write", Name: "writers", Origin: OriginLocal},
		},
		Memberships: []AccessMembership{
			{UserID: "1", GroupID: "g-read", Provenance: OriginLocal},
			{UserID: "1", GroupID: "g-write", Provenance: OriginLocal},
		},
		Bindings: []AccessBinding{
			{ID: "b-read", SourceID: "src-files", GroupID: "g-read", RootTemplate: "/", Actions: FileActions{Read: true}},
			{ID: "b-write", SourceID: "src-files", GroupID: "g-write", RootTemplate: "/", Actions: FileActions{Modify: true}},
		},
	}
	p.Index()
	d := p.Decide("1", "alice", "/srv/files", utils.IndexPathFromNormalized("/", true), alwaysVisible)
	if !d.OK || !d.Actions.Read || !d.Actions.Modify {
		t.Fatalf("same-depth group actions should union: %+v", d)
	}
}

func TestDecide_NoGroupNoSource(t *testing.T) {
	p := testPolicy()
	d := p.Decide("99", "nobody", "/srv/classes", utils.IndexPathFromNormalized("/", true), alwaysVisible)
	if d.OK {
		t.Fatalf("unassigned user must be denied: %+v", d)
	}
}

func TestDecide_VisibilityDeny(t *testing.T) {
	p := testPolicy()
	vis := func(string, utils.IndexPath, string) bool { return false }
	d := p.Decide("2", "bob", "/srv/classes", utils.IndexPathFromNormalized("/secret", true), vis)
	if d.OK {
		t.Fatalf("hidden path must deny: %+v", d)
	}
}

func TestDecide_NilPolicyDenies(t *testing.T) {
	var p *PolicySnapshot
	d := p.Decide("1", "alice", "/srv/classes", utils.IndexPathFromNormalized("/", true), alwaysVisible)
	if d.OK {
		t.Fatal("nil policy must deny")
	}
}

func TestRestrictScope_JsonTightensButDoesNotExpand(t *testing.T) {
	if got := RestrictScope("/home/alice", []string{"/"}); got != "/home/alice" {
		t.Fatalf("json under binding root: %q", got)
	}
	if got := RestrictScope("/", []string{"/projects"}); got != "/projects" {
		t.Fatalf("json must not expand past binding: %q", got)
	}
	if got := RestrictScope("", []string{"/a", "/"}); got != "/" {
		t.Fatalf("widest root when json empty: %q", got)
	}
	if got := RestrictScope("/projects", []string{"/homes"}); got != "" {
		t.Fatalf("disjoint restriction must deny, got %q", got)
	}
}

func TestResolveEffectiveScope_CreateUserDirHome(t *testing.T) {
	if got := ResolveEffectiveScope([]string{"/"}, "", "/homes/alice", true); got != "/homes/alice" {
		t.Fatalf("home under /: %q", got)
	}
	if got := ResolveEffectiveScope([]string{"/"}, "/homes/alice/work", "/homes/alice", true); got != "/homes/alice/work" {
		t.Fatalf("narrower frozen under home: %q", got)
	}
	if got := ResolveEffectiveScope([]string{"/"}, "/projects", "/homes/alice", true); got != "" {
		t.Fatalf("disjoint frozen and home must deny, got %q", got)
	}
	if got := ResolveEffectiveScope([]string{"/projects"}, "", "/homes/alice", true); got != "" {
		t.Fatalf("home outside binding must deny, got %q", got)
	}
}

func TestDecide_IgnoresOtherSourceBindings(t *testing.T) {
	p := testPolicy()
	for i := 0; i < 50; i++ {
		p.Bindings = append(p.Bindings, AccessBinding{
			ID:           "noise-" + string(rune('a'+(i%26))),
			SourceID:     "src-files",
			GroupID:      "g-internal",
			RootTemplate: "/",
			Actions:      FileActions{Read: true},
		})
	}
	p.Index()
	d := p.Decide("3", "pat", "/srv/classes", utils.IndexPathFromNormalized("/", true), alwaysVisible)
	if !d.OK || d.Actions.Read {
		t.Fatalf("catalog user on classes should still browse-only: %+v", d)
	}
}

func TestBoundSources(t *testing.T) {
	p := testPolicy()
	got := p.BoundSources("4")
	if len(got) != 1 || got[0] != "/srv/files" {
		t.Fatalf("internal member sources: %v", got)
	}
	if len(p.BoundSources("99")) != 0 {
		t.Fatal("nobody should have sources")
	}
}

func TestPathUnderRoot(t *testing.T) {
	root := utils.IndexPathFromNormalized("/classes/alice", true)
	child := utils.IndexPathFromNormalized("/classes/alice/hw", false)
	sib := utils.IndexPathFromNormalized("/classes/alice2", true)
	if !utils.PathUnderRoot(child, root) {
		t.Fatal("child should be under root")
	}
	if utils.PathUnderRoot(sib, root) {
		t.Fatal("alice2 must not match alice prefix")
	}
	mixed := utils.IndexPathFromNormalized("/Classes/ALICE/hw", false)
	if !utils.PathUnderRoot(mixed, root) {
		t.Fatal("logical matching is case-insensitive")
	}
}
