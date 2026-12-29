package sqldb

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
)

const accessPolicySettingKey = access.SettingAccessPolicy

func (s *SQLStore) LoadAccessPolicy() (*access.PolicySnapshot, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	snap := &access.PolicySnapshot{}
	var raw []byte
	err = tx.QueryRow(`SELECT value FROM settings WHERE key = ?`, accessPolicySettingKey).Scan(&raw)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	if err == nil && len(raw) > 0 {
		if uerr := json.Unmarshal(raw, &snap.Meta); uerr != nil {
			return nil, fmt.Errorf("parse accessPolicy: %w", uerr)
		}
	}

	rows, err := tx.Query(`SELECT id, canonical_path, display_name, active FROM access_sources`)
	if err != nil {
		return nil, fmt.Errorf("load access_sources: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var rec access.AccessSource
		var active int
		if err = rows.Scan(&rec.ID, &rec.CanonicalPath, &rec.DisplayName, &active); err != nil {
			return nil, err
		}
		rec.Active = active != 0
		snap.Sources = append(snap.Sources, rec)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}

	grows, err := tx.Query(`SELECT id, name, origin, provider_id, external_key, inactive FROM access_groups`)
	if err != nil {
		return nil, fmt.Errorf("load access_groups: %w", err)
	}
	defer grows.Close()
	for grows.Next() {
		var rec access.AccessGroup
		var inactive int
		if err = grows.Scan(&rec.ID, &rec.Name, &rec.Origin, &rec.ProviderID, &rec.ExternalKey, &inactive); err != nil {
			return nil, err
		}
		rec.Inactive = inactive != 0
		snap.Groups = append(snap.Groups, rec)
	}
	if err = grows.Err(); err != nil {
		return nil, err
	}

	mrows, err := tx.Query(`SELECT user_id, group_id, provenance FROM access_memberships`)
	if err != nil {
		return nil, fmt.Errorf("load access_memberships: %w", err)
	}
	defer mrows.Close()
	for mrows.Next() {
		var rec access.AccessMembership
		if err = mrows.Scan(&rec.UserID, &rec.GroupID, &rec.Provenance); err != nil {
			return nil, err
		}
		snap.Memberships = append(snap.Memberships, rec)
	}
	if err = mrows.Err(); err != nil {
		return nil, err
	}

	brows, err := tx.Query(`SELECT id, source_id, group_id, root_template, actions FROM access_bindings`)
	if err != nil {
		return nil, fmt.Errorf("load access_bindings: %w", err)
	}
	defer brows.Close()
	for brows.Next() {
		var rec access.AccessBinding
		var raw []byte
		if err = brows.Scan(&rec.ID, &rec.SourceID, &rec.GroupID, &rec.RootTemplate, &raw); err != nil {
			return nil, err
		}
		var acts access.FileActions
		acts, err = unmarshalPolicyActions(raw)
		if err != nil {
			return nil, err
		}
		rec.Actions = acts
		snap.Bindings = append(snap.Bindings, rec)
	}
	if err = brows.Err(); err != nil {
		return nil, err
	}

	orows, err := tx.Query(`SELECT source_id, path, principal_kind, principal_id, actions FROM access_overrides`)
	if err != nil {
		return nil, fmt.Errorf("load access_overrides: %w", err)
	}
	defer orows.Close()
	for orows.Next() {
		var rec access.AccessOverride
		var raw []byte
		if err = orows.Scan(&rec.SourceID, &rec.Path, &rec.PrincipalKind, &rec.PrincipalID, &raw); err != nil {
			return nil, err
		}
		var ov access.ActionOverride
		ov, err = unmarshalPolicyOverride(raw)
		if err != nil {
			return nil, err
		}
		rec.Actions = ov
		snap.Overrides = append(snap.Overrides, rec)
	}
	if err = orows.Err(); err != nil {
		return nil, err
	}

	snap.Index()
	return snap, nil
}

func unmarshalPolicyActions(raw []byte) (access.FileActions, error) {
	var a access.FileActions
	if len(raw) == 0 {
		return a, nil
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return a, fmt.Errorf("unmarshal actions: %w", err)
	}
	return a, nil
}

func unmarshalPolicyOverride(raw []byte) (access.ActionOverride, error) {
	var o access.ActionOverride
	if len(raw) == 0 {
		return o, nil
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return o, fmt.Errorf("unmarshal override: %w", err)
	}
	return o, nil
}

// ReplaceAccessPolicy writes a full snapshot in one transaction and bumps revision.
// expectedRevision is the caller's last seen revision; 409-equivalent error if stale.
func (s *SQLStore) ReplaceAccessPolicy(expectedRevision int, snap *access.PolicySnapshot, actorUserID, action string) error {
	tx, err := s.BeginTx()
	if err != nil {
		return err
	}
	rollback := func(cause error) error {
		_ = tx.Rollback()
		return cause
	}

	var current access.PolicyMeta
	var raw []byte
	err = tx.QueryRow(`SELECT value FROM settings WHERE key = ?`, accessPolicySettingKey).Scan(&raw)
	if err != nil && err != sql.ErrNoRows {
		return rollback(err)
	}
	if err == nil {
		if uerr := json.Unmarshal(raw, &current); uerr != nil {
			return rollback(uerr)
		}
	}
	if current.Revision != expectedRevision {
		return rollback(fmt.Errorf("stale policy revision: have %d want %d", current.Revision, expectedRevision))
	}

	stmts := []string{
		`DELETE FROM access_overrides`,
		`DELETE FROM access_bindings`,
		`DELETE FROM access_memberships`,
		`DELETE FROM access_groups`,
		`DELETE FROM access_sources`,
	}
	for _, q := range stmts {
		if _, err := tx.Exec(q); err != nil {
			return rollback(fmt.Errorf("%s: %w", q, err))
		}
	}

	for _, src := range snap.Sources {
		active := 0
		if src.Active {
			active = 1
		}
		if _, err := tx.Exec(`INSERT INTO access_sources (id, canonical_path, display_name, active) VALUES (?, ?, ?, ?)`,
			src.ID, src.CanonicalPath, src.DisplayName, active); err != nil {
			return rollback(err)
		}
	}
	for _, g := range snap.Groups {
		inactive := 0
		if g.Inactive {
			inactive = 1
		}
		if _, err := tx.Exec(`INSERT INTO access_groups (id, name, origin, provider_id, external_key, inactive) VALUES (?, ?, ?, ?, ?, ?)`,
			g.ID, g.Name, g.Origin, g.ProviderID, g.ExternalKey, inactive); err != nil {
			return rollback(err)
		}
	}
	for _, m := range snap.Memberships {
		if _, err := tx.Exec(`INSERT INTO access_memberships (user_id, group_id, provenance) VALUES (?, ?, ?)`,
			m.UserID, m.GroupID, m.Provenance); err != nil {
			return rollback(err)
		}
	}
	for _, b := range snap.Bindings {
		rawActs, err := json.Marshal(b.Actions)
		if err != nil {
			return rollback(err)
		}
		if _, err := tx.Exec(`INSERT INTO access_bindings (id, source_id, group_id, root_template, actions) VALUES (?, ?, ?, ?, ?)`,
			b.ID, b.SourceID, b.GroupID, b.RootTemplate, rawActs); err != nil {
			return rollback(err)
		}
	}
	for _, o := range snap.Overrides {
		rawOv, err := json.Marshal(o.Actions)
		if err != nil {
			return rollback(err)
		}
		path := access.NormalizeOverridePath(o.Path)
		if _, err := tx.Exec(`INSERT INTO access_overrides (source_id, path, principal_kind, principal_id, actions) VALUES (?, ?, ?, ?, ?)`,
			o.SourceID, path, o.PrincipalKind, o.PrincipalID, rawOv); err != nil {
			return rollback(err)
		}
	}

	next := current
	next.Initialized = true
	next.Revision = current.Revision + 1
	if snap.Meta.Fingerprint != "" {
		next.Fingerprint = snap.Meta.Fingerprint
	}
	if snap.Meta.MigrationVersion != 0 {
		next.MigrationVersion = snap.Meta.MigrationVersion
	}
	if err := s.saveSettingInTx(tx, accessPolicySettingKey, next); err != nil {
		return rollback(err)
	}
	details, _ := json.Marshal(map[string]int{"revision": next.Revision})
	if _, err := tx.Exec(`INSERT INTO access_policy_audit (created_at, revision, actor_user_id, action, details) VALUES (?, ?, ?, ?, ?)`,
		currentTimestamp(), next.Revision, actorUserID, action, string(details)); err != nil {
		return rollback(err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	snap.Meta = next
	return nil
}
