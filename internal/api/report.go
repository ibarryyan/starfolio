package api

import (
	"net/http"
	"time"

	"starfolio/internal/store"
)

// yearReport serves the share card's numbers for one calendar year.
//
// The card is drawn client-side (canvas keeps the design in one place and the
// export is a plain PNG), but every figure comes from here: the list endpoint is
// paginated and filtered, so a report computed from it would quietly change with
// whatever the user was looking at.
func (s *Server) yearReport(w http.ResponseWriter, r *http.Request) {
	// The switch hides a button, but hiding a button is not access control: an
	// operator who turned the feature off should not still be serving the data
	// to anyone who replays the request.
	if !s.Cfg.YearReport.Enabled() {
		fail(w, http.StatusNotFound, "年度报告功能已关闭")
		return
	}
	year := intParam(r.URL.Query().Get("year"), time.Now().In(store.ReportZone).Year())
	// A sanity window: older than GitHub itself or far in the future means a
	// typo, not a request worth answering.
	if year < 2008 || year > 2100 {
		fail(w, http.StatusBadRequest, "年份不合法")
		return
	}
	stats, err := s.Store.YearReport(sessionFrom(r).User.ID, year)
	if err != nil {
		s.internalErr(w, r, "生成年度报告失败", err)
		return
	}
	ok(w, stats)
}
