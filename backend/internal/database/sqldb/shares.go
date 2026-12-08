package sqldb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
)

func marshalShareSettings(link *share.Share) ([]byte, error) {
	return json.Marshal(link.ShareSettings)
}

func unmarshalShareSettings(data []byte, link *share.Share) error {
	if len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, &link.ShareSettings)
}

func shareUserIDDB(id uint64) string {
	return strconv.FormatUint(id, 10)
}

func scanShareUserID(s string, dest *uint64) error {
	if s == "" {
		*dest = 0
		return nil
	}
	u, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return fmt.Errorf("parse share user_id: %w", err)
	}
	*dest = u
	return nil
}

// GetShareByHash retrieves a share by hash
func (s *SQLStore) GetShareByHash(hash string) (*share.Share, error) {
	query := `SELECT ` + shareSelectColumns + ` FROM shares WHERE hash = ?`

	var link share.Share
	var userIDStr string
	var userDownloadsJSON, shareSettingsJSON []byte

	err := s.db.QueryRow(query, hash).Scan(
		&link.Hash,
		&link.Alias,
		&userIDStr,
		&link.SourcePath,
		&link.Path,
		&link.Expire,
		&link.Downloads,
		&link.PasswordHash,
		&userDownloadsJSON,
		&shareSettingsJSON,
		&link.Version,
	)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("share not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get share: %w", err)
	}
	if err := scanShareUserID(userIDStr, &link.UserID); err != nil {
		return nil, err
	}

	if userDownloadsJSON != nil {
		if err := json.Unmarshal(userDownloadsJSON, &link.UserDownloads); err != nil {
			return nil, fmt.Errorf("failed to unmarshal user downloads: %w", err)
		}
	}
	if err := unmarshalShareSettings(shareSettingsJSON, &link); err != nil {
		return nil, fmt.Errorf("failed to unmarshal share settings: %w", err)
	}

	return &link, nil
}

// ShareHashExists reports whether an identifier is already used by a persisted share, either
// as a share's internal hash or as its custom alias. Expired shares are included.
func (s *SQLStore) ShareHashExists(identifier string) (bool, error) {
	var exists int
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM shares WHERE hash = ? OR alias = ?)`, identifier, identifier).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check share hash: %w", err)
	}
	return exists == 1, nil
}

// GetSharesByUserID retrieves all non-expired shares for an owner user id.
func (s *SQLStore) GetSharesByUserID(userID uint64) ([]*share.Share, error) {
	now := time.Now().Unix()
	query := `SELECT ` + shareSelectColumns + ` FROM shares WHERE user_id = ? AND (expire = 0 OR expire > ?) 
			  ORDER BY path`

	rows, err := s.db.Query(query, shareUserIDDB(userID), now)
	if err != nil {
		return nil, fmt.Errorf("failed to get shares by user id: %w", err)
	}
	defer rows.Close()

	return s.scanShares(rows)
}

// GetSharesBySourcePath retrieves shares for a specific source and path
func (s *SQLStore) GetSharesBySourcePath(source, path string) ([]*share.Share, error) {
	query := `SELECT ` + shareSelectColumns + ` FROM shares WHERE source = ? AND path = ? ORDER BY hash`

	rows, err := s.db.Query(query, source, path)
	if err != nil {
		return nil, fmt.Errorf("failed to get shares by source/path: %w", err)
	}
	defer rows.Close()

	return s.scanShares(rows)
}

// GetSharesBySourcePathUser retrieves shares for a specific source, path, and owner user id.
func (s *SQLStore) GetSharesBySourcePathUser(source, path string, userID uint64) ([]*share.Share, error) {
	now := time.Now().Unix()
	query := `SELECT ` + shareSelectColumns + ` FROM shares WHERE source = ? AND path = ? AND user_id = ? 
			  AND (expire = 0 OR expire > ?) ORDER BY hash`

	rows, err := s.db.Query(query, source, path, shareUserIDDB(userID), now)
	if err != nil {
		return nil, fmt.Errorf("failed to get shares: %w", err)
	}
	defer rows.Close()

	return s.scanShares(rows)
}

// GetPermanentShare retrieves a permanent share (expire = 0) for source, path, and owner.
func (s *SQLStore) GetPermanentShare(source, path string, userID uint64) (*share.Share, error) {
	query := `SELECT ` + shareSelectColumns + ` FROM shares WHERE source = ? AND path = ? AND user_id = ? AND expire = 0
			  LIMIT 1`

	var link share.Share
	var userIDStr string
	var userDownloadsJSON, shareSettingsJSON []byte

	err := s.db.QueryRow(query, source, path, shareUserIDDB(userID)).Scan(
		&link.Hash,
		&link.Alias,
		&userIDStr,
		&link.SourcePath,
		&link.Path,
		&link.Expire,
		&link.Downloads,
		&link.PasswordHash,
		&userDownloadsJSON,
		&shareSettingsJSON,
		&link.Version,
	)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("permanent share not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get permanent share: %w", err)
	}
	if err := scanShareUserID(userIDStr, &link.UserID); err != nil {
		return nil, err
	}

	if userDownloadsJSON != nil {
		if err := json.Unmarshal(userDownloadsJSON, &link.UserDownloads); err != nil {
			return nil, fmt.Errorf("failed to unmarshal user downloads: %w", err)
		}
	}
	if err := unmarshalShareSettings(shareSettingsJSON, &link); err != nil {
		return nil, fmt.Errorf("failed to unmarshal share settings: %w", err)
	}

	return &link, nil
}

// ListAllShares loads shares into the in-memory cache: active shares and kept-expired rows.
func (s *SQLStore) ListAllShares() ([]*share.Share, error) {
	query := `SELECT ` + shareSelectColumns + ` FROM shares ORDER BY path`

	rows, err := s.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("failed to list shares: %w", err)
	}
	defer rows.Close()

	all, err := s.scanShares(rows)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	out := make([]*share.Share, 0, len(all))
	for _, link := range all {
		if link == nil {
			continue
		}
		if link.Expire == 0 || link.Expire > now || link.KeepAfterExpiration {
			out = append(out, link)
		}
	}
	return out, nil
}

// SaveShare inserts or updates a share
func (s *SQLStore) SaveShare(link *share.Share) error {
	userDownloadsJSON, err := json.Marshal(link.UserDownloads)
	if err != nil {
		return fmt.Errorf("failed to marshal user downloads: %w", err)
	}
	shareSettingsJSON, err := marshalShareSettings(link)
	if err != nil {
		return fmt.Errorf("failed to marshal share settings: %w", err)
	}

	hasLegacyToken, err := s.sharesHasLegacyTokenColumn()
	if err != nil {
		return fmt.Errorf("failed to inspect shares schema: %w", err)
	}

	legacyToken := ""
	if hasLegacyToken {
		legacyToken, err = s.legacyShareToken(link.Hash)
		if err != nil {
			return err
		}
	}

	var query string
	var args []any
	if hasLegacyToken {
		query = `INSERT OR REPLACE INTO shares 
			  (hash, alias, user_id, source, path, expire, downloads, password_hash, 
			   token, user_downloads, share_settings, version) 
			  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		args = []any{
			link.Hash,
			link.Alias,
			shareUserIDDB(link.UserID),
			link.SourcePath,
			link.Path,
			link.Expire,
			link.Downloads,
			link.PasswordHash,
			legacyToken,
			userDownloadsJSON,
			shareSettingsJSON,
			link.Version,
		}
	} else {
		query = `INSERT OR REPLACE INTO shares 
			  (hash, alias, user_id, source, path, expire, downloads, password_hash, 
			   user_downloads, share_settings, version) 
			  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		args = []any{
			link.Hash,
			link.Alias,
			shareUserIDDB(link.UserID),
			link.SourcePath,
			link.Path,
			link.Expire,
			link.Downloads,
			link.PasswordHash,
			userDownloadsJSON,
			shareSettingsJSON,
			link.Version,
		}
	}

	_, err = s.db.Exec(query, args...)
	if err != nil {
		return fmt.Errorf("failed to save share: %w", err)
	}

	return nil
}

// DeleteShare deletes a share by hash
func (s *SQLStore) DeleteShare(hash string) error {
	query := `DELETE FROM shares WHERE hash = ?`
	result, err := s.db.Exec(query, hash)
	if err != nil {
		return fmt.Errorf("failed to delete share: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("share not found")
	}

	return nil
}

// DeleteExpiredShares deletes all expired shares
func (s *SQLStore) DeleteExpiredShares() (int64, error) {
	now := time.Now().Unix()
	query := `DELETE FROM shares WHERE expire > 0 AND expire <= ?`
	result, err := s.db.Exec(query, now)
	if err != nil {
		return 0, fmt.Errorf("failed to delete expired shares: %w", err)
	}

	return result.RowsAffected()
}

// UpdateSharePath updates the path for a specific share
func (s *SQLStore) UpdateSharePath(hash, newPath string) error {
	query := `UPDATE shares SET path = ? WHERE hash = ?`
	_, err := s.db.Exec(query, newPath, hash)
	if err != nil {
		return fmt.Errorf("failed to update share path: %w", err)
	}
	return nil
}

// UpdateSharesPaths updates paths for shares when a resource is moved
func (s *SQLStore) UpdateSharesPaths(oldSource, oldPath, newSource, newPath string) error {
	query := `UPDATE shares SET source = ?, path = ? WHERE source = ? AND path = ?`
	_, err := s.db.Exec(query, newSource, newPath, oldSource, oldPath)
	if err != nil {
		return fmt.Errorf("failed to update shares paths: %w", err)
	}
	return nil
}

func (s *SQLStore) scanShares(rows *sql.Rows) ([]*share.Share, error) {
	var shares []*share.Share
	for rows.Next() {
		var link share.Share
		var userIDStr string
		var userDownloadsJSON, shareSettingsJSON []byte

		err := rows.Scan(
			&link.Hash,
			&link.Alias,
			&userIDStr,
			&link.SourcePath,
			&link.Path,
			&link.Expire,
			&link.Downloads,
			&link.PasswordHash,
			&userDownloadsJSON,
			&shareSettingsJSON,
			&link.Version,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan share: %w", err)
		}
		if err := scanShareUserID(userIDStr, &link.UserID); err != nil {
			return nil, err
		}

		if userDownloadsJSON != nil {
			if err := json.Unmarshal(userDownloadsJSON, &link.UserDownloads); err != nil {
				return nil, fmt.Errorf("failed to unmarshal user downloads: %w", err)
			}
		}
		if err := unmarshalShareSettings(shareSettingsJSON, &link); err != nil {
			return nil, fmt.Errorf("failed to unmarshal share settings: %w", err)
		}

		shares = append(shares, &link)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating shares: %w", err)
	}

	return shares, nil
}
