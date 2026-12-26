package access_test

import (
	stderrors "errors"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

type failingAccessPersister struct {
	access.SQLPersister
	failSave   bool
	failDelete bool
}

func (p *failingAccessPersister) SaveAccessRule(source, path string, rule *access.AccessRule) error {
	if p.failSave {
		return stderrors.New("simulated save failure")
	}
	return p.SQLPersister.SaveAccessRule(source, path, rule)
}

func (p *failingAccessPersister) DeleteAccessRule(source, path string) error {
	if p.failDelete {
		return stderrors.New("simulated delete failure")
	}
	return p.SQLPersister.DeleteAccessRule(source, path)
}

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

func TestManagedGroupRulesPreserveExistingManualGrant(t *testing.T) {
	setupTestSources()
	s, _, _ := createTestStorageWithSQL(t)
	path := idxPath("/manual-shared")

	if err := s.AllowGroup("mnt/storage", path, "manual-group"); err != nil {
		t.Fatalf("AllowGroup: %v", err)
	}
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", path, "manual-group", access.RuleOriginConfig); err != nil {
		t.Fatalf("EnsureManagedAllowGroup: %v", err)
	}
	rule, ok := s.GetFrontendRules("mnt/storage", path)
	if !ok || len(rule.ManagedGroups) != 0 {
		t.Fatalf("manual grant must not become managed, got %+v ok=%v", rule, ok)
	}

	if _, _, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, nil); err != nil {
		t.Fatalf("ReconcileManagedOrigin: %v", err)
	}
	rule, ok = s.GetFrontendRules("mnt/storage", path)
	if !ok || len(rule.Allow.Groups) != 1 || rule.Allow.Groups[0] != "manual-group" {
		t.Fatalf("manual grant was removed by reconciliation, got %+v ok=%v", rule, ok)
	}

	// A desired mapping that overlaps a manual grant must leave it unmanaged too.
	if _, _, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, []access.ManagedGroupRule{
		{IndexPath: path, Group: "manual-group"},
	}); err != nil {
		t.Fatalf("ReconcileManagedOrigin desired: %v", err)
	}
	rule, _ = s.GetFrontendRules("mnt/storage", path)
	if len(rule.ManagedGroups) != 0 {
		t.Fatalf("reconcile took ownership of manual grant: %+v", rule)
	}
}

func TestManagedGroupRulesFailedSaveIsRetryable(t *testing.T) {
	setupTestSources()
	s, _, sqlStore := createTestStorageWithSQL(t)
	persister := &failingAccessPersister{SQLPersister: sqlStore, failSave: true}
	s.SetSQLStore(persister)

	path := idxPath("/dynamic-retry")
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", path, "org-retry", access.RuleOriginDynamic); err == nil {
		t.Fatal("expected save failure")
	}
	if _, ok := s.GetFrontendRules("mnt/storage", path); ok {
		t.Fatal("failed save must roll back in-memory rule")
	}
	persister.failSave = false
	changed, err := s.EnsureManagedAllowGroup("mnt/storage", path, "org-retry", access.RuleOriginDynamic)
	if err != nil || !changed {
		t.Fatalf("retry failed: changed=%v err=%v", changed, err)
	}
	sqlRules, err := sqlStore.GetAllAccessRules()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sqlRules["mnt/storage"]["/dynamic-retry/"]; !ok {
		t.Fatalf("rule missing from SQL after retry: %+v", sqlRules)
	}

	// Reconcile must also roll back and remain retryable on failure.
	persister.failSave = true
	desired := []access.ManagedGroupRule{{IndexPath: idxPath("/config-retry"), Group: "org-config-retry"}}
	if _, _, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, desired); err == nil {
		t.Fatal("expected reconcile save failure")
	}
	if _, ok := s.GetFrontendRules("mnt/storage", idxPath("/config-retry")); ok {
		t.Fatal("failed reconcile must roll back in-memory rule")
	}
	persister.failSave = false
	added, removed, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, desired)
	if err != nil || added != 1 || removed != 0 {
		t.Fatalf("reconcile retry failed: added=%d removed=%d err=%v", added, removed, err)
	}
}

func TestManagedGroupRulesEmptyRuleDeletionPersisted(t *testing.T) {
	setupTestSources()
	s, _, sqlStore := createTestStorageWithSQL(t)
	path := idxPath("/remove-me")
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", path, "org-remove", access.RuleOriginConfig); err != nil {
		t.Fatal(err)
	}
	added, removed, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, nil)
	if err != nil || added != 0 || removed != 1 {
		t.Fatalf("reconcile: added=%d removed=%d err=%v", added, removed, err)
	}
	sqlRules, err := sqlStore.GetAllAccessRules()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sqlRules["mnt/storage"]["/remove-me/"]; ok {
		t.Fatal("empty rule row remained in SQL after reconciliation")
	}
}

func TestDeleteGroupRejectsManagedGroup(t *testing.T) {
	setupTestSources()
	s, _, _ := createTestStorageWithSQL(t)
	if err := s.SetGroupMembers("org-managed", []string{"alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", idxPath("/managed"), "org-managed", access.RuleOriginConfig); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteGroup("org-managed"); !stderrors.Is(err, access.ErrManagedGroup) {
		t.Fatalf("expected ErrManagedGroup, got %v", err)
	}
	if _, ok := s.GetGroupMembers()["org-managed"]; !ok {
		t.Fatal("managed group must not be deleted")
	}
	if _, ok := s.GetFrontendRules("mnt/storage", idxPath("/managed")); !ok {
		t.Fatal("managed rule must remain")
	}
}
