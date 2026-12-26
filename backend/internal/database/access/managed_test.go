package access_test

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestManagedGroupRulesReconcilePreservesManualAndDynamic(t *testing.T) {
	setupTestSources()
	s, userStore, _ := createTestStorageWithSQL(t)
	createTestUser(t, userStore, "alice")
	createTestUser(t, userStore, "bob")

	if _, err := s.EnsureManagedAllowGroup("mnt/storage", idxPath("/AStA - Allgemein"), "org-asta", access.RuleOriginConfig); err != nil {
		t.Fatalf("EnsureManagedAllowGroup: %v", err)
	}
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", idxPath("/dynamic-org"), "org-dynamic", access.RuleOriginDynamic); err != nil {
		t.Fatalf("EnsureManagedAllowGroup dynamic: %v", err)
	}
	if err := s.AllowGroup("mnt/storage", idxPath("/manual"), "manual-group"); err != nil {
		t.Fatalf("AllowGroup manual: %v", err)
	}

	managedRule, ok := s.GetFrontendRules("mnt/storage", idxPath("/AStA - Allgemein"))
	if !ok || len(managedRule.ManagedGroups) != 1 || managedRule.ManagedGroups[0] != "org-asta" {
		t.Fatalf("expected managedGroups metadata on /AStA - Allgemein, got %+v ok=%v", managedRule, ok)
	}

	// Rename mapping: old config-managed group is removed, dynamic and manual survive.
	added, removed, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, []access.ManagedGroupRule{
		{IndexPath: idxPath("/AStA - Referat IT"), Group: "org-asta-it"},
	})
	if err != nil {
		t.Fatalf("ReconcileManagedOrigin: %v", err)
	}
	if added != 1 || removed != 1 {
		t.Fatalf("expected added=1 removed=1, got added=%d removed=%d", added, removed)
	}

	if _, ok := s.GetFrontendRules("mnt/storage", idxPath("/AStA - Allgemein")); ok {
		t.Fatal("stale config-managed rule was not removed")
	}
	if _, ok := s.GetFrontendRules("mnt/storage", idxPath("/AStA - Referat IT")); !ok {
		t.Fatal("new config-managed rule was not created")
	}
	if _, ok := s.GetFrontendRules("mnt/storage", idxPath("/dynamic-org")); !ok {
		t.Fatal("dynamic rule was removed by config reconciliation")
	}
	if _, ok := s.GetFrontendRules("mnt/storage", idxPath("/manual")); !ok {
		t.Fatal("manual rule was removed by config reconciliation")
	}

	// Re-running reconciliation is idempotent and clears stale rules only.
	added, removed, err = s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, []access.ManagedGroupRule{
		{IndexPath: idxPath("/AStA - Referat IT"), Group: "org-asta-it"},
	})
	if err != nil || added != 0 || removed != 0 {
		t.Fatalf("expected idempotent reconcile, got added=%d removed=%d err=%v", added, removed, err)
	}
}

func TestManagedGroupRulesDenyByDefaultIsolation(t *testing.T) {
	saved := settings.Config
	t.Cleanup(func() { settings.Config = saved })

	setupTestSources()
	storageSource := settings.Config.Server.SourceMap["mnt/storage"]
	storageSource.Config.DenyByDefault = true

	s, userStore, _ := createTestStorageWithSQL(t)
	createTestUser(t, userStore, "asta")
	createTestUser(t, userStore, "stupa")

	if err := s.SyncUserGroups("asta", []string{"org-asta", "org-asta-it"}); err != nil {
		t.Fatalf("SyncUserGroups asta: %v", err)
	}
	if err := s.SyncUserGroups("stupa", []string{"org-stupa"}); err != nil {
		t.Fatalf("SyncUserGroups stupa: %v", err)
	}
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", idxPath("/AStA - Allgemein"), "org-asta", access.RuleOriginConfig); err != nil {
		t.Fatalf("allow org-asta: %v", err)
	}
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", idxPath("/AStA - Referat IT"), "org-asta-it", access.RuleOriginConfig); err != nil {
		t.Fatalf("allow org-asta-it: %v", err)
	}
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", idxPath("/StuPa - Allgemein"), "org-stupa", access.RuleOriginConfig); err != nil {
		t.Fatalf("allow org-stupa: %v", err)
	}

	if !s.Permitted("mnt/storage", idxPath("/AStA - Allgemein"), "asta") {
		t.Fatal("asta should access mapped folder")
	}
	if !s.Permitted("mnt/storage", idxPath("/AStA - Referat IT"), "asta") {
		t.Fatal("asta should access second mapped folder")
	}
	if !s.Permitted("mnt/storage", idxPath("/AStA - Referat IT/nested/file.txt"), "asta") {
		t.Fatal("member should inherit access to nested paths")
	}
	if s.Permitted("mnt/storage", idxPath("/StuPa - Allgemein"), "asta") {
		t.Fatal("asta must not access sibling StuPa folder")
	}
	if s.Permitted("mnt/storage", idxPath("/StuPa - Allgemein/nested/file.txt"), "asta") {
		t.Fatal("asta must not access nested sibling paths")
	}
	if !s.Permitted("mnt/storage", idxPath("/StuPa - Allgemein"), "stupa") {
		t.Fatal("stupa should access its own folder")
	}
	if s.Permitted("mnt/storage", idxPath("/AStA - Referat IT"), "stupa") {
		t.Fatal("stupa must not access AStA folder")
	}
}
