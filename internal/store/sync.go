package store

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DefaultSyncInterval is the shortest interval the UI offers: one minute.
const DefaultSyncInterval = 60

// SyncSetting is per-user auto-sync state, plus the outcome of the last run so
// the UI can show a status without a second table. One row per user; a missing
// row simply means "never configured", i.e. disabled with the default interval.
type SyncSetting struct {
	UserID          uint       `gorm:"primaryKey" json:"user_id"`
	Enabled         bool       `json:"enabled"`
	IntervalSeconds int        `json:"interval_seconds"`
	LastRunAt       *time.Time `json:"last_run_at"`
	LastTrigger     string     `gorm:"size:16" json:"last_trigger"` // "manual" / "auto"
	LastStatus      string     `gorm:"size:16" json:"last_status"`  // "ok" / "error" / ""
	LastMessage     string     `gorm:"type:text" json:"last_message"`
	LastCreated     int        `json:"last_created"`
	LastUpdated     int        `json:"last_updated"`
	LastUnstarred   int        `json:"last_unstarred"`
	LastTotal       int        `json:"last_total"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// SyncSetting loads one user's auto-sync configuration, degrading to the
// defaults when the user never touched it.
func (s *Store) SyncSetting(userID uint) (SyncSetting, error) {
	var st SyncSetting
	err := s.DB.Where("user_id = ?", userID).First(&st).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return SyncSetting{UserID: userID, IntervalSeconds: DefaultSyncInterval}, nil
	}
	if err != nil {
		return SyncSetting{}, err
	}
	if st.IntervalSeconds < DefaultSyncInterval {
		st.IntervalSeconds = DefaultSyncInterval
	}
	return st, nil
}

// SaveSyncSetting replaces the whole row (switch, interval and last-run
// snapshot). The HTTP layer uses the narrower SaveSyncConfig / RecordSyncRun
// pair so the two sources of truth cannot clobber each other; this full upsert
// exists for seeding and tests.
func (s *Store) SaveSyncSetting(st SyncSetting) error {
	return s.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"enabled", "interval_seconds", "last_run_at", "last_trigger",
			"last_status", "last_message", "last_created", "last_updated",
			"last_unstarred", "last_total", "updated_at",
		}),
	}).Create(&st).Error
}

// hasSyncSetting checks for the row explicitly. RowsAffected is not reliable
// here: MySQL returns 0 when an UPDATE writes identical values, which would be
// misread as "row missing".
func (s *Store) hasSyncSetting(userID uint) (bool, error) {
	var n int64
	err := s.DB.Model(&SyncSetting{}).Where("user_id = ?", userID).Count(&n).Error
	return n > 0, err
}

// SaveSyncConfig writes only the switch and the interval. It deliberately skips
// the run columns, so a user changing the interval cannot overwrite the result
// of a sync that finished in the meantime.
func (s *Store) SaveSyncConfig(userID uint, enabled bool, intervalSeconds int) error {
	exists, err := s.hasSyncSetting(userID)
	if err != nil {
		return err
	}
	if !exists {
		// DO NOTHING keeps a simultaneous run bookkeeping from turning this
		// insert into a duplicate key error.
		return s.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&SyncSetting{
			UserID: userID, Enabled: enabled, IntervalSeconds: intervalSeconds,
		}).Error
	}
	return s.DB.Model(&SyncSetting{}).Where("user_id = ?", userID).
		Updates(map[string]any{
			"enabled": enabled, "interval_seconds": intervalSeconds, "updated_at": time.Now(),
		}).Error
}

// RecordSyncRun writes only the outcome of a sync run, never the switch.
// Bookkeeping runs concurrently with a user toggling auto-sync; writing back
// the whole row would let a sync that finished a moment later undo the toggle
// the user just made. When no row exists yet it inserts one so the last-run
// badge still has somewhere to live.
func (s *Store) RecordSyncRun(st SyncSetting) error {
	exists, err := s.hasSyncSetting(st.UserID)
	if err != nil {
		return err
	}
	if !exists {
		return s.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&st).Error
	}
	return s.DB.Model(&SyncSetting{}).Where("user_id = ?", st.UserID).
		Updates(map[string]any{
			"last_run_at": st.LastRunAt, "last_trigger": st.LastTrigger,
			"last_status": st.LastStatus, "last_message": st.LastMessage,
			"last_created": st.LastCreated, "last_updated": st.LastUpdated,
			"last_unstarred": st.LastUnstarred, "last_total": st.LastTotal,
		}).Error
}

// DueSyncSettings returns every auto-sync user whose interval has elapsed.
// The comparison runs in Go because the interval is per row and this table is
// tiny on a self-hosted instance — no dialect-specific date math needed.
func (s *Store) DueSyncSettings(now time.Time) ([]SyncSetting, error) {
	var rows []SyncSetting
	if err := s.DB.Where("enabled = ?", true).Find(&rows).Error; err != nil {
		return nil, err
	}
	due := make([]SyncSetting, 0, len(rows))
	for _, r := range rows {
		iv := r.IntervalSeconds
		if iv < DefaultSyncInterval {
			iv = DefaultSyncInterval
		}
		window := time.Duration(iv) * time.Second
		if r.LastRunAt == nil || !now.Before(r.LastRunAt.Add(window)) {
			due = append(due, r)
		}
	}
	return due, nil
}

// LatestLiveSession returns the newest unexpired session of a user. Auto-sync
// borrows its encrypted GitHub token: there is no separate token store.
func (s *Store) LatestLiveSession(userID uint) (*Session, error) {
	var sess Session
	err := s.DB.Where("user_id = ? AND expires_at > ?", userID, time.Now()).
		Order("expires_at DESC").First(&sess).Error
	if err != nil {
		return nil, err
	}
	return &sess, nil
}
