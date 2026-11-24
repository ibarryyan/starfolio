// Package ghclient is the only place that talks to GitHub.
// OAuth uses golang.org/x/oauth2; API calls use the official go-github SDK.
package ghclient

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"starfolio/internal/config"

	"github.com/google/go-github/v61/github"
	"golang.org/x/oauth2"
)

var githubEndpoint = oauth2.Endpoint{
	AuthURL:   "https://github.com/login/oauth/authorize",
	TokenURL:  "https://github.com/login/oauth/access_token",
	AuthStyle: oauth2.AuthStyleInParams,
}

// Client wraps GitHub OAuth and the SDK client factory.
type Client struct{ oauth *oauth2.Config }

func New(cfg config.GitHub) *Client {
	return &Client{oauth: &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		RedirectURL:  cfg.RedirectURL,
		Scopes:       cfg.Scopes,
		Endpoint:     githubEndpoint,
	}}
}

// AuthURL builds the consent screen URL for a CSRF state value.
func (c *Client) AuthURL(state string) string {
	return c.oauth.AuthCodeURL(state)
}

// Exchange trades an authorization code for an access token.
func (c *Client) Exchange(ctx context.Context, code string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tok, err := c.oauth.Exchange(ctx, code)
	if err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

// UserInfo is the small subset of a GitHub profile that we persist.
type UserInfo struct {
	ID        int64
	Login     string
	Name      string
	AvatarURL string
}

// User fetches the authenticated profile.
func (c *Client) User(ctx context.Context, token string) (*UserInfo, error) {
	u, _, err := c.sdk(token).Users.Get(ctx, "")
	if err != nil {
		return nil, err
	}
	return &UserInfo{
		ID:        u.GetID(),
		Login:     u.GetLogin(),
		Name:      u.GetName(),
		AvatarURL: u.GetAvatarURL(),
	}, nil
}

// Star is a normalized starred repository, ready to be persisted.
type Star struct {
	GithubID    int64
	FullName    string
	Name        string
	Owner       string
	Description string
	HTMLURL     string
	Homepage    string
	Language    string
	Topics      string
	Stargazers  int
	Forks       int
	OpenIssues  int
	IsFork      bool
	Archived    bool
	PushedAt    *time.Time
	StarredAt   *time.Time
}

// Starred fetches every starred repository, following pagination to the end.
func (c *Client) Starred(ctx context.Context, token, login string) ([]Star, error) {
	client := c.sdk(token)
	opts := &github.ActivityListStarredOptions{
		ListOptions: github.ListOptions{PerPage: 100, Page: 1},
	}
	var stars []Star
	for {
		page, resp, err := client.Activity.ListStarred(ctx, login, opts)
		if err != nil {
			return nil, err
		}
		for _, item := range page {
			r := item.GetRepository()
			if r == nil {
				continue
			}
			stars = append(stars, Star{
				GithubID:    r.GetID(),
				FullName:    r.GetFullName(),
				Name:        r.GetName(),
				Owner:       r.GetOwner().GetLogin(),
				Description: r.GetDescription(),
				HTMLURL:     r.GetHTMLURL(),
				Homepage:    r.GetHomepage(),
				Language:    r.GetLanguage(),
				Topics:      strings.Join(r.Topics, ","),
				Stargazers:  r.GetStargazersCount(),
				Forks:       r.GetForksCount(),
				OpenIssues:  r.GetOpenIssuesCount(),
				IsFork:      r.GetFork(),
				Archived:    r.GetArchived(),
				PushedAt:    timePtr(r.GetPushedAt()),
				StarredAt:   timePtr(item.GetStarredAt()),
			})
		}
		if resp == nil || resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return stars, nil
}

func (c *Client) sdk(token string) *github.Client {
	return github.NewClient(nil).WithAuthToken(token)
}

// Readme returns the repository's README as UTF-8 text. A repository without
// a README (404) yields an empty string rather than an error.
func (c *Client) Readme(ctx context.Context, token, owner, repo string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	file, _, err := c.sdk(token).Repositories.GetReadme(ctx, owner, repo, nil)
	if err != nil {
		var respErr *github.ErrorResponse
		if errors.As(err, &respErr) && respErr.Response != nil && respErr.Response.StatusCode == http.StatusNotFound {
			return "", nil
		}
		return "", err
	}
	content, err := file.GetContent()
	if err != nil {
		return "", err
	}
	return content, nil
}

func timePtr(t github.Timestamp) *time.Time {
	if t.IsZero() {
		return nil
	}
	v := t.Time
	return &v
}
