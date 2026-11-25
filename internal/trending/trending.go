// Package trending reads GitHub's public Trending page and turns it into
// structured rows. GitHub has no official trending API, so the page itself is
// the only source; parsing is therefore deliberately tolerant of layout drift.
package trending

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

// Period is one of GitHub's three trending windows.
type Period string

const (
	Daily   Period = "daily"
	Weekly  Period = "weekly"
	Monthly Period = "monthly"
)

// ValidPeriod maps a query string to a Period. Unknown values are rejected so
// the upstream URL can never be steered elsewhere.
func ValidPeriod(raw string) (Period, bool) {
	switch Period(strings.ToLower(strings.TrimSpace(raw))) {
	case Daily:
		return Daily, true
	case Weekly:
		return Weekly, true
	case Monthly:
		return Monthly, true
	default:
		return "", false
	}
}

// Repo is one trending row.
type Repo struct {
	Rank          int    `json:"rank"`
	FullName      string `json:"full_name"`
	Owner         string `json:"owner"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Language      string `json:"language"`
	LanguageColor string `json:"language_color"`
	Stars         int    `json:"stars"`  // total stargazers
	Gained        int    `json:"gained"` // new stars in the period
	HTMLURL       string `json:"html_url"`
}

const (
	trendingURL = "https://github.com/trending?since="
	userAgent   = "Starfolio/1.0 (+https://github.com/) trending reader"
	defaultTTL  = 10 * time.Minute
)

type cacheEntry struct {
	at    time.Time
	repos []Repo
}

// Client fetches and caches trending lists. GitHub throttles unauthenticated
// page requests, so one snapshot serves every visitor for ttl.
type Client struct {
	hc      *http.Client
	ttl     time.Duration
	mu      sync.Mutex
	entries map[Period]cacheEntry
	locks   map[Period]*sync.Mutex
	nowFunc func() time.Time
	baseURL string
}

func New() *Client {
	return NewWithSource(trendingURL, defaultTTL)
}

// NewWithSource builds a client against an arbitrary page source prefix, which
// is how tests serve a saved snapshot without touching the network.
func NewWithSource(urlPrefix string, ttl time.Duration) *Client {
	if ttl <= 0 {
		ttl = defaultTTL
	}
	return &Client{
		hc:      &http.Client{Timeout: 20 * time.Second},
		ttl:     ttl,
		entries: make(map[Period]cacheEntry),
		locks:   make(map[Period]*sync.Mutex),
		nowFunc: time.Now,
		baseURL: urlPrefix,
	}
}

func (c *Client) periodLock(p Period) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.locks[p] == nil {
		c.locks[p] = &sync.Mutex{}
	}
	return c.locks[p]
}

// Fetch returns the trending list for a period, newest snapshot first. Only one
// upstream request is made per period per ttl, no matter how many callers ask.
func (c *Client) Fetch(ctx context.Context, p Period, limit int) ([]Repo, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 25 {
		limit = 25
	}

	lock := c.periodLock(p)
	lock.Lock()
	defer lock.Unlock()

	c.mu.Lock()
	entry, ok := c.entries[p]
	c.mu.Unlock()
	if ok && c.nowFunc().Sub(entry.at) < c.ttl {
		return trim(entry.repos, limit), nil
	}

	repos, err := c.scrape(ctx, p)
	if err != nil {
		// A stale snapshot beats an error page: serve it rather than fail.
		if ok {
			return trim(entry.repos, limit), nil
		}
		return nil, err
	}
	c.mu.Lock()
	c.entries[p] = cacheEntry{at: c.nowFunc(), repos: repos}
	c.mu.Unlock()
	return trim(repos, limit), nil
}

func trim(repos []Repo, limit int) []Repo {
	if len(repos) > limit {
		return repos[:limit]
	}
	return repos
}

func (c *Client) scrape(ctx context.Context, p Period) ([]Repo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+string(p), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github trending returned %d", resp.StatusCode)
	}
	return Parse(resp.Body)
}

// Parse extracts every trending row from the page markup.
func Parse(r io.Reader) ([]Repo, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}
	var repos []Repo
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "article" && hasClass(n, "Box-row") {
			if repo, ok := parseArticle(n); ok {
				repos = append(repos, repo)
			}
			return // the article is a self-contained row
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)

	repos = dedupe(repos)
	if len(repos) == 0 {
		return nil, errors.New("trending 页面结构解析失败，可能已改版")
	}
	for i := range repos {
		repos[i].Rank = i + 1
	}
	return repos, nil
}

// parseArticle pulls the handful of fields we surface from one <article>.
func parseArticle(article *html.Node) (Repo, bool) {
	var repo Repo

	// Headline: <h2 class="h3 lh-condensed"><a href="/owner/name">...
	h2 := findNode(article, func(n *html.Node) bool {
		return n.Data == "h2" && hasClass(n, "lh-condensed")
	})
	if h2 == nil {
		return repo, false
	}
	link := findNode(h2, func(n *html.Node) bool {
		return n.Data == "a" && strings.HasPrefix(attr(n, "href"), "/")
	})
	if link == nil {
		return repo, false
	}
	full := strings.Trim(strings.TrimPrefix(attr(link, "href"), "/"), " ")
	if strings.Count(full, "/") != 1 {
		return repo, false
	}
	parts := strings.SplitN(full, "/", 2)
	repo.Owner, repo.Name = parts[0], parts[1]
	repo.FullName = repo.Owner + "/" + repo.Name
	repo.HTMLURL = "https://github.com/" + repo.FullName

	// Description paragraph (absent for repos without one).
	if p := findNode(article, func(n *html.Node) bool {
		return n.Data == "p" && hasClass(n, "my-1") && hasClass(n, "color-fg-muted")
	}); p != nil {
		repo.Description = collapse(text(p))
	}

	// Language + its dot colour live in adjacent spans.
	if lang := findNode(article, func(n *html.Node) bool {
		return attr(n, "itemprop") == "programmingLanguage"
	}); lang != nil {
		repo.Language = strings.TrimSpace(text(lang))
	}
	repo.LanguageColor = languageColor(article)

	// Totals: the stargazers link carries the plain star count.
	if a := findNode(article, func(n *html.Node) bool {
		return n.Data == "a" && strings.HasSuffix(attr(n, "href"), "/stargazers")
	}); a != nil {
		repo.Stars = leadingInt(text(a))
	}

	// Period gain: the right-aligned "N stars today|this week|this month".
	if s := findNode(article, func(n *html.Node) bool {
		return n.Data == "span" && hasClass(n, "float-sm-right")
	}); s != nil {
		repo.Gained = leadingInt(text(s))
	}
	return repo, true
}

// languageColor reads the background-color off the language dot.
func languageColor(article *html.Node) string {
	dot := findNode(article, func(n *html.Node) bool {
		return hasClass(n, "repo-language-color")
	})
	if dot == nil {
		return ""
	}
	style := attr(dot, "style")
	for _, decl := range strings.Split(style, ";") {
		kv := strings.SplitN(decl, ":", 2)
		if len(kv) != 2 {
			continue
		}
		if strings.TrimSpace(strings.ToLower(kv[0])) == "background-color" {
			return strings.TrimSpace(kv[1])
		}
	}
	return ""
}

func dedupe(repos []Repo) []Repo {
	seen := make(map[string]bool, len(repos))
	out := repos[:0]
	for _, r := range repos {
		if seen[r.FullName] {
			continue
		}
		seen[r.FullName] = true
		out = append(out, r)
	}
	return out
}

// ── tiny HTML helpers ────────────────────────────────────────────────

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	for _, f := range strings.Fields(attr(n, "class")) {
		if f == class {
			return true
		}
	}
	return false
}

// findNode is a pre-order search of the subtree rooted at n.
func findNode(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n.Type == html.ElementNode && match(n) {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if got := findNode(child, match); got != nil {
			return got
		}
	}
	return nil
}

func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return b.String()
}

func collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// leadingInt reads "1,826 stars today" or "21,592" as an integer.
func leadingInt(s string) int {
	var digits strings.Builder
	started := false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
			started = true
		case !started:
			// skip leading whitespace / icon text
		case r == ',':
			// thousands separator
		default:
			v, err := strconv.Atoi(digits.String())
			if err != nil {
				return 0
			}
			return v
		}
	}
	v, err := strconv.Atoi(digits.String())
	if err != nil {
		return 0
	}
	return v
}
