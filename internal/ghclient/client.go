// Package ghclient is the only place that talks to GitHub.
// OAuth uses golang.org/x/oauth2; API calls use the official go-github SDK.
package ghclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"starfolio/internal/config"

	"github.com/google/go-github/v61/github"
	"golang.org/x/oauth2"
)

// apiRoot is the REST root. It is a field on Client so tests can point it at
// a local server; production always uses the public API.
const apiRoot = "https://api.github.com"

var githubEndpoint = oauth2.Endpoint{
	AuthURL:   "https://github.com/login/oauth/authorize",
	TokenURL:  "https://github.com/login/oauth/access_token",
	AuthStyle: oauth2.AuthStyleInParams,
}

// Client wraps GitHub OAuth and the SDK client factory.
type Client struct {
	oauth *oauth2.Config
	api   string // REST base URL without a trailing slash
}

func New(cfg config.GitHub) *Client {
	return &Client{
		oauth: &oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			RedirectURL:  cfg.RedirectURL,
			Scopes:       cfg.Scopes,
			Endpoint:     githubEndpoint,
		},
		api: apiRoot,
	}
}

// WithAPIBase points the client at a different REST root. Tests only.
func (c *Client) WithAPIBase(base string) *Client {
	c.api = strings.TrimSuffix(base, "/")
	return c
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

// StarStatus reports whether the authenticated user currently stars a repo.
func (c *Client) StarStatus(ctx context.Context, token, owner, repo string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	starred, _, err := c.sdk(token).Activity.IsStarred(ctx, owner, repo)
	return starred, err
}

// SetStar stars or unstars a repository for the authenticated user. GitHub
// requires the "public_repo" scope (or repo for private ones) to do this.
func (c *Client) SetStar(ctx context.Context, token, owner, repo string, on bool) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if on {
		_, err := c.sdk(token).Activity.Star(ctx, owner, repo)
		return err
	}
	_, err := c.sdk(token).Activity.Unstar(ctx, owner, repo)
	return err
}

// Scopes reads the OAuth scopes carried by a token from the
// X-OAuth-Scopes header. GitHub only returns that header for OAuth apps, so
// an empty slice with no error means "this token class does not report scopes".
func (c *Client) Scopes(ctx context.Context, token string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api+"/user", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Starfolio")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github user lookup returned %d", resp.StatusCode)
	}
	raw := resp.Header.Get("X-OAuth-Scopes")
	return parseScopes(raw), nil
}

// parseScopes splits an X-OAuth-Scopes header. GitHub separates scopes with
// commas ("repo, user"), but spaces are tolerated too so a hand-built or
// proxied header still parses.
func parseScopes(raw string) []string {
	if raw == "" {
		return []string{}
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' })
	scopes := make([]string, 0, len(fields))
	for _, f := range fields {
		if s := strings.TrimSpace(f); s != "" {
			scopes = append(scopes, s)
		}
	}
	return scopes
}

func (c *Client) sdk(token string) *github.Client {
	client := github.NewClient(nil).WithAuthToken(token)
	if c.api != apiRoot {
		if u, err := url.Parse(c.api + "/"); err == nil {
			client.BaseURL = u
		}
	}
	return client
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
