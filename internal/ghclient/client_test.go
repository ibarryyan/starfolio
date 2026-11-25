package ghclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"starfolio/internal/config"
)

func TestParseScopes(t *testing.T) {
	cases := map[string][]string{
		"repo, user":            {"repo", "user"},
		"read:user public_repo": {"read:user", "public_repo"},
		"  repo  ":              {"repo"},
		"":                      {},
	}
	for header, want := range cases {
		got := parseScopes(header)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("parseScopes(%q) = %v, want %v", header, got, want)
		}
	}
}

func TestScopesReadsHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-OAuth-Scopes", "read:user public_repo")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"login":"x"}`))
	}))
	defer srv.Close()

	c := New(config.GitHub{}).WithAPIBase(srv.URL)
	scopes, err := c.Scopes(context.Background(), "tok")
	if err != nil {
		t.Fatalf("scopes: %v", err)
	}
	want := []string{"read:user", "public_repo"}
	if !reflect.DeepEqual(scopes, want) {
		t.Errorf("got %v, want %v", scopes, want)
	}
}
