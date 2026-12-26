package access

import (
	stderrors "errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-cache/cache"
	"github.com/gtsteffaniak/go-logger/logger"
)

var (
	accessCache     = cache.NewCache[string](1 * time.Minute)                        // for accessChangedKey
	versionCache    = cache.NewCache[int](1 * time.Minute)                           // for version keys
	permissionCache = cache.NewCache[bool](1 * time.Minute)                          // for permission keys
	rulesCache      = cache.NewCache[map[string]FrontendAccessRule](1 * time.Minute) // for rules
)

const accessChangedKey = "newRule:"

type RuleMap map[string]*AccessRule
type SourceRuleMap map[string]RuleMap

type StringSet map[string]struct{}

// RuleSet groups users and groups for allow/deny lists.
type RuleSet struct {
	Users  StringSet
	Groups StringSet
}

const (
	// RuleOriginConfig marks allow rules declared in config.yaml groupFolders.mappings.
	RuleOriginConfig = "config"
	// RuleOriginDynamic marks allow rules created from OIDC claims on login.
	RuleOriginDynamic = "dynamic"
)

// AccessRule defines allow/deny lists for a path.
type AccessRule struct {
	DenyAll bool `json:"denyAll,omitempty"`
	Deny    RuleSet
	Allow   RuleSet
	// ManagedGroups maps a group name to its management origin ("config" or
	// "dynamic"). Managed entries are reconciled from configuration and are
	// read-only in the admin API.
	ManagedGroups map[string]string `json:"managedGroups,omitempty"`
}

type FrontendRuleSet struct {
	Users  []string `json:"users"`
	Groups []string `json:"groups"`
}

type FrontendAccessRule struct {
	DenyAll           bool            `json:"denyAll,omitempty"`
	Deny              FrontendRuleSet `json:"deny"`
	Allow             FrontendRuleSet `json:"allow"`
	ManagedGroups     []string        `json:"managedGroups,omitempty"`
	SourceDenyDefault bool            `json:"sourceDenyDefault"`
	PathExists        bool            `json:"pathExists"`
}

func frontendManagedGroups(rule *AccessRule) []string {
	if rule == nil || len(rule.ManagedGroups) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(rule.ManagedGroups))
}

// GroupMap maps group names to a set of usernames.
type GroupMap map[string]StringSet

// HashedTokenInfo describes a registered bearer token owner and type.
type HashedTokenInfo struct {
	UserID    uint64
	IsSession bool
	// ExpiresAt is the token's exp claim as unix time; 0 means no expiry (e.g.
	// non-JWT strings or rows persisted before expiry tracking).
	ExpiresAt int64
}

// BearerTokenGrace is how long a bearer token may still resolve after session
// rotation or after its JWT exp (e.g. share-ACL identity). In-flight requests
// still carrying the previous cookie must not 401 during rotation.
const BearerTokenGrace = 2 * time.Minute

const retainedApiTokenRevocation int64 = -1

// TokenExpiryUnix extracts the exp claim of a bearer JWT without verifying the
// signature; the value is only used for expiry bookkeeping and tokens are
// verified on the auth path. Returns 0 for non-JWT strings or tokens without
// an expiry claim.
func TokenExpiryUnix(tokenString string) int64 {
	claims := jwt.MapClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(tokenString, claims); err != nil {
		return 0
	}
	exp, ok := claims["exp"].(float64)
	if !ok {
		return 0
	}
	return int64(exp)
}

// TokenExpiredPastGrace reports whether a token expiry is older than the
// resolution grace window. expiresAt == 0 (unknown/none) never expires.
func TokenExpiredPastGrace(expiresAt int64, now time.Time) bool {
	return expiresAt != 0 && now.After(time.Unix(expiresAt, 0).Add(BearerTokenGrace))
}

// Storage manages access rules and group membership.
type Storage struct {
	mux           sync.RWMutex
	AllRules      SourceRuleMap              // AllRules[sourcePath][indexPath] - in-memory authoritative state
	Groups        GroupMap                   // key: group name, value: set of usernames - in-memory authoritative state
	RevokedTokens map[string]int64           // token hash → revocation unix time (0 = immediate, -1 = retained API token)
	HashedTokens  map[string]HashedTokenInfo // maps token hash → owner/type - in-memory authoritative state
	Users         *users.Storage             // Reference to users storage
	sqlStore      SQLPersister               // SQL store for persistence
}

// RuleKey identifies one access_rules row.
type RuleKey struct {
	Source string
	Path   string
}

// RuleUpsert is an access_rules row to insert or replace.
type RuleUpsert struct {
	RuleKey
	Rule *AccessRule
}

// SQLPersister interface for SQL persistence operations
type SQLPersister interface {
	SaveAccessRule(source, path string, rule *AccessRule) error
	DeleteAccessRule(source, path string) error
	MigrateAccessRulePathsLowercase(source string, oldPaths []string, newRules RuleMap) error
	AccessRulesLowercaseMigrated() (bool, error)
	SetAccessRulesLowercaseMigrated() error
	SaveGroup(name string, members StringSet) error
	DeleteGroup(name string) error
	DeleteGroupWithRules(name string, save []RuleUpsert, remove []RuleKey) error
	SaveRevokedToken(tokenHash string, revokedAt int64) error
	PersistImmediateTokenRevocation(tokenHash string, revokedAt int64) error
	PersistTokenRetirement(tokenHash string, revokedAt int64, pruned []string) error
	DeleteRevokedToken(tokenHash string) error
	SaveHashedToken(tokenHash string, userID uint64, isSession bool, expiresAt int64) error
	DeleteHashedToken(tokenHash string) error
	DeleteHashedTokensByUserID(userID uint64) error
}

// SetSQLStore sets the SQL store for persistence operations
func (s *Storage) SetSQLStore(sqlStore SQLPersister) {
	s.sqlStore = sqlStore
}

// Flush is a no-op; access rule and group updates already write through sqlStore when configured.
func (s *Storage) Flush() error {
	return nil
}

// persistGroupSQLNL upserts or deletes one groups row to match in-memory state.
// Caller must hold s.mux. If the group is absent from s.Groups, it is deleted from SQL.
func (s *Storage) persistGroupSQLNL(groupname string) error {
	if s.sqlStore == nil {
		return nil
	}
	members, ok := s.Groups[groupname]
	if !ok {
		if err := s.sqlStore.DeleteGroup(groupname); err != nil {
			return fmt.Errorf("failed to delete group %q from sql: %w", groupname, err)
		}
		return nil
	}
	if err := s.sqlStore.SaveGroup(groupname, members); err != nil {
		return fmt.Errorf("failed to save group %q: %w", groupname, err)
	}
	return nil
}

// ensureGroupExistsNL creates an empty in-memory group if missing and write-through persists it.
// Caller must hold s.mux.
func (s *Storage) ensureGroupExistsNL(groupname string) error {
	if _, ok := s.Groups[groupname]; ok {
		return nil
	}
	s.Groups[groupname] = make(StringSet)
	if err := s.persistGroupSQLNL(groupname); err != nil {
		delete(s.Groups, groupname)
		return err
	}
	return nil
}

// NewStorage creates a new Storage instance.
func NewStorage(usersStore *users.Storage) *Storage {
	var s = &Storage{
		AllRules:      make(SourceRuleMap),
		Groups:        make(GroupMap),
		RevokedTokens: make(map[string]int64),
		HashedTokens:  make(map[string]HashedTokenInfo),
		Users:         usersStore,
	}
	return s
}

// ClearCache clears the access cache (useful for testing)
func ClearCache() {
	// Recreate the caches to clear them
	accessCache = cache.NewCache[string](1 * time.Minute)
	versionCache = cache.NewCache[int](1 * time.Minute)
	permissionCache = cache.NewCache[bool](1 * time.Minute)
	rulesCache = cache.NewCache[map[string]FrontendAccessRule](1 * time.Minute)
}

// clearAllCaches clears ALL caches. This should be called whenever rules are created, updated, or deleted.
func (s *Storage) clearAllCaches() {
	accessCache.ClearAll()
	versionCache.ClearAll()
	permissionCache.ClearAll()
	rulesCache.ClearAll()
}

func accessRuleHasPayload(rule *AccessRule) bool {
	if rule == nil {
		return false
	}
	return rule.DenyAll ||
		len(rule.Allow.Users) > 0 || len(rule.Allow.Groups) > 0 ||
		len(rule.Deny.Users) > 0 || len(rule.Deny.Groups) > 0 ||
		len(rule.ManagedGroups) > 0
}

// persistRuleSQLNL upserts or deletes one access_rules row to match in-memory state.
// Caller must hold s.mux (write lock). normalizedPath must match rule map keys (see getOrCreateRuleNL).
func (s *Storage) persistRuleSQLNL(sourcePath, normalizedPath string) {
	if err := s.persistRuleSQLErrorNL(sourcePath, normalizedPath); err != nil {
		logger.Warningf("%v", err)
	}
}

func (s *Storage) persistRuleSQLErrorNL(sourcePath, normalizedPath string) error {
	if s.sqlStore == nil {
		return nil
	}
	var rule *AccessRule
	if bySrc, ok := s.AllRules[sourcePath]; ok {
		rule = bySrc[normalizedPath]
	}
	if !accessRuleHasPayload(rule) {
		if err := s.sqlStore.DeleteAccessRule(sourcePath, normalizedPath); err != nil {
			return fmt.Errorf("access rules SQL delete (source=%s path=%s): %w", sourcePath, normalizedPath, err)
		}
		return nil
	}
	if err := s.sqlStore.SaveAccessRule(sourcePath, normalizedPath, rule); err != nil {
		return fmt.Errorf("access rules SQL save (source=%s path=%s): %w", sourcePath, normalizedPath, err)
	}
	return nil
}

func (s *Storage) restoreRuleSQLNL(key RuleKey, rule *AccessRule) error {
	if s.sqlStore == nil {
		return nil
	}
	if !accessRuleHasPayload(rule) {
		if err := s.sqlStore.DeleteAccessRule(key.Source, key.Path); err != nil {
			return fmt.Errorf("access rules SQL delete (source=%s path=%s): %w", key.Source, key.Path, err)
		}
		return nil
	}
	if err := s.sqlStore.SaveAccessRule(key.Source, key.Path, rule); err != nil {
		return fmt.Errorf("access rules SQL save (source=%s path=%s): %w", key.Source, key.Path, err)
	}
	return nil
}

// RemoveRuleByPath removes a rule by normalized index path.
func (s *Storage) RemoveRuleByPath(sourcePath string, indexPath utils.IndexPath) {
	s.RemoveRuleByPathKey(sourcePath, s.ruleKeyForNL(sourcePath, indexPath))
}

// RemoveRuleByPathKey removes a rule by its exact storage key (for legacy migration paths).
func (s *Storage) RemoveRuleByPathKey(sourcePath, pathKey string) {
	s.mux.Lock()
	defer s.mux.Unlock()

	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return
	}

	pathKey = strings.ToLower(pathKey)
	if _, exists := rulesBySource[pathKey]; !exists {
		return
	}
	delete(rulesBySource, pathKey)
	if len(rulesBySource) == 0 {
		delete(s.AllRules, sourcePath)
	}
	s.clearAllCaches()
	s.persistRuleSQLNL(sourcePath, pathKey)
	if s.sqlStore != nil {
		_ = s.sqlStore.DeleteAccessRule(sourcePath, pathKey)
		normalized := utils.AddTrailingSlashIfNotExists(pathKey)
		if normalized != pathKey && rulesBySource[normalized] == nil {
			_ = s.sqlStore.DeleteAccessRule(sourcePath, normalized)
		}
	}
}

// getOrCreateRuleNL ensures a rule exists for the given source and index path.
// The caller must hold the lock.
func (s *Storage) getOrCreateRuleNL(sourcePath string, indexPath utils.IndexPath) *AccessRule {
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if _, ok := s.AllRules[sourcePath]; !ok {
		s.AllRules[sourcePath] = make(RuleMap)
	}
	rule, ok := s.AllRules[sourcePath][normalizedPath]
	if !ok {
		rule = &AccessRule{
			Deny:          RuleSet{Users: make(StringSet), Groups: make(StringSet)},
			Allow:         RuleSet{Users: make(StringSet), Groups: make(StringSet)},
			ManagedGroups: make(map[string]string),
		}
		s.AllRules[sourcePath][normalizedPath] = rule
	} else {
		if rule.ManagedGroups == nil {
			rule.ManagedGroups = make(map[string]string)
		}
		if rule.Deny.Users == nil {
			rule.Deny.Users = make(StringSet)
		}
		if rule.Deny.Groups == nil {
			rule.Deny.Groups = make(StringSet)
		}
		if rule.Allow.Users == nil {
			rule.Allow.Users = make(StringSet)
		}
		if rule.Allow.Groups == nil {
			rule.Allow.Groups = make(StringSet)
		}
	}
	return rule
}

// DenyUser adds a user to the deny list for a given source and index path.
// Rules are keyed by login name (username), not user id.
func (s *Storage) DenyUser(sourcePath string, indexPath utils.IndexPath, username string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return ErrManagedRule
	}
	rule := s.getOrCreateRuleNL(sourcePath, indexPath)
	if _, ok := rule.Deny.Users[username]; ok {
		return errors.ErrExist
	}
	rule.Deny.Users[username] = struct{}{}
	s.clearAllCaches()
	s.persistRuleSQLNL(sourcePath, s.ruleKeyForNL(sourcePath, indexPath))
	return nil
}

// AllowUser adds a user to the allow list for a given source and index path.
// Rules are keyed by login name (username), not user id.
func (s *Storage) AllowUser(sourcePath string, indexPath utils.IndexPath, username string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return ErrManagedRule
	}
	rule := s.getOrCreateRuleNL(sourcePath, indexPath)
	if _, ok := rule.Allow.Users[username]; ok {
		return errors.ErrExist
	}
	rule.Allow.Users[username] = struct{}{}
	s.clearAllCaches()
	s.persistRuleSQLNL(sourcePath, s.ruleKeyForNL(sourcePath, indexPath))
	return nil
}

// DenyGroup adds a group to the deny list for a given source and index path.
// Unknown groups are auto-created (empty) so admins can configure rules before first SSO sync.
func (s *Storage) DenyGroup(sourcePath string, indexPath utils.IndexPath, groupname string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return ErrManagedRule
	}
	if err := s.ensureGroupExistsNL(groupname); err != nil {
		return err
	}
	rule := s.getOrCreateRuleNL(sourcePath, indexPath)
	if _, ok := rule.Deny.Groups[groupname]; ok {
		return errors.ErrExist
	}
	rule.Deny.Groups[groupname] = struct{}{}
	s.clearAllCaches()
	s.persistRuleSQLNL(sourcePath, s.ruleKeyForNL(sourcePath, indexPath))
	return nil
}

// AllowGroup adds a group to the allow list for a given source and index path.
// Unknown groups are auto-created (empty) so admins can configure rules before first SSO sync.
func (s *Storage) AllowGroup(sourcePath string, indexPath utils.IndexPath, groupname string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return ErrManagedRule
	}
	if err := s.ensureGroupExistsNL(groupname); err != nil {
		return err
	}
	rule := s.getOrCreateRuleNL(sourcePath, indexPath)
	if _, ok := rule.Allow.Groups[groupname]; ok {
		return errors.ErrExist
	}
	rule.Allow.Groups[groupname] = struct{}{}
	s.clearAllCaches()
	s.persistRuleSQLNL(sourcePath, s.ruleKeyForNL(sourcePath, indexPath))
	return nil
}

// ManagedGroupRule describes a single desired managed allow-group entry.
type ManagedGroupRule struct {
	IndexPath utils.IndexPath
	Group     string
}

func validManagedOrigin(origin string) bool {
	return origin == RuleOriginConfig || origin == RuleOriginDynamic
}

// ErrManagedGroup is returned when a group cannot be deleted because it still
// owns access rules managed by config.yaml.
var ErrManagedGroup = fmt.Errorf("group has access rules managed by config.yaml")

// ErrManagedGroupConflict is returned when a dynamic group grant would share a
// canonical access-rule path with a different allowed or managed group.
var ErrManagedGroupConflict = fmt.Errorf("dynamic group grant conflicts with existing access rule")

// ErrManagedRule is returned when a manual mutation targets an access rule
// that contains config-managed or dynamically-managed entries.
var ErrManagedRule = fmt.Errorf("access rule is managed by config.yaml (groupFolders)")

// EnsureManagedAllowGroup idempotently grants group access to indexPath and
// records the entry as managed by origin. It never fails when the manual rule
// already exists; config-managed entries take precedence over dynamic ones.
func (s *Storage) EnsureManagedAllowGroup(sourcePath string, indexPath utils.IndexPath, group, origin string) (bool, error) {
	if !validManagedOrigin(origin) {
		return false, fmt.Errorf("invalid managed rule origin %q", origin)
	}
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if origin == RuleOriginDynamic {
		if rulesBySource, ok := s.AllRules[sourcePath]; ok {
			if existing := rulesBySource[normalizedPath]; existing != nil {
				for allowedGroup := range existing.Allow.Groups {
					if allowedGroup != group {
						return false, ErrManagedGroupConflict
					}
				}
				for managedGroup := range existing.ManagedGroups {
					if managedGroup != group {
						return false, ErrManagedGroupConflict
					}
				}
			}
		}
	}
	if err := s.ensureGroupExistsNL(group); err != nil {
		return false, err
	}
	original, existed := s.AllRules[sourcePath][normalizedPath]
	var snapshot *AccessRule
	if existed {
		snapshot = cloneAccessRule(original)
	}
	rule := s.getOrCreateRuleNL(sourcePath, indexPath)
	_, allowed := rule.Allow.Groups[group]
	currentOrigin, managed := rule.ManagedGroups[group]
	changed := false
	if !allowed {
		// This method creates the grant, so it owns it until reconciliation removes it.
		rule.Allow.Groups[group] = struct{}{}
		rule.ManagedGroups[group] = origin
		changed = true
	} else if managed {
		if origin == RuleOriginConfig && currentOrigin != RuleOriginConfig {
			rule.ManagedGroups[group] = RuleOriginConfig
			changed = true
		}
	} else {
		// The grant already existed manually; keep its manual provenance.
		return false, nil
	}
	if !changed {
		return false, nil
	}
	if err := s.persistRuleSQLErrorNL(sourcePath, normalizedPath); err != nil {
		if existed {
			s.AllRules[sourcePath][normalizedPath] = snapshot
		} else {
			s.deleteStoredRuleNL(sourcePath, normalizedPath)
		}
		return false, err
	}
	s.clearAllCaches()
	return true, nil
}

// ReconcileManagedOrigin applies the desired managed allow-group mappings for a
// source and origin. Entries managed by origin that are no longer desired are
// removed while manual rules and entries owned by other origins are preserved.
func (s *Storage) ReconcileManagedOrigin(sourcePath, origin string, desired []ManagedGroupRule) (added, removed int, err error) {
	if !validManagedOrigin(origin) {
		return 0, 0, fmt.Errorf("invalid managed rule origin %q", origin)
	}
	s.mux.Lock()
	defer s.mux.Unlock()

	desiredMap := make(map[string]map[string]struct{})
	for _, entry := range desired {
		if err := s.ensureGroupExistsNL(entry.Group); err != nil {
			return added, removed, err
		}
		key := s.ruleKeyForNL(sourcePath, entry.IndexPath)
		if desiredMap[key] == nil {
			desiredMap[key] = make(map[string]struct{})
		}
		desiredMap[key][entry.Group] = struct{}{}
	}

	originalRules, sourceExisted := s.AllRules[sourcePath]
	var snapshot RuleMap
	if sourceExisted {
		snapshot = make(RuleMap, len(originalRules))
		for key, rule := range originalRules {
			if rule == nil {
				snapshot[key] = nil
				continue
			}
			snapshot[key] = cloneAccessRule(rule)
		}
	}
	restore := func() {
		if sourceExisted {
			s.AllRules[sourcePath] = snapshot
		} else {
			delete(s.AllRules, sourcePath)
		}
	}

	touched := make(map[string]struct{})
	for key, groups := range desiredMap {
		rule := s.getOrCreateRuleNL(sourcePath, utils.IndexPathFromNormalized(key, true))
		for group := range groups {
			changed := false
			_, allowed := rule.Allow.Groups[group]
			currentOrigin, managed := rule.ManagedGroups[group]
			if !allowed {
				rule.Allow.Groups[group] = struct{}{}
				rule.ManagedGroups[group] = origin
				added++
				changed = true
			} else if managed && origin == RuleOriginConfig && currentOrigin != RuleOriginConfig {
				rule.ManagedGroups[group] = RuleOriginConfig
				changed = true
			}
			if changed {
				touched[key] = struct{}{}
			}
		}
	}

	if rulesBySource, ok := s.AllRules[sourcePath]; ok {
		for key, rule := range rulesBySource {
			if rule == nil {
				continue
			}
			for group, managedOrigin := range rule.ManagedGroups {
				if managedOrigin != origin {
					continue
				}
				if _, keep := desiredMap[key][group]; keep {
					continue
				}
				delete(rule.ManagedGroups, group)
				delete(rule.Allow.Groups, group)
				removed++
				touched[key] = struct{}{}
			}
		}
	}
	if len(touched) == 0 {
		return added, removed, nil
	}
	keys := slices.Sorted(maps.Keys(touched))
	persisted := make([]string, 0, len(keys))
	for _, key := range keys {
		// Persist before removing empty rules from memory so SQL deletion also happens.
		if persistErr := s.persistRuleSQLErrorNL(sourcePath, key); persistErr != nil {
			restore()
			rollbackErrs := []error{persistErr}
			for _, persistedKey := range persisted {
				var original *AccessRule
				if snapshot != nil {
					original = snapshot[persistedKey]
				}
				if rollbackErr := s.restoreRuleSQLNL(RuleKey{Source: sourcePath, Path: persistedKey}, original); rollbackErr != nil {
					rollbackErrs = append(rollbackErrs, rollbackErr)
				}
			}
			return 0, 0, stderrors.Join(rollbackErrs...)
		}
		persisted = append(persisted, key)
	}
	for _, key := range keys {
		rule := s.AllRules[sourcePath][key]
		if !accessRuleHasPayload(rule) {
			s.deleteStoredRuleNL(sourcePath, key)
		}
	}
	s.clearAllCaches()
	return added, removed, nil
}

func (s *Storage) pathHasManagedRulesNL(sourcePath, normalizedPath string) bool {
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return false
	}
	rule, ok := rulesBySource[normalizedPath]
	return ok && rule != nil && len(rule.ManagedGroups) > 0
}

func (s *Storage) subtreeHasManagedRulesNL(sourcePath, prefix string) bool {
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return false
	}
	for rulePath, rule := range rulesBySource {
		if rule == nil || len(rule.ManagedGroups) == 0 {
			continue
		}
		if rulePath == prefix || strings.HasPrefix(rulePath, prefix) {
			return true
		}
	}
	return false
}

// ManagedGroupOriginsAt returns a copy of the group->origin map for the rule
// at indexPath. The caller can distinguish config-owned (reconcilable) entries
// from dynamically-owned entries that must not be taken over silently.
func (s *Storage) ManagedGroupOriginsAt(sourcePath string, indexPath utils.IndexPath) map[string]string {
	s.mux.RLock()
	defer s.mux.RUnlock()
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return nil
	}
	rule, ok := rulesBySource[s.ruleKeyForNL(sourcePath, indexPath)]
	if !ok || rule == nil || len(rule.ManagedGroups) == 0 {
		return nil
	}
	out := make(map[string]string, len(rule.ManagedGroups))
	for group, origin := range rule.ManagedGroups {
		out[group] = origin
	}
	return out
}

// PathHasManagedRules reports whether the rule at indexPath contains any
// config- or dynamically-managed allow groups.
func (s *Storage) PathHasManagedRules(sourcePath string, indexPath utils.IndexPath) bool {
	s.mux.RLock()
	defer s.mux.RUnlock()
	return s.pathHasManagedRulesNL(sourcePath, s.ruleKeyForNL(sourcePath, indexPath))
}

// SubtreeHasManagedRules reports whether indexPath or any descendant rule
// contains managed allow groups.
func (s *Storage) SubtreeHasManagedRules(sourcePath string, indexPath utils.IndexPath) bool {
	s.mux.RLock()
	defer s.mux.RUnlock()
	return s.subtreeHasManagedRulesNL(sourcePath, s.ruleKeyForNL(sourcePath, indexPath))
}

// GroupHasManagedRules reports whether any rule references group as a managed entry.
func (s *Storage) GroupHasManagedRules(group string) bool {
	s.mux.RLock()
	defer s.mux.RUnlock()
	for _, rulesBySource := range s.AllRules {
		for _, rule := range rulesBySource {
			if rule == nil {
				continue
			}
			if _, ok := rule.ManagedGroups[group]; ok {
				return true
			}
		}
	}
	return false
}

// DenyAll sets a rule to deny all access for a given source and index path.
func (s *Storage) DenyAll(sourcePath string, indexPath utils.IndexPath) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return ErrManagedRule
	}
	rule := s.getOrCreateRuleNL(sourcePath, indexPath)
	if rule.DenyAll {
		return errors.ErrExist
	}
	rule.DenyAll = true
	s.clearAllCaches()
	s.persistRuleSQLNL(sourcePath, s.ruleKeyForNL(sourcePath, indexPath))
	return nil
}

// Permitted checks if a username is permitted for a given sourcePath and indexPath, recursively checking parent directories.
func (s *Storage) Permitted(sourcePath string, indexPath utils.IndexPath, username string) bool {
	indexPath = s.checkPathForSource(sourcePath, indexPath)
	pathStr := indexPath.String()

	// Get current version for the sourcePath
	versionKey := "version:" + sourcePath
	version := 0
	if v, ok := versionCache.Get(versionKey); ok {
		version = v
	}

	// Check cache with versioned key
	permKey := fmt.Sprintf("perm:%s:%d:%s:%s", sourcePath, version, pathStr, username)
	if p, ok := permissionCache.Get(permKey); ok {
		return p
	}

	// Not in cache, compute, then cache it.
	result := s.computePermitted(sourcePath, indexPath, username)

	permissionCache.Set(permKey, result)
	return result
}

func (s *Storage) computePermitted(sourcePath string, indexPath utils.IndexPath, username string) bool {
	var rulesFound []*AccessRule

	currentPath := checkPath(indexPath)
	for {
		rule, found := s.getRuleAtExactPath(sourcePath, currentPath)
		if found {
			rulesFound = append(rulesFound, rule)
		}
		if currentPath.IsRoot() {
			break
		}
		currentPath = currentPath.Parent()
	}

	// Now evaluate the rules, starting from the most specific (indexPath) to the least specific (root)
	for _, rule := range rulesFound {
		permitted, hasSpecificRule := s.evaluateRuleForUser(rule, username)
		if hasSpecificRule {
			return permitted
		}
	}

	// No specific user or group rule found in the hierarchy.
	// Check for any DenyAll rule in the path.
	for _, rule := range rulesFound {
		if rule.DenyAll {
			return false
		}
	}

	// No specific rules found anywhere in the path hierarchy.
	// Fallback to the source's DenyByDefault setting.
	sourceInfo, ok := settings.Config.Server.SourceMap[sourcePath]
	if !ok {
		logger.Errorf("source %s not found in config during access check", sourcePath)
		return false
	}

	return !sourceInfo.Config.DenyByDefault
}

// getRuleAtExactPath is a helper to get a rule without the recursive logic.
func (s *Storage) getRuleAtExactPath(sourcePath string, indexPath utils.IndexPath) (*AccessRule, bool) {
	s.mux.RLock()
	defer s.mux.RUnlock()
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return nil, false
	}
	rule, ok := rulesBySource[s.ruleKeyForNL(sourcePath, indexPath)]
	return rule, ok
}

// evaluateRuleForUser evaluates a single rule for a user and returns if a specific rule was found.
func (s *Storage) evaluateRuleForUser(rule *AccessRule, username string) (permitted bool, hasSpecificRule bool) {
	// Check user deny first
	if _, found := rule.Deny.Users[username]; found {
		return false, true
	}

	// Check group deny
	for group := range rule.Deny.Groups {
		if s.isUserInGroup(username, group) {
			return false, true
		}
	}

	// Check user allow
	if _, found := rule.Allow.Users[username]; found {
		return true, true
	}

	// Check group allow
	for group := range rule.Allow.Groups {
		if s.isUserInGroup(username, group) {
			return true, true
		}
	}

	// No specific rule for this user in this rule set.
	return false, false
}

// isUserInGroup checks if a username is in a group.
func (s *Storage) isUserInGroup(username, group string) bool {
	s.mux.RLock()
	defer s.mux.RUnlock()
	users, ok := s.Groups[group]
	if !ok {
		return false
	}
	_, found := users[username]
	return found
}

// GetRule retrieves a rule for a sourcePath and indexPath.
func (s *Storage) GetFrontendRules(sourcePath string, indexPath utils.IndexPath) (FrontendAccessRule, bool) {
	s.mux.RLock()
	defer s.mux.RUnlock()

	// Get source configuration
	sourceDenyDefault := false
	sourceInfo, sourceExists := settings.Config.Server.SourceMap[sourcePath]
	if sourceExists {
		sourceDenyDefault = sourceInfo.Config.DenyByDefault
	}

	// Check if path exists on filesystem
	pathExists := checkRulePathExists(sourcePath, indexPath.String())

	frontendRules := FrontendAccessRule{
		SourceDenyDefault: sourceDenyDefault,
		PathExists:        pathExists,
		Deny: FrontendRuleSet{
			Users:  make([]string, 0),
			Groups: make([]string, 0),
		},
		Allow: FrontendRuleSet{
			Users:  make([]string, 0),
			Groups: make([]string, 0),
		},
	}
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return frontendRules, false
	}
	rule, ok := rulesBySource[s.ruleKeyForNL(sourcePath, indexPath)]
	if !ok || rule == nil {
		return frontendRules, false
	}
	// Convert AccessRule to FrontendAccessRule
	frontendRules.DenyAll = rule.DenyAll
	frontendRules.ManagedGroups = frontendManagedGroups(rule)
	frontendRules.Deny.Users = utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Users)))
	frontendRules.Deny.Groups = utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Groups)))
	frontendRules.Allow.Users = utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Users)))
	frontendRules.Allow.Groups = utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Groups)))
	return frontendRules, ok
}

// GetAllRules returns all access rules as a map.
func (s *Storage) GetAllRules(sourcePath string) (map[string]FrontendAccessRule, error) {
	// Check if rules have changed by looking at the access cache
	_, hasChanged := accessCache.Get(accessChangedKey + sourcePath)
	if !hasChanged {
		// If no change marker, check if we have cached rules
		value, ok := rulesCache.Get(accessChangedKey + sourcePath)
		if ok {
			return value, nil
		}
	}

	s.mux.RLock()
	defer s.mux.RUnlock()

	// Get source configuration
	sourceDenyDefault := false
	sourceInfo, sourceExists := settings.Config.Server.SourceMap[sourcePath]
	if sourceExists {
		sourceDenyDefault = sourceInfo.Config.DenyByDefault
	}

	// Return a copy to avoid external mutation
	frontendRules := make(map[string]FrontendAccessRule, len(s.AllRules))
	rules, ok := s.AllRules[sourcePath]
	if !ok {
		return frontendRules, nil
	}
	for indexPath, rule := range rules {
		// Use the internal path as the frontend path (with trailing slash)
		// This ensures consistency between internal storage and frontend display
		frontendPath := indexPath

		// Check if path exists on filesystem
		pathExists := checkRulePathExists(sourcePath, indexPath)

		// Convert AccessRule to FrontendAccessRule
		frontendRules[frontendPath] = FrontendAccessRule{
			DenyAll:           rule.DenyAll,
			ManagedGroups:     frontendManagedGroups(rule),
			SourceDenyDefault: sourceDenyDefault,
			PathExists:        pathExists,
			Deny: FrontendRuleSet{
				Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Users))),
				Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Groups))),
			},
			Allow: FrontendRuleSet{
				Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Users))),
				Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Groups))),
			},
		}
	}
	// cache responses
	rulesCache.Set(accessChangedKey+sourcePath, frontendRules)
	return frontendRules, nil
}

// AddUserToGroup adds a username to a group.
func (s *Storage) AddUserToGroup(group, username string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	createdGroup := false
	if _, ok := s.Groups[group]; !ok {
		s.Groups[group] = make(StringSet)
		createdGroup = true
	}
	if _, ok := s.Groups[group][username]; ok {
		return nil
	}
	s.Groups[group][username] = struct{}{}
	if err := s.persistGroupSQLNL(group); err != nil {
		delete(s.Groups[group], username)
		if createdGroup {
			delete(s.Groups, group)
		}
		return err
	}
	s.clearAllCaches()
	return nil
}

// GetAllGroups returns all group names.
func (s *Storage) GetAllGroups() []string {
	s.mux.RLock()
	defer s.mux.RUnlock()
	groups := make([]string, 0, len(s.Groups))
	for group := range s.Groups {
		groups = append(groups, group)
	}
	sort.Strings(groups)
	return groups
}

// GetGroupMembers returns every group with its sorted member usernames.
func (s *Storage) GetGroupMembers() map[string][]string {
	s.mux.RLock()
	defer s.mux.RUnlock()
	result := make(map[string][]string, len(s.Groups))
	for group, members := range s.Groups {
		names := make([]string, 0, len(members))
		for name := range members {
			names = append(names, name)
		}
		sort.Strings(names)
		result[group] = names
	}
	return result
}

// SetGroupMembers creates the group if needed and replaces its membership.
func (s *Storage) SetGroupMembers(group string, usernames []string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	members := make(StringSet, len(usernames))
	for _, name := range usernames {
		if name != "" {
			members[name] = struct{}{}
		}
	}
	previous, existed := s.Groups[group]
	s.Groups[group] = members
	if err := s.persistGroupSQLNL(group); err != nil {
		// Keep memory and SQL consistent: undo the in-memory change.
		if existed {
			s.Groups[group] = previous
		} else {
			delete(s.Groups, group)
		}
		return err
	}
	s.clearAllCaches()
	return nil
}

// DeleteGroup removes a group and every access rule entry that references it.
// The group row and all affected rule rows are written in one SQL transaction, so a
// failure stores nothing. On failure the in-memory groups and rules are restored and the
// error is returned. The lock is held throughout, so no other change can interleave.
func (s *Storage) DeleteGroup(group string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	for _, rulesBySource := range s.AllRules {
		for _, rule := range rulesBySource {
			if rule != nil {
				if _, managed := rule.ManagedGroups[group]; managed {
					return ErrManagedGroup
				}
			}
		}
	}
	previousMembers, existed := s.Groups[group]
	delete(s.Groups, group)
	touched, originals := s.removeAllRulesForGroupNL(group)
	if !existed && len(touched) == 0 {
		return nil
	}
	if err := s.persistGroupDeleteNL(group, touched); err != nil {
		if existed {
			s.Groups[group] = previousMembers
		}
		for key, rule := range originals {
			if s.AllRules[key.Source] == nil {
				s.AllRules[key.Source] = make(RuleMap)
			}
			s.AllRules[key.Source][key.Path] = rule
		}
		return err
	}
	s.clearAllCaches()
	return nil
}

// persistGroupDeleteNL writes a group deletion and the resulting rule row changes to SQL
// in one transaction. Caller must hold s.mux.
func (s *Storage) persistGroupDeleteNL(group string, touched []RuleKey) error {
	if s.sqlStore == nil {
		return nil
	}
	var save []RuleUpsert
	var remove []RuleKey
	for _, key := range touched {
		var rule *AccessRule
		if bySrc, ok := s.AllRules[key.Source]; ok {
			rule = bySrc[key.Path]
		}
		if accessRuleHasPayload(rule) {
			save = append(save, RuleUpsert{RuleKey: key, Rule: rule})
		} else {
			remove = append(remove, key)
		}
	}
	return s.sqlStore.DeleteGroupWithRules(group, save, remove)
}

// GetUserGroups returns all groups for a specific user.
func (s *Storage) GetUserGroups(username string) []string {
	s.mux.RLock()
	defer s.mux.RUnlock()
	var groups []string
	for group, users := range s.Groups {
		if _, ok := users[username]; ok {
			groups = append(groups, group)
		}
	}
	return utils.NonNilSlice(groups)
}

// SyncUserGroups updates a user's group memberships.
// It removes the user from groups not in the new list and adds them to new ones.
// Changes are write-through to SQL when a sqlStore is configured.
func (s *Storage) SyncUserGroups(username string, newGroups []string) error {
	s.mux.Lock()
	defer s.mux.Unlock()

	// Create a set of new groups for efficient lookup
	newGroupsSet := make(StringSet, len(newGroups))
	for _, g := range newGroups {
		if !IsUsableSyncedGroupName(g) {
			continue
		}
		newGroupsSet[g] = struct{}{}
	}

	affected := make(map[string]struct{})
	for group, members := range s.Groups {
		_, userIsInGroup := members[username]
		_, groupIsInNewSet := newGroupsSet[group]
		if userIsInGroup && !groupIsInNewSet {
			affected[group] = struct{}{}
		}
	}
	for group := range newGroupsSet {
		if _, ok := s.Groups[group]; !ok {
			affected[group] = struct{}{}
			continue
		}
		if _, ok := s.Groups[group][username]; !ok {
			affected[group] = struct{}{}
		}
	}

	before := make(map[string]StringSet, len(affected))
	for group := range affected {
		before[group] = cloneStringSet(s.Groups[group])
	}

	for group, members := range s.Groups {
		_, userIsInGroup := members[username]
		_, groupIsInNewSet := newGroupsSet[group]
		if userIsInGroup && !groupIsInNewSet {
			delete(s.Groups[group], username)
		}
	}
	for group := range newGroupsSet {
		if _, ok := s.Groups[group]; !ok {
			s.Groups[group] = make(StringSet)
		}
		s.Groups[group][username] = struct{}{}
	}

	affectedGroups := slices.Sorted(maps.Keys(affected))
	var persisted []string
	for _, group := range affectedGroups {
		if err := s.persistGroupSQLNL(group); err != nil {
			for _, g := range persisted {
				if restoreErr := s.restoreGroupSQLNL(g, before[g]); restoreErr != nil {
					logger.Errorf("failed to restore group %q in sql after sync failure: %v", g, restoreErr)
				}
			}
			for g, snap := range before {
				if len(snap) == 0 {
					delete(s.Groups, g)
				} else {
					s.Groups[g] = snap
				}
			}
			return err
		}
		persisted = append(persisted, group)
	}
	if len(affected) > 0 {
		s.clearAllCaches()
	}
	return nil
}

func (s *Storage) restoreGroupSQLNL(groupname string, members StringSet) error {
	if s.sqlStore == nil {
		return nil
	}
	if len(members) == 0 {
		if err := s.sqlStore.DeleteGroup(groupname); err != nil {
			return fmt.Errorf("failed to delete group %q from sql: %w", groupname, err)
		}
		return nil
	}
	if err := s.sqlStore.SaveGroup(groupname, members); err != nil {
		return fmt.Errorf("failed to save group %q: %w", groupname, err)
	}
	return nil
}

func cloneStringSet(src StringSet) StringSet {
	if len(src) == 0 {
		return nil
	}
	dst := make(StringSet, len(src))
	maps.Copy(dst, src)
	return dst
}

// RemoveUserFromGroup removes a username from a group.
func (s *Storage) RemoveUserFromGroup(group, username string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	members, ok := s.Groups[group]
	if !ok {
		return nil
	}
	if _, ok := members[username]; !ok {
		return nil
	}
	delete(members, username)
	if err := s.persistGroupSQLNL(group); err != nil {
		s.Groups[group][username] = struct{}{}
		return err
	}
	s.clearAllCaches()
	return nil
}

// RemoveUserFromAllGroups removes a username from every group's member list.
// Group rows themselves are kept, even when left empty. Used when a user is deleted.
func (s *Storage) RemoveUserFromAllGroups(username string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	affected := make(map[string]StringSet)
	for group, members := range s.Groups {
		if _, ok := members[username]; ok {
			affected[group] = cloneStringSet(members)
		}
	}
	if len(affected) == 0 {
		return nil
	}
	for group := range affected {
		delete(s.Groups[group], username)
	}
	var persisted []string
	for _, group := range slices.Sorted(maps.Keys(affected)) {
		if err := s.persistGroupSQLNL(group); err != nil {
			for _, g := range persisted {
				if restoreErr := s.restoreGroupSQLNL(g, affected[g]); restoreErr != nil {
					logger.Errorf("failed to restore group %q in sql after failure: %v", g, restoreErr)
				}
			}
			for g, snap := range affected {
				s.Groups[g] = snap
			}
			return err
		}
		persisted = append(persisted, group)
	}
	s.clearAllCaches()
	return nil
}

// RenameUserInGroups replaces one username with another in every group member list.
// Used when a user's username changes so memberships follow the rename.
func (s *Storage) RenameUserInGroups(oldName, newName string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	if oldName == newName {
		return nil
	}
	affected := make(map[string]StringSet)
	for group, members := range s.Groups {
		if _, ok := members[oldName]; ok {
			affected[group] = cloneStringSet(members)
		}
	}
	if len(affected) == 0 {
		return nil
	}
	for group := range affected {
		delete(s.Groups[group], oldName)
		s.Groups[group][newName] = struct{}{}
	}
	var persisted []string
	for _, group := range slices.Sorted(maps.Keys(affected)) {
		if err := s.persistGroupSQLNL(group); err != nil {
			for _, g := range persisted {
				if restoreErr := s.restoreGroupSQLNL(g, affected[g]); restoreErr != nil {
					logger.Errorf("failed to restore group %q in sql after failure: %v", g, restoreErr)
				}
			}
			for g, snap := range affected {
				s.Groups[g] = snap
			}
			return err
		}
		persisted = append(persisted, group)
	}
	s.clearAllCaches()
	return nil
}

// RenameUserInRules replaces one username with another in every allow and deny user list.
// Used when a user's username changes so path access rules follow the rename.
func (s *Storage) RenameUserInRules(oldName, newName string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	if oldName == newName {
		return nil
	}
	affected := make(map[RuleKey]*AccessRule)
	var keys []RuleKey
	for sourcePath, rulesBySource := range s.AllRules {
		for indexPath, rule := range rulesBySource {
			_, inAllow := rule.Allow.Users[oldName]
			_, inDeny := rule.Deny.Users[oldName]
			if !inAllow && !inDeny {
				continue
			}
			key := RuleKey{Source: sourcePath, Path: indexPath}
			affected[key] = cloneAccessRule(rule)
			if inAllow {
				delete(rule.Allow.Users, oldName)
				rule.Allow.Users[newName] = struct{}{}
			}
			if inDeny {
				delete(rule.Deny.Users, oldName)
				rule.Deny.Users[newName] = struct{}{}
			}
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	slices.SortFunc(keys, func(a, b RuleKey) int {
		if c := strings.Compare(a.Source, b.Source); c != 0 {
			return c
		}
		return strings.Compare(a.Path, b.Path)
	})
	var persisted []RuleKey
	for _, key := range keys {
		if err := s.persistRuleSQLErrorNL(key.Source, key.Path); err != nil {
			for _, pk := range persisted {
				if restoreErr := s.restoreRuleSQLNL(pk, affected[pk]); restoreErr != nil {
					logger.Errorf("failed to restore access rule %q/%q in sql after failure: %v", pk.Source, pk.Path, restoreErr)
				}
			}
			for key, snap := range affected {
				if s.AllRules[key.Source] == nil {
					s.AllRules[key.Source] = make(RuleMap)
				}
				s.AllRules[key.Source][key.Path] = snap
			}
			return err
		}
		persisted = append(persisted, key)
	}
	s.clearAllCaches()
	return nil
}

// RemoveAllowUser removes a user from the allow list for a given source and index path.
func (s *Storage) RemoveAllowUser(sourcePath string, indexPath utils.IndexPath, username string) (bool, error) {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return false, ErrManagedRule
	}
	rule, ok := s.AllRules[sourcePath][normalizedPath]
	if !ok {
		return false, nil
	}
	_, exists := rule.Allow.Users[username]
	if exists {
		delete(rule.Allow.Users, username)
	}
	removed := exists
	// If rule is now empty, remove it
	if !accessRuleHasPayload(rule) {
		s.deleteStoredRuleNL(sourcePath, normalizedPath)
	}
	if removed {
		s.clearAllCaches()
		s.persistRuleSQLNL(sourcePath, normalizedPath)
		return exists, nil
	}
	return false, nil
}

// RemoveAllowGroup removes a group from the allow list for a given source and index path.
func (s *Storage) RemoveAllowGroup(sourcePath string, indexPath utils.IndexPath, groupname string) (bool, error) {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return false, ErrManagedRule
	}
	rule, ok := s.AllRules[sourcePath][normalizedPath]
	if !ok {
		return false, nil
	}
	_, exists := rule.Allow.Groups[groupname]
	if exists {
		delete(rule.Allow.Groups, groupname)
	}
	removed := exists
	// If rule is now empty, remove it
	if !accessRuleHasPayload(rule) {
		s.deleteStoredRuleNL(sourcePath, normalizedPath)
	}
	if removed {
		s.clearAllCaches()
		s.persistRuleSQLNL(sourcePath, normalizedPath)
		return exists, nil
	}
	return false, nil
}

// RemoveDenyUser removes a user from the deny list for a given source and index path.
func (s *Storage) RemoveDenyUser(sourcePath string, indexPath utils.IndexPath, username string) (bool, error) {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return false, ErrManagedRule
	}
	rule, ok := s.AllRules[sourcePath][normalizedPath]
	if !ok {
		return false, nil
	}
	_, exists := rule.Deny.Users[username]
	if exists {
		delete(rule.Deny.Users, username)
	}
	removed := exists
	// If rule is now empty, remove it
	if !accessRuleHasPayload(rule) {
		s.deleteStoredRuleNL(sourcePath, normalizedPath)
	}
	if removed {
		s.clearAllCaches()
		s.persistRuleSQLNL(sourcePath, normalizedPath)
		return exists, nil
	}
	return false, nil
}

// RemoveDenyGroup removes a group from the deny list for a given source and index path.
func (s *Storage) RemoveDenyGroup(sourcePath string, indexPath utils.IndexPath, groupname string) (bool, error) {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return false, ErrManagedRule
	}
	rule, ok := s.AllRules[sourcePath][normalizedPath]
	if !ok {
		return false, nil
	}
	_, exists := rule.Deny.Groups[groupname]
	if exists {
		delete(rule.Deny.Groups, groupname)
	}
	removed := exists
	// If rule is now empty, remove it
	if !accessRuleHasPayload(rule) {
		s.deleteStoredRuleNL(sourcePath, normalizedPath)
	}
	if removed {
		s.clearAllCaches()
		s.persistRuleSQLNL(sourcePath, normalizedPath)
		return exists, nil
	}
	return false, nil
}

// RemoveDenyAll removes the deny all rule for a given source and index path.
func (s *Storage) RemoveDenyAll(sourcePath string, indexPath utils.IndexPath) (bool, error) {
	s.mux.Lock()
	defer s.mux.Unlock()
	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.pathHasManagedRulesNL(sourcePath, normalizedPath) {
		return false, ErrManagedRule
	}
	rule, ok := s.AllRules[sourcePath][normalizedPath]
	if !ok {
		return false, nil
	}
	removed := false
	if rule.DenyAll {
		rule.DenyAll = false
		removed = true
	}
	// If rule is now empty, remove it
	if !accessRuleHasPayload(rule) {
		s.deleteStoredRuleNL(sourcePath, normalizedPath)
	}
	if removed {
		s.clearAllCaches()
		s.persistRuleSQLNL(sourcePath, normalizedPath)
		return true, nil
	}
	return false, nil
}

// RemoveAllRulesForUser removes a user from all allow and deny lists.
// On a persistence failure the in-memory and already-persisted rules are restored and the error is returned.
func (s *Storage) RemoveAllRulesForUser(username string) error {
	s.mux.Lock()
	defer s.mux.Unlock()
	affected := make(map[RuleKey]*AccessRule)
	for sourcePath, rulesBySource := range s.AllRules {
		for indexPath, rule := range rulesBySource {
			_, inAllow := rule.Allow.Users[username]
			_, inDeny := rule.Deny.Users[username]
			if !inAllow && !inDeny {
				continue
			}
			affected[RuleKey{Source: sourcePath, Path: indexPath}] = cloneAccessRule(rule)
			delete(rule.Allow.Users, username)
			delete(rule.Deny.Users, username)
		}
	}
	if len(affected) == 0 {
		return nil
	}
	keys := slices.SortedFunc(maps.Keys(affected), func(a, b RuleKey) int {
		if c := strings.Compare(a.Source, b.Source); c != 0 {
			return c
		}
		return strings.Compare(a.Path, b.Path)
	})
	for _, key := range keys {
		rule := s.AllRules[key.Source][key.Path]
		if rule.DenyAll || len(rule.Allow.Users) > 0 || len(rule.Allow.Groups) > 0 || len(rule.Deny.Users) > 0 || len(rule.Deny.Groups) > 0 {
			continue
		}
		s.deleteStoredRuleNL(key.Source, key.Path)
	}
	var persisted []RuleKey
	for _, key := range keys {
		if err := s.persistRuleSQLErrorNL(key.Source, key.Path); err != nil {
			for _, pk := range persisted {
				if restoreErr := s.restoreRuleSQLNL(pk, affected[pk]); restoreErr != nil {
					logger.Errorf("failed to restore access rule %q/%q in sql after failure: %v", pk.Source, pk.Path, restoreErr)
				}
			}
			for k, snap := range affected {
				if s.AllRules[k.Source] == nil {
					s.AllRules[k.Source] = make(RuleMap)
				}
				s.AllRules[k.Source][k.Path] = snap
			}
			return err
		}
		persisted = append(persisted, key)
	}
	s.clearAllCaches()
	return nil
}

// removeAllRulesForGroupNL removes a group from every allow and deny list in memory and
// returns the rules it touched (rules left empty are deleted) plus a deep copy of each
// touched rule's previous state for rollback. It does not persist; the caller must hold
// s.mux and save the returned rules.
func (s *Storage) removeAllRulesForGroupNL(groupname string) ([]RuleKey, map[RuleKey]*AccessRule) {
	var touched []RuleKey
	originals := make(map[RuleKey]*AccessRule)
	for sourcePath, rulesBySource := range s.AllRules {
		for indexPath, rule := range rulesBySource {
			_, inAllow := rule.Allow.Groups[groupname]
			_, inDeny := rule.Deny.Groups[groupname]
			if !inAllow && !inDeny {
				continue
			}
			key := RuleKey{Source: sourcePath, Path: indexPath}
			originals[key] = cloneAccessRule(rule)
			delete(rule.Allow.Groups, groupname)
			delete(rule.Deny.Groups, groupname)
			// A rule left with only DenyAll must stay, otherwise removing the group would open the path.
			if !accessRuleHasPayload(rule) {
				s.deleteStoredRuleNL(sourcePath, indexPath)
			}
			touched = append(touched, key)
		}
	}
	return touched, originals
}

func cloneAccessRule(rule *AccessRule) *AccessRule {
	if rule == nil {
		return nil
	}
	managed := make(map[string]string, len(rule.ManagedGroups))
	for group, origin := range rule.ManagedGroups {
		managed[group] = origin
	}
	return &AccessRule{
		DenyAll:       rule.DenyAll,
		Deny:          RuleSet{Users: cloneStringSet(rule.Deny.Users), Groups: cloneStringSet(rule.Deny.Groups)},
		Allow:         RuleSet{Users: cloneStringSet(rule.Allow.Users), Groups: cloneStringSet(rule.Allow.Groups)},
		ManagedGroups: managed,
	}
}

// GetRulesForUser returns all rules for a specific user for a given sourcePath.
func (s *Storage) GetRulesForUser(sourcePath, username string) map[string]FrontendAccessRule {
	s.mux.RLock()
	defer s.mux.RUnlock()

	// Get source configuration
	sourceDenyDefault := false
	sourceInfo, sourceExists := settings.Config.Server.SourceMap[sourcePath]
	if sourceExists {
		sourceDenyDefault = sourceInfo.Config.DenyByDefault
	}

	userRules := make(map[string]FrontendAccessRule)
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return userRules
	}
	for indexPath, rule := range rulesBySource {
		userHasRule := false
		if _, ok := rule.Allow.Users[username]; ok {
			userHasRule = true
		}
		if !userHasRule {
			if _, ok := rule.Deny.Users[username]; ok {
				userHasRule = true
			}
		}
		if userHasRule {
			userRules[indexPath] = FrontendAccessRule{
				DenyAll:           rule.DenyAll,
				ManagedGroups:     frontendManagedGroups(rule),
				SourceDenyDefault: sourceDenyDefault,
				Deny: FrontendRuleSet{
					Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Users))),
					Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Groups))),
				},
				Allow: FrontendRuleSet{
					Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Users))),
					Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Groups))),
				},
			}
		}
	}
	return userRules
}

// GetRulesForGroup returns all rules for a specific group for a given sourcePath.
func (s *Storage) GetRulesForGroup(sourcePath, groupname string) map[string]FrontendAccessRule {
	s.mux.RLock()
	defer s.mux.RUnlock()

	// Get source configuration
	sourceDenyDefault := false
	sourceInfo, sourceExists := settings.Config.Server.SourceMap[sourcePath]
	if sourceExists {
		sourceDenyDefault = sourceInfo.Config.DenyByDefault
	}

	groupRules := make(map[string]FrontendAccessRule)
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return groupRules
	}
	for indexPath, rule := range rulesBySource {
		groupHasRule := false
		if _, ok := rule.Allow.Groups[groupname]; ok {
			groupHasRule = true
		}
		if !groupHasRule {
			if _, ok := rule.Deny.Groups[groupname]; ok {
				groupHasRule = true
			}
		}
		if groupHasRule {
			groupRules[indexPath] = FrontendAccessRule{
				DenyAll:           rule.DenyAll,
				ManagedGroups:     frontendManagedGroups(rule),
				SourceDenyDefault: sourceDenyDefault,
				Deny: FrontendRuleSet{
					Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Users))),
					Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Groups))),
				},
				Allow: FrontendRuleSet{
					Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Users))),
					Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Groups))),
				},
			}
		}
	}
	return groupRules
}

// GetAllRulesByUsers returns a map of usernames to their rules for a given sourcePath.
func (s *Storage) GetAllRulesByUsers(sourcePath string) map[string]map[string]FrontendAccessRule {
	s.mux.RLock()
	defer s.mux.RUnlock()

	// Get source configuration
	sourceDenyDefault := false
	sourceInfo, sourceExists := settings.Config.Server.SourceMap[sourcePath]
	if sourceExists {
		sourceDenyDefault = sourceInfo.Config.DenyByDefault
	}

	allUserRules := make(map[string]map[string]FrontendAccessRule)
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return allUserRules
	}
	for indexPath, rule := range rulesBySource {
		hasAllowUsers := len(rule.Allow.Users) > 0
		hasDenyUsers := len(rule.Deny.Users) > 0
		if !hasAllowUsers && !hasDenyUsers {
			continue
		}

		// Use the internal path as the frontend path (with trailing slash)
		// This ensures consistency between internal storage and frontend display
		frontendPath := indexPath

		frontendRule := FrontendAccessRule{
			DenyAll:           rule.DenyAll,
			ManagedGroups:     frontendManagedGroups(rule),
			SourceDenyDefault: sourceDenyDefault,
			Deny: FrontendRuleSet{
				Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Users))),
				Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Groups))),
			},
			Allow: FrontendRuleSet{
				Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Users))),
				Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Groups))),
			},
		}
		for user := range rule.Allow.Users {
			if _, ok := allUserRules[user]; !ok {
				allUserRules[user] = make(map[string]FrontendAccessRule)
			}
			allUserRules[user][frontendPath] = frontendRule
		}
		for user := range rule.Deny.Users {
			if _, ok := allUserRules[user]; !ok {
				allUserRules[user] = make(map[string]FrontendAccessRule)
			}
			allUserRules[user][frontendPath] = frontendRule
		}
	}
	return allUserRules
}

// GetAllRulesByGroups returns a map of groupnames to their rules for a given sourcePath.
func (s *Storage) GetAllRulesByGroups(sourcePath string) map[string]map[string]FrontendAccessRule {
	s.mux.RLock()
	defer s.mux.RUnlock()

	// Get source configuration
	sourceDenyDefault := false
	sourceInfo, sourceExists := settings.Config.Server.SourceMap[sourcePath]
	if sourceExists {
		sourceDenyDefault = sourceInfo.Config.DenyByDefault
	}

	allGroupRules := make(map[string]map[string]FrontendAccessRule)
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return allGroupRules
	}
	for indexPath, rule := range rulesBySource {
		hasAllowGroups := len(rule.Allow.Groups) > 0
		hasDenyGroups := len(rule.Deny.Groups) > 0
		if !hasAllowGroups && !hasDenyGroups {
			continue
		}

		// Use the internal path as the frontend path (with trailing slash)
		// This ensures consistency between internal storage and frontend display
		frontendPath := indexPath

		frontendRule := FrontendAccessRule{
			DenyAll:           rule.DenyAll,
			ManagedGroups:     frontendManagedGroups(rule),
			SourceDenyDefault: sourceDenyDefault,
			Deny: FrontendRuleSet{
				Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Users))),
				Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Deny.Groups))),
			},
			Allow: FrontendRuleSet{
				Users:  utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Users))),
				Groups: utils.NonNilSlice(slices.Collect(maps.Keys(rule.Allow.Groups))),
			},
		}
		for group := range rule.Allow.Groups {
			if _, ok := allGroupRules[group]; !ok {
				allGroupRules[group] = make(map[string]FrontendAccessRule)
			}
			allGroupRules[group][frontendPath] = frontendRule
		}
		for group := range rule.Deny.Groups {
			if _, ok := allGroupRules[group]; !ok {
				allGroupRules[group] = make(map[string]FrontendAccessRule)
			}
			allGroupRules[group][frontendPath] = frontendRule
		}
	}
	return allGroupRules
}

// HasAnyVisibleItems checks if a user has access to any items in a given parent path.
// This is used to determine if a user should see a folder's contents even when
// they don't have direct access to the parent folder.
func (s *Storage) HasAnyVisibleItems(sourcePath string, parentPath utils.IndexPath, itemNames []string, username string) bool {
	parent := checkPath(parentPath)
	for _, itemName := range itemNames {
		child := parent.Join(itemName, true)
		if s.Permitted(sourcePath, child, username) {
			return true
		}
	}
	return false
}

// GetDescendantRules returns rule path keys strictly under indexPath on sourcePath.
// Keys are copied before return so callers may call Permitted without holding the read lock.
func (s *Storage) GetDescendantRules(sourcePath string, indexPath utils.IndexPath) []string {
	indexPath = s.checkPathForSource(sourcePath, indexPath)
	prefix := s.ruleKeyForNL(sourcePath, indexPath)

	s.mux.RLock()
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		s.mux.RUnlock()
		return nil
	}
	keys := make([]string, 0)
	for rulePath := range rulesBySource {
		if rulePath != prefix && strings.HasPrefix(rulePath, prefix) {
			keys = append(keys, rulePath)
		}
	}
	s.mux.RUnlock()
	return keys
}

// RemoveUserCascade removes a user from either the allow or deny list for a given path and all its subpaths.
// This is used for cascade delete operations when deleting user access from a directory tree.
// The allow parameter determines which list to remove from: true for allow list, false for deny list.
func (s *Storage) RemoveUserCascade(sourcePath string, indexPath utils.IndexPath, username string, allow bool) (int, error) {
	s.mux.Lock()
	defer s.mux.Unlock()

	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.subtreeHasManagedRulesNL(sourcePath, normalizedPath) {
		return 0, ErrManagedRule
	}
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return 0, nil
	}

	changed := false
	removedCount := 0
	touchedPaths := make(map[string]struct{})

	// Iterate through all rules for this source
	for rulePath, rule := range rulesBySource {
		// Check if this rule path matches or is a subpath of the target path
		if rulePath == normalizedPath || strings.HasPrefix(rulePath, normalizedPath) {
			pathChanged := false
			if allow {
				// Remove user from allow list only
				if _, exists := rule.Allow.Users[username]; exists {
					delete(rule.Allow.Users, username)
					changed = true
					removedCount++
					pathChanged = true
				}
			} else {
				// Remove user from deny list only
				if _, exists := rule.Deny.Users[username]; exists {
					delete(rule.Deny.Users, username)
					changed = true
					removedCount++
					pathChanged = true
				}
			}

			// If rule is now empty, mark it for deletion
			if len(rule.Allow.Users) == 0 && len(rule.Allow.Groups) == 0 &&
				len(rule.Deny.Users) == 0 && len(rule.Deny.Groups) == 0 && !rule.DenyAll {
				s.deleteStoredRuleNL(sourcePath, rulePath)
				pathChanged = true
			}
			if pathChanged {
				touchedPaths[rulePath] = struct{}{}
			}
		}
	}

	if changed {
		s.clearAllCaches()
		for rp := range touchedPaths {
			s.persistRuleSQLNL(sourcePath, rp)
		}
		return removedCount, nil
	}

	return 0, nil
}

// RemoveGroupCascade removes a group from either the allow or deny list for a given path and all its subpaths.
// This is used for cascade delete operations when deleting group access from a directory tree.
// The allow parameter determines which list to remove from: true for allow list, false for deny list.
func (s *Storage) RemoveGroupCascade(sourcePath string, indexPath utils.IndexPath, groupname string, allow bool) (int, error) {
	s.mux.Lock()
	defer s.mux.Unlock()

	normalizedPath := s.ruleKeyForNL(sourcePath, indexPath)
	if s.subtreeHasManagedRulesNL(sourcePath, normalizedPath) {
		return 0, ErrManagedRule
	}
	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return 0, nil
	}

	changed := false
	removedCount := 0
	touchedPaths := make(map[string]struct{})

	// Iterate through all rules for this source
	for rulePath, rule := range rulesBySource {
		// Check if this rule path matches or is a subpath of the target path
		if rulePath == normalizedPath || strings.HasPrefix(rulePath, normalizedPath) {
			pathChanged := false
			if allow {
				// Remove group from allow list only
				if _, exists := rule.Allow.Groups[groupname]; exists {
					delete(rule.Allow.Groups, groupname)
					changed = true
					removedCount++
					pathChanged = true
				}
			} else {
				// Remove group from deny list only
				if _, exists := rule.Deny.Groups[groupname]; exists {
					delete(rule.Deny.Groups, groupname)
					changed = true
					removedCount++
					pathChanged = true
				}
			}

			// If rule is now empty, mark it for deletion
			if len(rule.Allow.Users) == 0 && len(rule.Allow.Groups) == 0 &&
				len(rule.Deny.Users) == 0 && len(rule.Deny.Groups) == 0 && !rule.DenyAll {
				s.deleteStoredRuleNL(sourcePath, rulePath)
				pathChanged = true
			}
			if pathChanged {
				touchedPaths[rulePath] = struct{}{}
			}
		}
	}

	if changed {
		s.clearAllCaches()
		for rp := range touchedPaths {
			s.persistRuleSQLNL(sourcePath, rp)
		}
		return removedCount, nil
	}

	return 0, nil
}

// UpdateRules updates all access rules that match oldPath to point to newPath.
// Handles both exact matches and subdirectories. Similar to share.Storage.UpdateShares.
func (s *Storage) UpdateRules(sourcePath string, oldPath, newPath utils.IndexPath) (int, error) {
	s.mux.Lock()
	defer s.mux.Unlock()

	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return 0, nil // No rules for this source, not an error
	}

	oldKey := s.ruleKeyForNL(sourcePath, oldPath)
	newKey := s.ruleKeyForNL(sourcePath, newPath)
	if oldKey == newKey {
		return 0, nil
	}

	updated := 0
	rulesToUpdate := make(map[string]string) // old path -> new path
	movedRules := make(map[string]*AccessRule)

	// Find all rules that need to be updated
	for rulePath := range rulesBySource {
		if rulePath == oldKey {
			rulesToUpdate[rulePath] = newKey
		} else if strings.HasPrefix(rulePath, oldKey) {
			newRulePath := newKey + strings.TrimPrefix(rulePath, oldKey)
			rulesToUpdate[rulePath] = newRulePath
		}
	}

	// Remove all matched rules first so overlapping moves cannot clobber each other
	for oldRulePath := range rulesToUpdate {
		movedRules[oldRulePath] = rulesBySource[oldRulePath]
		delete(rulesBySource, oldRulePath)
	}

	// Insert or merge into target paths
	for oldRulePath, newRulePath := range rulesToUpdate {
		rule := movedRules[oldRulePath]
		if existing, exists := rulesBySource[newRulePath]; exists {
			mergeAccessRulesInPlace(existing, rule)
		} else {
			rulesBySource[newRulePath] = rule
		}
		logger.Info("access rule updated", "source", sourcePath, "fromPath", oldRulePath, "toPath", newRulePath)
		updated++
	}

	if updated > 0 {
		s.clearAllCaches()
		for oldRulePath := range rulesToUpdate {
			if s.sqlStore != nil && rulesBySource[oldRulePath] == nil {
				_ = s.sqlStore.DeleteAccessRule(sourcePath, oldRulePath)
			}
		}
		for _, newRulePath := range rulesToUpdate {
			s.persistRuleSQLNL(sourcePath, newRulePath)
		}
	}

	return updated, nil
}

// UpdateRulePath updates the path for a specific access rule (used by PATCH API endpoint).
func (s *Storage) UpdateRulePath(sourcePath string, oldPath, newPath utils.IndexPath) error {
	s.mux.Lock()
	defer s.mux.Unlock()

	oldKey := s.ruleKeyForNL(sourcePath, oldPath)
	newKey := s.ruleKeyForNL(sourcePath, newPath)
	if s.pathHasManagedRulesNL(sourcePath, oldKey) || s.pathHasManagedRulesNL(sourcePath, newKey) {
		return ErrManagedRule
	}

	rulesBySource, ok := s.AllRules[sourcePath]
	if !ok {
		return fmt.Errorf("no rules found for source: %s", sourcePath)
	}

	rule, ok := rulesBySource[oldKey]
	if !ok {
		return fmt.Errorf("no rule found for path: %s", oldKey)
	}
	if oldKey == newKey {
		return nil
	}

	delete(rulesBySource, oldKey)
	if existing, exists := rulesBySource[newKey]; exists {
		mergeAccessRulesInPlace(existing, rule)
	} else {
		rulesBySource[newKey] = rule
	}
	s.clearAllCaches()
	if s.sqlStore != nil {
		_ = s.sqlStore.DeleteAccessRule(sourcePath, oldKey)
	}
	s.persistRuleSQLNL(sourcePath, newKey)
	logger.Debugf("access rule path updated: source=%s, fromPath=%s, toPath=%s", sourcePath, oldKey, newKey)
	return nil
}

// RevokeToken immediately invalidates a token: the owner mapping is removed and
// the hash is persisted as revoked without a grace window.
func (s *Storage) RevokeToken(tokenString string) error {
	return s.revokeToken(tokenString, 0)
}

// RevokeApiToken retains the revocation so the stored API token can be listed.
func (s *Storage) RevokeApiToken(tokenString string) error {
	return s.revokeToken(tokenString, retainedApiTokenRevocation)
}

func (s *Storage) revokeToken(tokenString string, revokedAt int64) error {
	tokenHash := utils.HashSHA256(tokenString)
	var rollback tokenRevokeRollback
	s.mux.Lock()
	defer s.mux.Unlock()
	if s.RevokedTokens[tokenHash] == retainedApiTokenRevocation {
		revokedAt = retainedApiTokenRevocation
	}
	rollback.capture(s, tokenHash)
	s.RevokedTokens[tokenHash] = revokedAt
	delete(s.HashedTokens, tokenHash)

	if s.sqlStore == nil {
		return nil
	}
	if err := s.sqlStore.PersistImmediateTokenRevocation(tokenHash, revokedAt); err != nil {
		rollback.apply(s)
		return err
	}
	return nil
}

// RetireToken schedules a rotated session token for revocation after
// BearerTokenGrace. The owner mapping is kept during the grace window so
// in-flight requests still carrying the previous cookie stay authenticated.
func (s *Storage) RetireToken(tokenString string) error {
	tokenHash := utils.HashSHA256(tokenString)
	now := time.Now()
	var rollback tokenRetireRollback
	s.mux.Lock()
	defer s.mux.Unlock()
	if s.RevokedTokens[tokenHash] == retainedApiTokenRevocation {
		return nil
	}
	rollback.capture(s, tokenHash, now)
	s.RevokedTokens[tokenHash] = now.Unix()
	pruned := s.pruneRevocationsNL(now)
	if s.sqlStore == nil {
		return nil
	}
	if err := s.sqlStore.PersistTokenRetirement(tokenHash, now.Unix(), pruned); err != nil {
		rollback.apply(s)
		return err
	}
	return nil
}

type tokenRevokeRollback struct {
	tokenHash  string
	hadHashed  bool
	hashed     HashedTokenInfo
	hadRevoked bool
	revokedAt  int64
}

func (rb *tokenRevokeRollback) capture(s *Storage, tokenHash string) {
	rb.tokenHash = tokenHash
	if info, ok := s.HashedTokens[tokenHash]; ok {
		rb.hadHashed = true
		rb.hashed = info
	}
	if at, ok := s.RevokedTokens[tokenHash]; ok {
		rb.hadRevoked = true
		rb.revokedAt = at
	}
}

func (rb *tokenRevokeRollback) apply(s *Storage) {
	if rb.hadHashed {
		s.HashedTokens[rb.tokenHash] = rb.hashed
	} else {
		delete(s.HashedTokens, rb.tokenHash)
	}
	if rb.hadRevoked {
		s.RevokedTokens[rb.tokenHash] = rb.revokedAt
	} else {
		delete(s.RevokedTokens, rb.tokenHash)
	}
}

type tokenRetireRollback struct {
	tokenHash       string
	hadTokenRevoked bool
	tokenRevokedAt  int64
	prunedRevoked   map[string]int64
	prunedHashed    map[string]HashedTokenInfo
}

func (rb *tokenRetireRollback) capture(s *Storage, tokenHash string, now time.Time) {
	rb.tokenHash = tokenHash
	if at, ok := s.RevokedTokens[tokenHash]; ok {
		rb.hadTokenRevoked = true
		rb.tokenRevokedAt = at
	}
	revokedAfter := maps.Clone(s.RevokedTokens)
	revokedAfter[tokenHash] = now.Unix()
	rb.prunedRevoked = make(map[string]int64)
	rb.prunedHashed = make(map[string]HashedTokenInfo)
	for hash, revokedAt := range revokedAfter {
		if !canPruneRevocation(revokedAt, now) {
			continue
		}
		if at, ok := s.RevokedTokens[hash]; ok {
			rb.prunedRevoked[hash] = at
		}
		if info, ok := s.HashedTokens[hash]; ok {
			rb.prunedHashed[hash] = info
		}
	}
}

func (rb *tokenRetireRollback) apply(s *Storage) {
	if rb.hadTokenRevoked {
		s.RevokedTokens[rb.tokenHash] = rb.tokenRevokedAt
	} else {
		delete(s.RevokedTokens, rb.tokenHash)
	}
	for hash, at := range rb.prunedRevoked {
		s.RevokedTokens[hash] = at
	}
	for hash, info := range rb.prunedHashed {
		s.HashedTokens[hash] = info
	}
}

// pruneRevocationsNL drops revocation records that no longer need to be retained
// and returns their hashes so the caller can clean up SQL. Immediate revocations
// (timestamp 0) and retirements past the grace window no longer resolve a user
// because their owner mapping is removed here. Caller must hold s.mux.
func (s *Storage) pruneRevocationsNL(now time.Time) []string {
	var pruned []string
	for hash, revokedAt := range s.RevokedTokens {
		if canPruneRevocation(revokedAt, now) {
			delete(s.RevokedTokens, hash)
			delete(s.HashedTokens, hash)
			pruned = append(pruned, hash)
		}
	}
	return pruned
}

func canPruneRevocation(revokedAt int64, now time.Time) bool {
	return revokedAt != retainedApiTokenRevocation &&
		(revokedAt == 0 || now.Sub(time.Unix(revokedAt, 0)) >= BearerTokenGrace)
}

// IsTokenRevoked reports whether a token is revoked. Retired session tokens are
// only considered revoked once the grace window has elapsed.
func (s *Storage) IsTokenRevoked(tokenString string) bool {
	tokenHash := utils.HashSHA256(tokenString)
	s.mux.RLock()
	revokedAt, exists := s.RevokedTokens[tokenHash]
	s.mux.RUnlock()
	if !exists {
		return false
	}
	if revokedAt <= 0 {
		return true
	}
	return time.Since(time.Unix(revokedAt, 0)) >= BearerTokenGrace
}

// AddApiToken maps a named API token string hash to an owner user id.
func (s *Storage) AddApiToken(tokenString string, userID uint64) error {
	return s.addHashedToken(tokenString, userID, false)
}

// AddSessionToken maps a session bearer token string hash to an owner user id.
func (s *Storage) AddSessionToken(tokenString string, userID uint64) error {
	return s.addHashedToken(tokenString, userID, true)
}

func (s *Storage) addHashedToken(tokenString string, userID uint64, isSession bool) error {
	expiresAt := TokenExpiryUnix(tokenString)
	// Tokens already past the expiry grace window are never registered; expired
	// mappings are pruned at startup load instead of on each registration.
	if TokenExpiredPastGrace(expiresAt, time.Now()) {
		return nil
	}
	tokenHash := utils.HashSHA256(tokenString)
	s.mux.Lock()
	defer s.mux.Unlock()
	if _, revoked := s.RevokedTokens[tokenHash]; revoked {
		return fmt.Errorf("cannot register a revoked token")
	}
	s.HashedTokens[tokenHash] = HashedTokenInfo{UserID: userID, IsSession: isSession, ExpiresAt: expiresAt}
	if s.sqlStore != nil {
		return s.sqlStore.SaveHashedToken(tokenHash, userID, isSession, expiresAt)
	}
	return nil
}

// GetUserIDFromToken retrieves the owner user id for a given token string (memory read; SQL populated at startup).
func (s *Storage) GetUserIDFromToken(tokenString string) (uint64, bool) {
	info, ok := s.GetHashedTokenInfo(tokenString)
	return info.UserID, ok
}

// GetHashedTokenInfo retrieves owner/type metadata for a given token string.
// Tokens past their expiry grace window resolve as unknown.
func (s *Storage) GetHashedTokenInfo(tokenString string) (HashedTokenInfo, bool) {
	s.mux.RLock()
	defer s.mux.RUnlock()
	tokenHash := utils.HashSHA256(tokenString)
	info, exists := s.HashedTokens[tokenHash]
	if !exists {
		return info, false
	}
	if TokenExpiredPastGrace(info.ExpiresAt, time.Now()) {
		return HashedTokenInfo{}, false
	}
	return info, true
}

// GetRevokedTokens returns a copy of the revocation map (hash → revocation unix time).
func (s *Storage) GetRevokedTokens() map[string]int64 {
	s.mux.RLock()
	defer s.mux.RUnlock()
	result := make(map[string]int64, len(s.RevokedTokens))
	for k, v := range s.RevokedTokens {
		result[k] = v
	}
	return result
}

// RemoveApiToken removes a token hash mapping (used when deleting API keys).
func (s *Storage) RemoveApiToken(tokenString string) error {
	tokenHash := utils.HashSHA256(tokenString)
	s.mux.Lock()
	delete(s.HashedTokens, tokenHash)
	sqlStore := s.sqlStore
	s.mux.Unlock()
	if sqlStore != nil {
		return sqlStore.DeleteHashedToken(tokenHash)
	}
	return nil
}

// RemoveHashedTokensForUser removes every bearer-token hash → user id mapping for that owner.
// Call when deleting a user so recycled usernames never resolve leftover token hashes to a new id.
func (s *Storage) RemoveHashedTokensForUser(userID uint64) error {
	if userID == 0 {
		return nil
	}
	s.mux.Lock()
	for hash, info := range s.HashedTokens {
		if info.UserID == userID {
			delete(s.HashedTokens, hash)
		}
	}
	sqlStore := s.sqlStore
	s.mux.Unlock()
	if sqlStore != nil {
		return sqlStore.DeleteHashedTokensByUserID(userID)
	}
	return nil
}
