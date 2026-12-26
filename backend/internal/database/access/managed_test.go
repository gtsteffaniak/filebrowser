package access_test

import (
	"encoding/json"
	stderrors "errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

type failingAccessPersister struct {
	access.SQLPersister
	failSave         bool
	failDelete       bool
	failSaveOnPath   string
	failDeleteOnPath string
}

func (p *failingAccessPersister) SaveAccessRule(source, path string, rule *access.AccessRule) error {
	if p.failSave || (p.failSaveOnPath != "" && path == p.failSaveOnPath) {
		return stderrors.New("simulated save failure")
	}
	return p.SQLPersister.SaveAccessRule(source, path, rule)
}

func (p *failingAccessPersister) DeleteAccessRule(source, path string) error {
	if p.failDelete || (p.failDeleteOnPath != "" && path == p.failDeleteOnPath) {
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
	s, _, sqlStore := createTestStorageWithSQL(t)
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
	sqlGroups, err := sqlStore.GetAllGroups()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sqlGroups["org-managed"]; !ok {
		t.Fatal("managed group row must remain in SQL")
	}
	sqlRules, err := sqlStore.GetAllAccessRules()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sqlRules["mnt/storage"]["/managed/"]; !ok {
		t.Fatal("managed rule row must remain in SQL")
	}
}

func TestReconcileManagedOriginRollsBackEarlierSQLWrites(t *testing.T) {
	setupTestSources()
	s, _, sqlStore := createTestStorageWithSQL(t)
	persister := &failingAccessPersister{SQLPersister: sqlStore}
	s.SetSQLStore(persister)

	initial := []access.ManagedGroupRule{
		{IndexPath: idxPath("/a"), Group: "org-a"},
		{IndexPath: idxPath("/z"), Group: "org-z"},
	}
	if _, _, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, initial); err != nil {
		t.Fatal(err)
	}
	beforeRules, err := sqlStore.GetAllAccessRules()
	if err != nil {
		t.Fatal(err)
	}

	// First key (/a/) saves successfully; second key (/z/) fails.
	persister.failSaveOnPath = "/z/"
	updated := []access.ManagedGroupRule{
		{IndexPath: idxPath("/a"), Group: "org-a2"},
		{IndexPath: idxPath("/z"), Group: "org-z2"},
	}
	if _, _, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, updated); err == nil {
		t.Fatal("expected reconcile failure on second SQL save")
	}
	afterRules, err := sqlStore.GetAllAccessRules()
	if err != nil {
		t.Fatal(err)
	}
	assertRulesEqual(t, beforeRules, afterRules)
	memoryA, _ := s.GetFrontendRules("mnt/storage", idxPath("/a"))
	memoryZ, _ := s.GetFrontendRules("mnt/storage", idxPath("/z"))
	if len(memoryA.ManagedGroups) != 1 || memoryA.ManagedGroups[0] != "org-a" || len(memoryZ.ManagedGroups) != 1 || memoryZ.ManagedGroups[0] != "org-z" {
		t.Fatalf("memory rules not restored: a=%+v z=%+v", memoryA, memoryZ)
	}

	persister.failSaveOnPath = ""
	if _, _, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, updated); err != nil {
		t.Fatalf("reconcile retry failed: %v", err)
	}
	retryA, _ := s.GetFrontendRules("mnt/storage", idxPath("/a"))
	if len(retryA.ManagedGroups) != 1 || retryA.ManagedGroups[0] != "org-a2" {
		t.Fatalf("retry did not apply updated rule: %+v", retryA)
	}
}

func TestManagedRuleGuardsInsideStorageMutations(t *testing.T) {
	setupTestSources()
	s, _, _ := createTestStorageWithSQL(t)
	managed := idxPath("/parent/child")
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", managed, "org-managed", access.RuleOriginConfig); err != nil {
		t.Fatal(err)
	}
	if err := s.AllowGroup("mnt/storage", idxPath("/manual"), "manual"); err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		name string
		err  error
	}{
		{"AllowUser", s.AllowUser("mnt/storage", managed, "bob")},
		{"AllowGroup", s.AllowGroup("mnt/storage", managed, "other")},
		{"DenyUser", s.DenyUser("mnt/storage", managed, "bob")},
		{"DenyGroup", s.DenyGroup("mnt/storage", managed, "other")},
		{"DenyAll", s.DenyAll("mnt/storage", managed)},
	}
	for _, check := range checks {
		if !stderrors.Is(check.err, access.ErrManagedRule) {
			t.Fatalf("%s: expected ErrManagedRule, got %v", check.name, check.err)
		}
	}
	if _, err := s.RemoveAllowUser("mnt/storage", managed, "bob"); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("RemoveAllowUser: %v", err)
	}
	if _, err := s.RemoveAllowGroup("mnt/storage", managed, "org-managed"); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("RemoveAllowGroup: %v", err)
	}
	if _, err := s.RemoveDenyUser("mnt/storage", managed, "bob"); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("RemoveDenyUser: %v", err)
	}
	if _, err := s.RemoveDenyGroup("mnt/storage", managed, "other"); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("RemoveDenyGroup: %v", err)
	}
	if _, err := s.RemoveDenyAll("mnt/storage", managed); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("RemoveDenyAll: %v", err)
	}
	if _, err := s.RemoveUserCascade("mnt/storage", idxPath("/parent"), "bob", true); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("RemoveUserCascade: %v", err)
	}
	if _, err := s.RemoveGroupCascade("mnt/storage", idxPath("/parent"), "org-managed", true); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("RemoveGroupCascade: %v", err)
	}
	if err := s.UpdateRulePath("mnt/storage", managed, idxPath("/moved")); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("UpdateRulePath from managed: %v", err)
	}
	if err := s.UpdateRulePath("mnt/storage", idxPath("/manual"), managed); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("UpdateRulePath into managed: %v", err)
	}
	if _, ok := s.GetFrontendRules("mnt/storage", managed); !ok {
		t.Fatal("managed rule must remain after rejected mutations")
	}
}

func TestReconcileManagedOriginRollsBackEarlierSQLDeletes(t *testing.T) {
	setupTestSources()
	s, _, sqlStore := createTestStorageWithSQL(t)
	persister := &failingAccessPersister{SQLPersister: sqlStore}
	s.SetSQLStore(persister)

	initial := []access.ManagedGroupRule{
		{IndexPath: idxPath("/a"), Group: "org-a"},
		{IndexPath: idxPath("/b"), Group: "org-b"},
		{IndexPath: idxPath("/keep"), Group: "org-keep"},
	}
	if _, _, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, initial); err != nil {
		t.Fatal(err)
	}
	beforeRules, err := sqlStore.GetAllAccessRules()
	if err != nil {
		t.Fatal(err)
	}

	// /a/ and /b/ deletions persist first, then saving /new/ fails.
	persister.failSaveOnPath = "/new/"
	updated := []access.ManagedGroupRule{
		{IndexPath: idxPath("/keep"), Group: "org-keep"},
		{IndexPath: idxPath("/new"), Group: "org-new"},
	}
	if _, _, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, updated); err == nil {
		t.Fatal("expected reconcile failure on later SQL save")
	}
	afterRules, err := sqlStore.GetAllAccessRules()
	if err != nil {
		t.Fatal(err)
	}
	assertRulesEqual(t, beforeRules, afterRules)
	for _, path := range []string{"/a", "/b"} {
		if _, ok := s.GetFrontendRules("mnt/storage", idxPath(path)); !ok {
			t.Fatalf("memory rule %s missing after rollback", path)
		}
	}

	persister.failSaveOnPath = ""
	if _, _, err := s.ReconcileManagedOrigin("mnt/storage", access.RuleOriginConfig, updated); err != nil {
		t.Fatalf("reconcile retry failed: %v", err)
	}
	for _, path := range []string{"/a", "/b"} {
		if _, ok := s.GetFrontendRules("mnt/storage", idxPath(path)); ok {
			t.Fatalf("retry did not remove stale rule %s", path)
		}
	}
	ruleNew, ok := s.GetFrontendRules("mnt/storage", idxPath("/new"))
	if !ok || len(ruleNew.ManagedGroups) != 1 || ruleNew.ManagedGroups[0] != "org-new" {
		t.Fatalf("retry did not add new rule: %+v ok=%v", ruleNew, ok)
	}
}

func TestEnsureDynamicGroupGrantRejectsExistingOtherGroup(t *testing.T) {
	setupTestSources()
	s, _, _ := createTestStorageWithSQL(t)
	path := idxPath("/shared")

	if err := s.AllowGroup("mnt/storage", path, "manual-group"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", path, "org-dynamic", access.RuleOriginDynamic); !stderrors.Is(err, access.ErrManagedGroupConflict) {
		t.Fatalf("expected ErrManagedGroupConflict, got %v", err)
	}
	rule, ok := s.GetFrontendRules("mnt/storage", path)
	if !ok || len(rule.Allow.Groups) != 1 || rule.Allow.Groups[0] != "manual-group" || len(rule.ManagedGroups) != 0 {
		t.Fatalf("existing manual grant changed on conflict: %+v ok=%v", rule, ok)
	}

	// The same dynamic group remains idempotent on a clean path.
	dynamicPath := idxPath("/dynamic")
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", dynamicPath, "org-dynamic", access.RuleOriginDynamic); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", dynamicPath, "org-dynamic", access.RuleOriginDynamic); err != nil {
		t.Fatalf("idempotent dynamic grant failed: %v", err)
	}
}

func TestManagedRuleGuardsLeaveManualAndManagedRulesIntact(t *testing.T) {
	setupTestSources()
	s, _, _ := createTestStorageWithSQL(t)
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", idxPath("/parent/child"), "org-managed", access.RuleOriginConfig); err != nil {
		t.Fatal(err)
	}
	if err := s.AllowGroup("mnt/storage", idxPath("/manual"), "manual-group"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateRulePath("mnt/storage", idxPath("/manual"), idxPath("/parent/child")); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("UpdateRulePath into managed: %v", err)
	}
	manual, ok := s.GetFrontendRules("mnt/storage", idxPath("/manual"))
	if !ok || len(manual.Allow.Groups) != 1 || manual.Allow.Groups[0] != "manual-group" {
		t.Fatalf("source manual rule changed after rejected move: %+v ok=%v", manual, ok)
	}
	before, _ := s.GetFrontendRules("mnt/storage", idxPath("/parent/child"))
	if _, err := s.RemoveGroupCascade("mnt/storage", idxPath("/parent"), "org-managed", true); !stderrors.Is(err, access.ErrManagedRule) {
		t.Fatalf("RemoveGroupCascade: %v", err)
	}
	after, ok := s.GetFrontendRules("mnt/storage", idxPath("/parent/child"))
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatalf("managed rule changed after rejected cascade: before=%+v after=%+v ok=%v", before, after, ok)
	}
}

type normalizedRule struct {
	DenyAll     bool     `json:"denyAll,omitempty"`
	DenyUsers   []string `json:"denyUsers,omitempty"`
	DenyGroups  []string `json:"denyGroups,omitempty"`
	AllowUsers  []string `json:"allowUsers,omitempty"`
	AllowGroups []string `json:"allowGroups,omitempty"`
	Managed     []string `json:"managed,omitempty"`
}

func normalizeRule(rule *access.AccessRule) normalizedRule {
	if rule == nil {
		return normalizedRule{}
	}
	out := normalizedRule{DenyAll: rule.DenyAll}
	out.DenyUsers = sortedSet(rule.Deny.Users)
	out.DenyGroups = sortedSet(rule.Deny.Groups)
	out.AllowUsers = sortedSet(rule.Allow.Users)
	out.AllowGroups = sortedSet(rule.Allow.Groups)
	for group, origin := range rule.ManagedGroups {
		out.Managed = append(out.Managed, group+"="+origin)
	}
	sort.Strings(out.Managed)
	return out
}

func sortedSet(set access.StringSet) []string {
	if len(set) == 0 {
		return nil
	}
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func assertRulesEqual(t *testing.T, want, got access.SourceRuleMap) {
	t.Helper()
	normalize := func(rules access.SourceRuleMap) map[string]map[string]normalizedRule {
		out := make(map[string]map[string]normalizedRule, len(rules))
		for source, byPath := range rules {
			out[source] = make(map[string]normalizedRule, len(byPath))
			for path, rule := range byPath {
				out[source][path] = normalizeRule(rule)
			}
		}
		return out
	}
	wantJSON, err := json.Marshal(normalize(want))
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, err := json.Marshal(normalize(got))
	if err != nil {
		t.Fatal(err)
	}
	if string(wantJSON) != string(gotJSON) {
		t.Fatalf("SQL rules mismatch:\nwant=%s\ngot =%s", wantJSON, gotJSON)
	}
}

func TestManagedRuleGuardsConcurrentWithProvisioning(t *testing.T) {
	setupTestSources()
	s, _, _ := createTestStorageWithSQL(t)
	for i := 0; i < 50; i++ {
		path := idxPath(fmt.Sprintf("/race-%02d", i))
		start := make(chan struct{})
		var wg sync.WaitGroup
		var manualErr, dynamicErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			manualErr = s.AllowGroup("mnt/storage", path, "manual-race")
		}()
		go func() {
			defer wg.Done()
			<-start
			_, dynamicErr = s.EnsureManagedAllowGroup("mnt/storage", path, "org-race", access.RuleOriginDynamic)
		}()
		close(start)
		wg.Wait()

		rule, ok := s.GetFrontendRules("mnt/storage", path)
		if !ok {
			t.Fatalf("path %s: expected winning rule", path)
		}
		if manualErr == nil && dynamicErr == nil {
			// A manual allow first may be accepted idempotently? dynamic must conflict.
			t.Fatalf("path %s: both concurrent grants succeeded: rule=%+v", path, rule)
		}
		switch {
		case manualErr == nil:
			if !stderrors.Is(dynamicErr, access.ErrManagedGroupConflict) {
				t.Fatalf("path %s: expected dynamic conflict after manual grant, got %v", path, dynamicErr)
			}
			if len(rule.Allow.Groups) != 1 || len(rule.ManagedGroups) != 0 {
				t.Fatalf("path %s: manual-only rule expected, got %+v", path, rule)
			}
		default:
			if !stderrors.Is(manualErr, access.ErrManagedRule) {
				t.Fatalf("path %s: expected manual guard error after dynamic grant, got %v", path, manualErr)
			}
			if len(rule.ManagedGroups) != 1 || rule.ManagedGroups[0] != "org-race" || len(rule.Allow.Groups) != 1 {
				t.Fatalf("path %s: dynamic-only rule expected, got %+v", path, rule)
			}
		}
	}
}

func TestManagedGroupOriginsAtReturnsCopy(t *testing.T) {
	setupTestSources()
	s, _, _ := createTestStorageWithSQL(t)
	path := idxPath("/origins")
	if _, err := s.EnsureManagedAllowGroup("mnt/storage", path, "org-origin", access.RuleOriginDynamic); err != nil {
		t.Fatal(err)
	}
	origins := s.ManagedGroupOriginsAt("mnt/storage", path)
	if len(origins) != 1 || origins["org-origin"] != access.RuleOriginDynamic {
		t.Fatalf("unexpected origins: %v", origins)
	}
	origins["org-origin"] = "tampered"
	origins["new"] = "config"
	again := s.ManagedGroupOriginsAt("mnt/storage", path)
	if len(again) != 1 || again["org-origin"] != access.RuleOriginDynamic {
		t.Fatalf("ManagedGroupOriginsAt must return a copy, got %v", again)
	}
}
