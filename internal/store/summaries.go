package store

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// --- shared AI summaries ----------------------------------------------------

// GetSharedSummary returns the cached summary JSON for a repository, plus when
// it was generated. A miss returns an empty string, not an error.
func (s *Store) GetSharedSummary(fullName string) (string, time.Time, error) {
	var row RepoSummary
	err := s.DB.Where("full_name = ?", fullName).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, err
	}
	return row.Summary, row.GeneratedAt, nil
}

// SaveSharedSummary upserts the summary JSON. The same repository is shared by
// every user, so a concurrent write is a plain overwrite of equal content.
func (s *Store) SaveSharedSummary(fullName, summary string) error {
	return s.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "full_name"}},
		DoUpdates: clause.AssignmentColumns([]string{"summary", "generated_at"}),
	}).Create(&RepoSummary{
		FullName:    fullName,
		Summary:     summary,
		GeneratedAt: time.Now(),
	}).Error
}

// CopySummaryToLibrary fills a library row's per-repo cache from the shared
// one, so a hover on the card after starring does not regenerate the text.
func (s *Store) CopySummaryToLibrary(userID uint, fullName, summary string) error {
	now := time.Now()
	return s.DB.Model(&Repository{}).
		Where("user_id = ? AND full_name = ? AND (ai_summary = '' OR ai_summary IS NULL)", userID, fullName).
		Updates(map[string]any{"ai_summary": summary, "ai_summary_at": &now}).Error
}
