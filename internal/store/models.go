package store

import "time"

// User is a GitHub account that has logged in at least once.
type User struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	GithubID  int64     `gorm:"uniqueIndex;not null" json:"github_id"`
	Login     string    `gorm:"size:100;uniqueIndex;not null" json:"login"`
	Name      string    `gorm:"size:200" json:"name"`
	AvatarURL string    `gorm:"size:512" json:"avatar_url"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Repository is one starred GitHub repository belonging to one user.
// Note, Starred and Tags are user-owned and are never overwritten by a sync.
type Repository struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	UserID      uint       `gorm:"uniqueIndex:uk_user_repo;not null" json:"user_id"`
	GithubID    int64      `gorm:"uniqueIndex:uk_user_repo;not null" json:"github_id"`
	FullName    string     `gorm:"size:255" json:"full_name"`
	Name        string     `gorm:"size:255" json:"name"`
	Owner       string     `gorm:"size:100" json:"owner"`
	Description string     `gorm:"type:text" json:"description"`
	HTMLURL     string     `gorm:"size:512" json:"html_url"`
	Homepage    string     `gorm:"size:512" json:"homepage"`
	Language    string     `gorm:"size:80;index" json:"language"`
	Topics      string     `gorm:"type:text" json:"topics"` // comma separated
	Stargazers  int        `json:"stargazers"`
	Forks       int        `json:"forks"`
	OpenIssues  int        `json:"open_issues"`
	IsFork      bool       `json:"is_fork"`
	Archived    bool       `json:"archived"`
	PushedAt    *time.Time `json:"pushed_at"`
	StarredAt   *time.Time `json:"starred_at"`
	Starred     bool       `gorm:"default:true;index" json:"starred"`
	Note        string     `gorm:"type:text" json:"note"`
	// Category is a fixed-set AI label (slug). Empty means "not classified".
	Category string `gorm:"size:40;index" json:"category"`
	// AISummary caches the JSON summary generated from the README.
	AISummary   string     `gorm:"type:text" json:"ai_summary"`
	AISummaryAt *time.Time `json:"ai_summary_at"`
	Tags        []Tag      `gorm:"many2many:repository_tags" json:"tags"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// RepoSummary caches an AI summary per repository, shared by every user: the
// text depends only on the repository, so a trending row can be summarized
// once even when nobody has starred it yet.
type RepoSummary struct {
	FullName    string    `gorm:"primaryKey;size:255" json:"full_name"`
	Summary     string    `gorm:"type:text" json:"summary"` // the ai.Summary JSON
	GeneratedAt time.Time `json:"generated_at"`
}

// Tag is a user-defined label. The same name may be used by different users.
type Tag struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"uniqueIndex:uk_user_tag;not null" json:"user_id"`
	Name      string    `gorm:"size:60;uniqueIndex:uk_user_tag;not null" json:"name"`
	Color     string    `gorm:"size:16" json:"color"`
	CreatedAt time.Time `json:"created_at"`
	Count     int       `gorm:"-" json:"count"`
}

// Session is a server-side login record. Token holds the encrypted GitHub token.
type Session struct {
	ID        string    `gorm:"primaryKey;size:64" json:"-"` // sha256 of the cookie value
	UserID    uint      `gorm:"index;not null" json:"-"`
	Token     string    `gorm:"type:text;not null" json:"-"`
	ExpiresAt time.Time `gorm:"index" json:"-"`
	CreatedAt time.Time `json:"-"`
}
