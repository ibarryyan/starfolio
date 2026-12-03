package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"starfolio/internal/store"
)

type purgeResponse struct {
	Removed int64 `json:"removed"`
}

func decodePurge(t *testing.T, raw string) purgeResponse {
	t.Helper()
	var payload struct {
		Data purgeResponse `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return payload.Data
}

// TestPurgeUnstarred covers the contract of the bulk cleanup: it removes only
// rows flagged un-starred, takes their tag links with them, leaves still-starred
// rows and other users' rows untouched, and reports the count it deleted.
func TestPurgeUnstarred(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, user := seedSessionWithCookie(t, st, box, "purger")

	repos := []store.Repository{
		{GithubID: 1, FullName: "keep/one", Name: "one", Owner: "keep"},
		{GithubID: 2, FullName: "gone/two", Name: "two", Owner: "gone"},
		{GithubID: 3, FullName: "gone/three", Name: "three", Owner: "gone"},
	}
	if _, err := st.SyncRepos(user.ID, repos); err != nil {
		t.Fatal(err)
	}

	// Flag two of them the way a sync would, then hang a tag on each so the
	// link cleanup has something real to delete.
	if err := st.DB.Model(&store.Repository{}).
		Where("user_id = ? AND github_id IN ?", user.ID, []int64{2, 3}).
		Update("starred", false).Error; err != nil {
		t.Fatal(err)
	}
	tag := &store.Tag{UserID: user.ID, Name: "old", Color: "#fff"}
	if err := st.CreateTag(tag); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"keep/one", "gone/two"} {
		var repo store.Repository
		if err := st.DB.Where("user_id = ? AND full_name = ?", user.ID, name).First(&repo).Error; err != nil {
			t.Fatal(err)
		}
		if err := st.SetRepoTags(user.ID, repo.ID, []uint{tag.ID}); err != nil {
			t.Fatal(err)
		}
	}

	// A second user owns an un-starred row too: the purge must not reach it.
	other := &store.User{GithubID: 77, Login: "bystander"}
	if err := st.UpsertUser(other); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SyncRepos(other.ID, []store.Repository{
		{GithubID: 9, FullName: "gone/nine", Name: "nine", Owner: "gone"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.Model(&store.Repository{}).
		Where("user_id = ?", other.ID).Update("starred", false).Error; err != nil {
		t.Fatal(err)
	}

	res, body := doReq(t, s, http.MethodDelete, "/api/repositories/unstarred", "", ck)
	if res.Code != http.StatusOK {
		t.Fatalf("status %d: %s", res.Code, body)
	}
	if got := decodePurge(t, body).Removed; got != 2 {
		t.Fatalf("removed: want 2, got %d", got)
	}

	var left int64
	st.DB.Model(&store.Repository{}).Where("user_id = ?", user.ID).Count(&left)
	if left != 1 {
		t.Fatalf("only the starred row should remain, got %d rows", left)
	}
	var name string
	st.DB.Model(&store.Repository{}).Where("user_id = ?", user.ID).Pluck("full_name", &name)
	if name != "keep/one" {
		t.Fatalf("wrong survivor: %q", name)
	}

	// The tag itself must survive — only its links to the deleted rows go away.
	var links int64
	st.DB.Table("repository_tags").Where("tag_id = ?", tag.ID).Count(&links)
	if links != 1 {
		t.Fatalf("tag links: want 1 left (keep/one), got %d", links)
	}
	var tagRows int64
	st.DB.Model(&store.Tag{}).Where("id = ?", tag.ID).Count(&tagRows)
	if tagRows != 1 {
		t.Fatalf("the tag itself must not be deleted")
	}

	// Other users are untouched.
	var otherRows int64
	st.DB.Model(&store.Repository{}).Where("user_id = ?", other.ID).Count(&otherRows)
	if otherRows != 1 {
		t.Fatalf("other user's rows: want 1, got %d", otherRows)
	}

	// Second run is a no-op rather than an error, so a double-click is safe.
	res, body = doReq(t, s, http.MethodDelete, "/api/repositories/unstarred", "", ck)
	if res.Code != http.StatusOK {
		t.Fatalf("second run: %d %s", res.Code, body)
	}
	if got := decodePurge(t, body).Removed; got != 0 {
		t.Fatalf("second run: want 0 removed, got %d", got)
	}

	if res, _ := doReq(t, s, http.MethodDelete, "/api/repositories/unstarred", "", nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("no session: want 401, got %d", res.Code)
	}
}

// TestPurgeUnstarredKeepsSyncFlagging pins the two halves of the design
// together: a sync flags rows instead of deleting them, so the purge button has
// something to act on. If someone "optimises" SyncRepos into a delete, this
// fails immediately.
func TestPurgeUnstarredKeepsSyncFlagging(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, user := seedSessionWithCookie(t, st, box, "flagger")

	if _, err := st.SyncRepos(user.ID, []store.Repository{
		{GithubID: 1, FullName: "keep/one", Name: "one", Owner: "keep"},
		{GithubID: 2, FullName: "gone/two", Name: "two", Owner: "gone"},
	}); err != nil {
		t.Fatal(err)
	}
	// The user un-stars one repo on GitHub; the next sync only sees one star.
	if _, err := st.SyncRepos(user.ID, []store.Repository{
		{GithubID: 1, FullName: "keep/one", Name: "one", Owner: "keep"},
	}); err != nil {
		t.Fatal(err)
	}

	var before int64
	st.DB.Model(&store.Repository{}).Where("user_id = ?", user.ID).Count(&before)
	if before != 2 {
		t.Fatalf("sync must flag, not delete: want 2 rows, got %d", before)
	}

	// And the counts endpoint agrees with the badge the UI renders.
	res, body := doReq(t, s, http.MethodGet, "/api/categories", "", ck)
	if res.Code != http.StatusOK {
		t.Fatalf("categories: %d %s", res.Code, body)
	}
	var payload struct {
		Data struct {
			Total     int64 `json:"total"`
			Unstarred int64 `json:"unstarred"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.Total != 2 || payload.Data.Unstarred != 1 {
		t.Fatalf("counts: want total=2 unstarred=1, got %+v", payload.Data)
	}

	// Purging now empties the stale bucket but keeps the live row.
	res, body = doReq(t, s, http.MethodDelete, "/api/repositories/unstarred", "", ck)
	if res.Code != http.StatusOK || decodePurge(t, body).Removed != 1 {
		t.Fatalf("purge: %d %s", res.Code, body)
	}
	var after int64
	st.DB.Model(&store.Repository{}).Where("user_id = ?", user.ID).Count(&after)
	if after != 1 {
		t.Fatalf("after purge: want 1 row, got %d", after)
	}
}
