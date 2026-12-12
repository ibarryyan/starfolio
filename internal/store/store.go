// Package store owns the database schema and every SQL query in the project.
package store

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"starfolio/internal/config"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Store is the only database entry point used by the HTTP layer.
type Store struct{ DB *gorm.DB }

// gormLogWriter routes GORM warnings (slow queries, errors) into the same
// structured stream as everything else, so they land in the log files too.
type gormLogWriter struct{ log *slog.Logger }

func (w gormLogWriter) Printf(format string, args ...any) {
	w.log.Warn("gorm", "detail", fmt.Sprintf(format, args...))
}

// Open connects to SQLite (default) or MySQL and applies the schema.
func Open(cfg config.Config, log *slog.Logger) (*Store, error) {
	var dialector gorm.Dialector
	switch cfg.Driver {
	case "sqlite":
		if err := os.MkdirAll(filepath.Dir(cfg.DSN), 0o755); err != nil {
			return nil, err
		}
		// Pure-Go SQLite driver: no CGO, no system library required.
		dialector = sqlite.Open(cfg.DSN + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	case "mysql":
		dialector = mysql.Open(cfg.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver %q", cfg.Driver)
	}

	gormLog := logger.New(gormLogWriter{log}, logger.Config{
		SlowThreshold:             200 * time.Millisecond,
		LogLevel:                  logger.Warn,
		IgnoreRecordNotFoundError: true,
	})
	db, err := gorm.Open(dialector, &gorm.Config{Logger: gormLog})
	if err != nil {
		return nil, err
	}
	if err := db.AutoMigrate(&User{}, &Repository{}, &Tag{}, &Session{}, &SyncSetting{}, &RepoSummary{}, &ImportBatch{}); err != nil {
		return nil, err
	}
	return &Store{DB: db}, nil
}

// --- sessions ---------------------------------------------------------------

const SessionTTL = 30 * 24 * time.Hour

// CreateSession persists a login. rawID is only ever held by the browser cookie.
func (s *Store) CreateSession(rawID string, userID uint, encryptedToken string) error {
	return s.DB.Create(&Session{
		ID:        hashID(rawID),
		UserID:    userID,
		Token:     encryptedToken,
		ExpiresAt: time.Now().Add(SessionTTL),
		CreatedAt: time.Now(),
	}).Error
}

// GetSession returns a live session, if any.
func (s *Store) GetSession(rawID string) (*Session, error) {
	var sess Session
	err := s.DB.Where("id = ? AND expires_at > ?", hashID(rawID), time.Now()).First(&sess).Error
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

// DeleteSession logs a single device out.
func (s *Store) DeleteSession(rawID string) error {
	return s.DB.Delete(&Session{}, "id = ?", hashID(rawID)).Error
}

// DeleteAllSessions is used when an ephemeral session key makes old tokens unreadable.
func (s *Store) DeleteAllSessions() error {
	return s.DB.Where("1 = 1").Delete(&Session{}).Error
}

// --- users ------------------------------------------------------------------

// UpsertUser creates or refreshes a GitHub account, keyed by its immutable ID.
func (s *Store) UpsertUser(u *User) error {
	var existing User
	err := s.DB.Where("github_id = ?", u.GithubID).First(&existing).Error
	if err == gorm.ErrRecordNotFound {
		return s.DB.Create(u).Error
	}
	if err != nil {
		return err
	}
	u.ID = existing.ID
	return s.DB.Model(&existing).Select("login", "name", "avatar_url").Updates(u).Error
}

// GetUser loads a user by primary key.
func (s *Store) GetUser(id uint) (*User, error) {
	var u User
	if err := s.DB.First(&u, id).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// CountUsers returns how many GitHub accounts have ever signed in. It backs the
// public "users" readout, so it must stay cheap: one COUNT over a small table.
func (s *Store) CountUsers() (int64, error) {
	var n int64
	err := s.DB.Model(&User{}).Count(&n).Error
	return n, err
}
