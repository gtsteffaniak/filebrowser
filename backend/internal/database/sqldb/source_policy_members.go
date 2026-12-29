package sqldb

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
)

// EnsureAccessGroup returns the id of a matching group, creating one if needed.
func (s *SQLStore) EnsureAccessSource(canonicalPath, displayName string) (string, error) {
	if displayName == "" {
		displayName = canonicalPath
	}
	var id string
	err := s.db.QueryRow(`SELECT id FROM access_sources WHERE canonical_path = ?`, canonicalPath).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return "", err
	}
	n, nerr := utils.RandomUint64ID()
	if nerr != nil {
		return "", nerr
	}
	id = fmt.Sprintf("src-%d", n)
	_, err = s.db.Exec(
		`INSERT INTO access_sources (id, canonical_path, display_name, active) VALUES (?, ?, ?, 1)`,
		id, canonicalPath, displayName,
	)
	if err != nil {
		return "", fmt.Errorf("insert access_sources: %w", err)
	}
	return id, nil
}

func (s *SQLStore) EnsureAccessGroup(g access.AccessGroup) (string, error) {
	if g.ExternalKey == "" {
		g.ExternalKey = g.Name
	}
	var id string
	err := s.db.QueryRow(
		`SELECT id FROM access_groups WHERE origin = ? AND provider_id = ? AND external_key = ?`,
		g.Origin, g.ProviderID, g.ExternalKey,
	).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return "", err
	}
	if g.ID == "" {
		n, nerr := utils.RandomUint64ID()
		if nerr != nil {
			return "", nerr
		}
		g.ID = fmt.Sprintf("g-%d", n)
	}
	if g.Name == "" {
		g.Name = g.ExternalKey
	}
	inactive := 0
	if g.Inactive {
		inactive = 1
	}
	_, err = s.db.Exec(
		`INSERT INTO access_groups (id, name, origin, provider_id, external_key, inactive) VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(origin, provider_id, external_key) DO NOTHING`,
		g.ID, g.Name, g.Origin, g.ProviderID, g.ExternalKey, inactive,
	)
	if err != nil {
		return "", fmt.Errorf("insert access_groups: %w", err)
	}
	err = s.db.QueryRow(
		`SELECT id FROM access_groups WHERE origin = ? AND provider_id = ? AND external_key = ?`,
		g.Origin, g.ProviderID, g.ExternalKey,
	).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("load access_groups: %w", err)
	}
	return id, nil
}

func (s *SQLStore) UpsertAccessMembership(userID, groupID, provenance string) error {
	_, err := s.db.Exec(
		`INSERT INTO access_memberships (user_id, group_id, provenance) VALUES (?, ?, ?)
		 ON CONFLICT(user_id, group_id) DO UPDATE SET provenance = excluded.provenance`,
		userID, groupID, provenance,
	)
	return err
}

// InsertAccessMembershipIfAbsent adds a membership without changing an existing row's provenance.
func (s *SQLStore) InsertAccessMembershipIfAbsent(userID, groupID, provenance string) error {
	_, err := s.db.Exec(
		`INSERT INTO access_memberships (user_id, group_id, provenance) VALUES (?, ?, ?)
		 ON CONFLICT(user_id, group_id) DO NOTHING`,
		userID, groupID, provenance,
	)
	return err
}

func (s *SQLStore) DeleteAccessMembership(userID, groupID string) error {
	_, err := s.db.Exec(`DELETE FROM access_memberships WHERE user_id = ? AND group_id = ?`, userID, groupID)
	return err
}

func (s *SQLStore) DeleteAccessMembershipsForGroup(groupID string) error {
	_, err := s.db.Exec(`DELETE FROM access_memberships WHERE group_id = ?`, groupID)
	return err
}

func (s *SQLStore) DeleteAccessBindingsForGroup(groupID string) error {
	_, err := s.db.Exec(`DELETE FROM access_bindings WHERE group_id = ?`, groupID)
	return err
}

func (s *SQLStore) DeleteAccessGroup(groupID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Exec(`DELETE FROM access_memberships WHERE group_id = ?`, groupID); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM access_bindings WHERE group_id = ?`, groupID); err != nil {
		return err
	}
	if _, err = tx.Exec(
		`DELETE FROM access_overrides WHERE principal_kind = ? AND principal_id = ?`,
		access.PrincipalGroup, groupID,
	); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM access_groups WHERE id = ?`, groupID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) DeleteAccessBindings(sourceID, groupID string) error {
	_, err := s.db.Exec(`DELETE FROM access_bindings WHERE source_id = ? AND group_id = ?`, sourceID, groupID)
	return err
}

func (s *SQLStore) DeleteAccessBinding(sourceID, groupID, root string) error {
	if root == "" {
		root = "/"
	}
	_, err := s.db.Exec(
		`DELETE FROM access_bindings WHERE source_id = ? AND group_id = ? AND root_template = ?`,
		sourceID, groupID, root,
	)
	return err
}

func (s *SQLStore) EnsureAccessBinding(sourceID, groupID, root string, actions access.FileActions) error {
	if root == "" {
		root = "/"
	}
	var id string
	err := s.db.QueryRow(
		`SELECT id FROM access_bindings WHERE source_id = ? AND group_id = ? AND root_template = ?`,
		sourceID, groupID, root,
	).Scan(&id)
	if err == nil {
		raw, merr := json.Marshal(actions)
		if merr != nil {
			return merr
		}
		_, err = s.db.Exec(`UPDATE access_bindings SET actions = ? WHERE id = ?`, raw, id)
		return err
	}
	if err != sql.ErrNoRows {
		return err
	}
	n, nerr := utils.RandomUint64ID()
	if nerr != nil {
		return nerr
	}
	raw, merr := json.Marshal(actions)
	if merr != nil {
		return merr
	}
	_, err = s.db.Exec(
		`INSERT INTO access_bindings (id, source_id, group_id, root_template, actions) VALUES (?, ?, ?, ?, ?)`,
		fmt.Sprintf("b-%d", n), sourceID, groupID, root, raw,
	)
	return err
}
