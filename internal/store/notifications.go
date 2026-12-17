package store

import (
	"database/sql"
)

// Notification is an in-app alert about provider/model problems (quota
// exhaustion, auth failures, slow models, etc.).
type Notification struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`      // quota | auth | slow | network | rate_limit | other
	Severity  string `json:"severity"`  // error | warning | info
	Title     string `json:"title"`
	Message   string `json:"message"`
	ProviderID int64 `json:"providerId"`
	ModelID   int64  `json:"modelId"`
	ProviderName string `json:"providerName"`
	ModelName string `json:"modelName"`
	Read      bool   `json:"read"`
	CreatedAt string `json:"createdAt"`
}

// InsertNotification stores a new alert and fills its ID.
func (s *Store) InsertNotification(n *Notification) error {
	if n.Severity == "" {
		n.Severity = "warning"
	}
	if n.CreatedAt == "" {
		n.CreatedAt = now()
	}
	res, err := s.db.Exec(`INSERT INTO notifications(kind, severity, title, message, provider_id, model_id, read, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.Kind, n.Severity, n.Title, n.Message, nullableID(n.ProviderID), nullableID(n.ModelID), boolInt(n.Read), n.CreatedAt, n.CreatedAt)
	if err != nil {
		return err
	}
	n.ID, err = res.LastInsertId()
	return err
}

// ListNotifications returns notifications newest first.
func (s *Store) ListNotifications(limit int) ([]Notification, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT n.id, n.kind, n.severity, n.title, n.message,
		COALESCE(n.provider_id, 0), COALESCE(n.model_id, 0), COALESCE(p.name, ''), COALESCE(m.upstream_model_id, ''),
		n.read, n.created_at
		FROM notifications n
		LEFT JOIN providers p ON p.id = n.provider_id
		LEFT JOIN models m ON m.id = n.model_id
		ORDER BY n.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Notification
	for rows.Next() {
		var n Notification
		var read int
		if err := rows.Scan(&n.ID, &n.Kind, &n.Severity, &n.Title, &n.Message,
			&n.ProviderID, &n.ModelID, &n.ProviderName, &n.ModelName, &read, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.Read = read != 0
		out = append(out, n)
	}
	return out, rows.Err()
}

// UnreadNotificationCount returns the count of unread notifications.
func (s *Store) UnreadNotificationCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE read = 0`).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}

// MarkNotificationRead marks one notification as read.
func (s *Store) MarkNotificationRead(id int64) error {
	_, err := s.db.Exec(`UPDATE notifications SET read = 1, updated_at = ? WHERE id = ?`, now(), id)
	return err
}

// MarkAllNotificationsRead marks every notification as read.
func (s *Store) MarkAllNotificationsRead() error {
	_, err := s.db.Exec(`UPDATE notifications SET read = 1, updated_at = ? WHERE read = 0`, now())
	return err
}

// DeleteNotification removes a notification and queues a sync tombstone.
func (s *Store) DeleteNotification(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	var sid string
	if err := tx.QueryRow(`SELECT COALESCE(sync_id, '') FROM notifications WHERE id = ?`, id).Scan(&sid); err != nil {
		_ = tx.Rollback()
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	if sid != "" {
		if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES('notification', ?, ?, 0)
			ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, sid, now()); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM notifications WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ClearNotifications removes all notifications and queues sync tombstones.
func (s *Store) ClearNotifications() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	ts := now()
	rows, err := tx.Query(`SELECT sync_id FROM notifications WHERE sync_id <> ''`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	var ids []string
	for rows.Next() {
		var sid string
		if scanErr := rows.Scan(&sid); scanErr == nil {
			ids = append(ids, sid)
		}
	}
	_ = rows.Close()
	for _, sid := range ids {
		if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES('notification', ?, ?, 0)
			ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, sid, ts); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM notifications`); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
