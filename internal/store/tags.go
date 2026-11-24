package store

import (
	"errors"

	"gorm.io/gorm"
)

// ListTags returns a user's tags with a repository count for each.
func (s *Store) ListTags(userID uint) ([]Tag, error) {
	var tags []Tag
	if err := s.DB.Where("user_id = ?", userID).Order("name").Find(&tags).Error; err != nil {
		return nil, err
	}
	var counts []struct {
		TagID uint `gorm:"column:tag_id"`
		Count int  `gorm:"column:c"`
	}
	err := s.DB.Raw(`
		SELECT rt.tag_id AS tag_id, COUNT(*) AS c
		FROM repository_tags rt
		JOIN repositories r ON r.id = rt.repository_id
		WHERE r.user_id = ?
		GROUP BY rt.tag_id`, userID).Scan(&counts).Error
	if err != nil {
		return nil, err
	}
	byID := make(map[uint]int, len(counts))
	for _, c := range counts {
		byID[c.TagID] = c.Count
	}
	for i := range tags {
		tags[i].Count = byID[tags[i].ID]
	}
	return tags, nil
}

// CreateTag adds a label. Name must be unique per user.
func (s *Store) CreateTag(t *Tag) error {
	return s.DB.Create(t).Error
}

// UpdateTag renames or recolors a label.
func (s *Store) UpdateTag(userID, id uint, name, color string) error {
	update := map[string]any{}
	if name != "" {
		update["name"] = name
	}
	if color != "" {
		update["color"] = color
	}
	if len(update) == 0 {
		return nil
	}
	return s.DB.Model(&Tag{}).Where("id = ? AND user_id = ?", id, userID).Updates(update).Error
}

// DeleteTag removes a label and detaches it from every repository.
func (s *Store) DeleteTag(userID, id uint) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ? AND user_id = ?", id, userID).Delete(&Tag{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Exec("DELETE FROM repository_tags WHERE tag_id = ?", id).Error
	})
}

// SetRepoTags replaces the tags of one repository (many-to-many).
func (s *Store) SetRepoTags(userID, repoID uint, tagIDs []uint) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var repo Repository
		if err := tx.Where("id = ? AND user_id = ?", repoID, userID).First(&repo).Error; err != nil {
			return err
		}
		var tags []Tag
		if len(tagIDs) > 0 {
			if err := tx.Where("id IN ? AND user_id = ?", tagIDs, userID).Find(&tags).Error; err != nil {
				return err
			}
			if len(tags) != len(unique(tagIDs)) {
				return errors.New("one or more tags do not belong to this user")
			}
		}
		return tx.Model(&repo).Association("Tags").Replace(tags)
	})
}

func unique(ids []uint) []uint {
	seen := make(map[uint]bool, len(ids))
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
