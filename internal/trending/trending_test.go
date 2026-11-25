package trending

import (
	"os"
	"path/filepath"
	"testing"
)

// parseFixture parses a saved trending page and returns the rows.
func parseFixture(t *testing.T, name string) []Repo {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Skipf("fixture missing: %v", err)
	}
	defer f.Close()
	repos, err := Parse(f)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return repos
}

func TestParseAllPeriods(t *testing.T) {
	for _, name := range []string{"daily.html", "weekly.html", "monthly.html"} {
		repos := parseFixture(t, name)
		if len(repos) < 10 {
			t.Fatalf("%s: want >= 10 repos, got %d", name, len(repos))
		}
		for i, r := range repos {
			if r.Rank != i+1 {
				t.Errorf("%s[%d]: rank %d, want %d", name, i, r.Rank, i+1)
			}
			if r.Owner == "" || r.Name == "" || r.FullName == "" {
				t.Errorf("%s[%d]: incomplete identity %+v", name, i, r)
			}
			if r.HTMLURL == "" {
				t.Errorf("%s[%d]: missing html_url", name, i)
			}
			if r.Stars <= 0 {
				t.Errorf("%s[%d] (%s): stars %d", name, i, r.FullName, r.Stars)
			}
			if r.Gained <= 0 {
				t.Errorf("%s[%d] (%s): gained %d", name, i, r.FullName, r.Gained)
			}
		}
		// GitHub's own ordering is a private popularity score, not strictly the
		// star gain, so the only guarantee is a consistently numbered list.
		if repos[0].Gained <= 0 {
			t.Errorf("%s: top entry has no gain, the page was not for a real period", name)
		}
	}
}

func TestParseKeepsLanguageAndDescription(t *testing.T) {
	repos := parseFixture(t, "daily.html")
	var withLang, withDesc int
	for _, r := range repos {
		if r.Language != "" {
			withLang++
		}
		if r.Description != "" {
			withDesc++
		}
	}
	if withLang == 0 {
		t.Error("no language parsed; language extraction broke")
	}
	if withDesc < len(repos)/2 {
		t.Errorf("only %d/%d descriptions parsed", withDesc, len(repos))
	}
}

func TestLeadingInt(t *testing.T) {
	cases := map[string]int{
		"1,826 stars today": 1826,
		"21,592":            21592,
		"  158 ":            158,
		"no digits":         0,
		"0 stars today":     0,
	}
	for in, want := range cases {
		if got := leadingInt(in); got != want {
			t.Errorf("leadingInt(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestValidPeriod(t *testing.T) {
	for _, raw := range []string{"daily", "Weekly", " monthly "} {
		if _, ok := ValidPeriod(raw); !ok {
			t.Errorf("ValidPeriod(%q) rejected", raw)
		}
	}
	for _, raw := range []string{"", "yearly", "https://evil.example", "//x"} {
		if _, ok := ValidPeriod(raw); ok {
			t.Errorf("ValidPeriod(%q) accepted", raw)
		}
	}
}
