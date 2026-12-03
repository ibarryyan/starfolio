package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"starfolio/internal/store"
)

type starMapResponse struct {
	Nodes []struct {
		ID         uint   `json:"id"`
		FullName   string `json:"full_name"`
		Language   string `json:"language"`
		Category   string `json:"category"`
		Stargazers int    `json:"stargazers"`
	} `json:"nodes"`
	Limit int `json:"limit"`
}

func decodeStarMap(t *testing.T, raw string) starMapResponse {
	t.Helper()
	var payload struct {
		Data starMapResponse `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return payload.Data
}

// TestStarMap checks the three properties the 3D view relies on: the node
// payload carries size/label fields, the scene is library-wide rather than
// paginated, and the same filters as the list view still apply.
func TestStarMap(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, user := seedSessionWithCookie(t, st, box, "mapuser")

	repos := []store.Repository{
		{GithubID: 1, FullName: "golang/go", Name: "go", Owner: "golang", Language: "Go", Stargazers: 128000},
		{GithubID: 2, FullName: "vuejs/core", Name: "core", Owner: "vuejs", Language: "TypeScript", Stargazers: 48000},
		{GithubID: 3, FullName: "tiny/one", Name: "one", Owner: "tiny", Language: "Go", Stargazers: 12},
	}
	if _, err := st.SyncRepos(user.ID, repos); err != nil {
		t.Fatal(err)
	}
	// Categories are user-owned, so they are written after the sync. The sync
	// does not hand back row IDs, so they are looked up by full name.
	categories := map[string]string{"golang/go": "backend", "vuejs/core": "frontend"}
	for name, slug := range categories {
		if err := st.DB.Model(&store.Repository{}).
			Where("user_id = ? AND full_name = ?", user.ID, name).
			Update("category", slug).Error; err != nil {
			t.Fatal(err)
		}
	}

	res, body := doReq(t, s, http.MethodGet, "/api/repositories/starmap", "", ck)
	if res.Code != http.StatusOK {
		t.Fatalf("status %d: %s", res.Code, body)
	}
	data := decodeStarMap(t, body)
	if len(data.Nodes) != 3 {
		t.Fatalf("want 3 nodes (library-wide, not one page), got %d", len(data.Nodes))
	}
	if data.Limit != starMapLimit {
		t.Fatalf("limit: want %d, got %d", starMapLimit, data.Limit)
	}
	// Heaviest first: the client draws them last so big stars stay on top.
	if data.Nodes[0].Stargazers != 128000 {
		t.Fatalf("order: first node should be the heaviest, got %d", data.Nodes[0].Stargazers)
	}
	if data.Nodes[0].Category != "backend" || data.Nodes[0].Language != "Go" {
		t.Fatalf("labels for colour are missing: %+v", data.Nodes[0])
	}

	// The language filter must narrow the map exactly like it narrows the list.
	res, body = doReq(t, s, http.MethodGet, "/api/repositories/starmap?language=Go", "", ck)
	if res.Code != http.StatusOK {
		t.Fatalf("status %d: %s", res.Code, body)
	}
	if got := len(decodeStarMap(t, body).Nodes); got != 2 {
		t.Fatalf("language filter: want 2 nodes, got %d", got)
	}

	// Another user's map is empty: ownership is enforced by the query. The
	// session helper keys every login on one GitHub ID, so this user is seeded
	// by hand to be a genuinely different account.
	other := &store.User{GithubID: 99, Login: "someoneelse"}
	if err := st.UpsertUser(other); err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal("tok-other")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession("sess-other", other.ID, sealed); err != nil {
		t.Fatal(err)
	}
	ck2 := &http.Cookie{Name: sessionCookie, Value: "sess-other"}
	res, body = doReq(t, s, http.MethodGet, "/api/repositories/starmap", "", ck2)
	if res.Code != http.StatusOK {
		t.Fatalf("status %d: %s", res.Code, body)
	}
	if got := len(decodeStarMap(t, body).Nodes); got != 0 {
		t.Fatalf("isolation: other user saw %d nodes", got)
	}

	// No session at all.
	res, _ = doReq(t, s, http.MethodGet, "/api/repositories/starmap", "", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 without a session, got %d", res.Code)
	}
}
