package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"glassier/internal/domain"
	"glassier/internal/middleware"
	"glassier/internal/repository"
	"glassier/internal/service"
	"glassier/internal/ui"
)

// UIHandler provides Gin handlers that render templ components for the HTMX UI.
type UIHandler struct {
	requestSvc   *service.RequestService
	sessionSvc   *service.SessionService
	extensionSvc *service.ExtensionService
	sessionRepo  repository.SessionRepository
	auditRepo    repository.AuditLogRepository
	preferences  repository.NotificationPreferenceRepository
	auditSvc     *service.AuditService
	policySvc    *service.PolicyService
	policies     *domain.PolicyConfig
	version      string
	env          string
}

// NewUIHandler creates a new UIHandler with the required services.
func NewUIHandler(
	requestSvc *service.RequestService,
	sessionSvc *service.SessionService,
	extensionSvc *service.ExtensionService,
	sessionRepo repository.SessionRepository,
	auditRepo repository.AuditLogRepository,
	preferences repository.NotificationPreferenceRepository,
	auditSvc *service.AuditService,
	policySvc *service.PolicyService,
	policies *domain.PolicyConfig,
	version string,
	env string,
) *UIHandler {
	return &UIHandler{
		requestSvc:   requestSvc,
		sessionSvc:   sessionSvc,
		extensionSvc: extensionSvc,
		sessionRepo:  sessionRepo,
		auditRepo:    auditRepo,
		preferences:  preferences,
		auditSvc:     auditSvc,
		policySvc:    policySvc,
		policies:     policies,
		version:      version,
		env:          env,
	}
}

// envBadge returns the env name to display as a chip in the sidebar — empty for
// production so the chip only appears for non-prod environments.
func (h *UIHandler) envBadge() string {
	if h.env == "" || strings.EqualFold(h.env, "production") || strings.EqualFold(h.env, "prod") {
		return ""
	}
	return strings.ToLower(h.env)
}

func (h *UIHandler) layoutData(c *gin.Context, title string) ui.LayoutData {
	email, _ := c.Get(middleware.GinKeyUserEmail)
	emailStr, _ := email.(string)
	ctx := c.Request.Context()
	pendingMine, pendingTeam, active := h.sidebarBadgeCounts(ctx, emailStr)
	return ui.LayoutData{
		Title:            title,
		Path:             c.Request.URL.Path,
		UserEmail:        emailStr,
		Version:          h.version,
		IsAdmin:          h.policySvc.IsAdmin(ctx, emailStr),
		Env:              h.envBadge(),
		PendingMineCount: pendingMine,
		PendingTeamCount: pendingTeam,
		ActiveCount:      active,
	}
}

// sidebarBadgeCounts returns counts used by the sidebar nav badges. Returns
// (myPending, teamPending, activeSessions). Errors are swallowed — the sidebar
// shows zero rather than blocking the page render.
func (h *UIHandler) sidebarBadgeCounts(ctx context.Context, email string) (int, int, int) {
	if email == "" {
		return 0, 0, 0
	}
	myRequests, err := h.requestSvc.ListRequestsByRequester(ctx, email)
	if err != nil {
		return 0, 0, 0
	}
	pendingMine := 0
	for _, r := range myRequests {
		if r.Status == domain.RequestStatusPending {
			pendingMine++
		}
	}
	groups := h.policySvc.GetUserGroups(ctx, email)
	pendingTeam := 0
	if len(groups) > 0 {
		team, err := h.requestSvc.ListRequestsByGroups(ctx, groups)
		if err == nil {
			for _, r := range team {
				if r.Status == domain.RequestStatusPending && r.RequesterEmail != email {
					pendingTeam++
				}
			}
		}
	}
	activeSessions, err := h.sessionRepo.ListActive(ctx)
	active := 0
	if err == nil {
		myByID := make(map[string]bool, len(myRequests))
		for _, r := range myRequests {
			myByID[r.ID] = true
		}
		for _, s := range activeSessions {
			if myByID[s.RequestID] {
				active++
			}
		}
	}
	return pendingMine, pendingTeam, active
}

// requireAdmin redirects non-admin users to "/" and reports whether the caller
// should stop further processing. Use at the top of admin-only handlers.
func (h *UIHandler) requireAdmin(c *gin.Context) bool {
	email, _ := c.Get(middleware.GinKeyUserEmail)
	emailStr, _ := email.(string)
	if h.policySvc.IsAdmin(c.Request.Context(), emailStr) {
		return true
	}
	c.Redirect(http.StatusSeeOther, "/")
	return false
}

// requireAdminPartial gates HTMX partial endpoints behind admin status. Returns
// 403 instead of redirecting because HTMX would otherwise swap a full-page
// redirect target into the polled partial slot, corrupting the UI.
func (h *UIHandler) requireAdminPartial(c *gin.Context) bool {
	email, _ := c.Get(middleware.GinKeyUserEmail)
	emailStr, _ := email.(string)
	if h.policySvc.IsAdmin(c.Request.Context(), emailStr) {
		return true
	}
	c.AbortWithStatus(http.StatusForbidden)
	return false
}

// Dashboard renders the user-scoped dashboard for all users (admins included).
// Admins reach the system-wide analytics view via /admin/analytics.
func (h *UIHandler) Dashboard(c *gin.Context) {
	email, _ := c.Get(middleware.GinKeyUserEmail)
	emailStr, _ := email.(string)
	h.renderUserDashboard(c, emailStr, "7d")
}

// AdminAnalytics renders the system-wide analytics dashboard. Admin-only.
func (h *UIHandler) AdminAnalytics(c *gin.Context) {
	if !h.requireAdmin(c) {
		return
	}
	ctx := c.Request.Context()

	allRequests, err := h.requestSvc.ListRequests(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load requests. Please try again.")
		return
	}

	activeSessions, err := h.sessionRepo.ListActive(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load sessions. Please try again.")
		return
	}

	rng := newChartRange(c.DefaultQuery("span", "7d"), time.Now(), allRequests)
	sparks, err := h.adminSparks(ctx, allRequests, rng)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load sessions. Please try again.")
		return
	}

	chartData := computeChartData(allRequests, rng.span)
	chartData.BaseURL = "/admin/analytics"

	recentRequests := allRequests
	if len(recentRequests) > 10 {
		recentRequests = recentRequests[:10]
	}

	data := ui.AdminDashboardData{
		Stats:          computeAdminStats(allRequests, len(activeSessions), rng),
		Chart:          chartData,
		RecentRequests: recentRequests,
		Sparks:         sparks,
	}

	component := ui.DashboardPageWithData(h.layoutData(c, "Analytics"), data, "/admin/partials/dashboard-stats?span="+rng.span)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// computeAdminStats counts the values driving the admin KPI grid. Totals cover
// the selected range; pending and active are current.
func computeAdminStats(requests []domain.Request, activeSessions int, rng chartRange) ui.DashboardStats {
	stats := ui.DashboardStats{ActiveSessions: activeSessions, Span: rng.span}
	for _, r := range requests {
		if r.Status == domain.RequestStatusPending {
			stats.PendingRequests++
		}
		if rng.index(r.CreatedAt) >= 0 {
			stats.TotalRequests++
			if r.Status == domain.RequestStatusDenied {
				stats.DeniedRequests++
			}
		}
	}
	return stats
}

// adminSparks builds one series per analytics stat card over the selected range.
func (h *UIHandler) adminSparks(ctx context.Context, requests []domain.Request, rng chartRange) (ui.AdminSparks, error) {
	if len(rng.buckets) == 0 {
		return ui.AdminSparks{}, nil
	}
	ends := rng.ends(time.Now())
	sessions, err := h.sessionRepo.ListActiveSince(ctx, rng.buckets[0])
	if err != nil {
		return ui.AdminSparks{}, err
	}
	return ui.AdminSparks{
		TotalRequests:   rng.countCreated(requests, func(domain.Request) bool { return true }),
		PendingRequests: pendingSeries(requests, firstSessionStart(sessions), ends),
		ActiveSessions:  activeSessionSeries(sessions, ends),
		DeniedRequests: rng.countCreated(requests, func(r domain.Request) bool {
			return r.Status == domain.RequestStatusDenied
		}),
	}, nil
}

func (h *UIHandler) renderUserDashboard(c *gin.Context, email, span string) {
	ctx := c.Request.Context()

	groups := h.policySvc.GetUserGroups(ctx, email)

	var teamRequests []domain.Request
	if len(groups) > 0 {
		var err error
		teamRequests, err = h.requestSvc.ListRequestsByGroups(ctx, groups)
		if err != nil {
			c.String(http.StatusInternalServerError, "Unable to load team requests. Please try again.")
			return
		}
	}

	myRequests, err := h.requestSvc.ListRequestsByRequester(ctx, email)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load your requests. Please try again.")
		return
	}

	stats := computeUserStats(email, teamRequests, myRequests)

	activeSessions, err := h.sessionRepo.ListActive(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load sessions. Please try again.")
		return
	}

	// Index myRequests by ID so session rows can reuse the already-fetched
	// request instead of issuing a per-session GetRequest (avoids an N+1).
	myReqByID := make(map[string]domain.Request, len(myRequests))
	for _, r := range myRequests {
		myReqByID[r.ID] = r
	}
	teamByID := make(map[string]bool, len(teamRequests))
	for _, r := range teamRequests {
		teamByID[r.ID] = true
	}
	var myActiveSessionViews []ui.ActiveSessionView
	for _, s := range activeSessions {
		if req, ok := myReqByID[s.RequestID]; ok {
			stats.MyActiveSessions++
			view := ui.ActiveSessionView{
				Session:   s,
				Request:   req,
				AccountID: h.policies.AccountDisplayName(s.AccountID),
			}
			for i := range h.policies.Policies {
				if h.policies.Policies[i].Name == req.PolicyName {
					view.Policy = &h.policies.Policies[i]
					break
				}
			}
			myActiveSessionViews = append(myActiveSessionViews, view)
		} else if teamByID[s.RequestID] {
			stats.TeamActiveSessions++
		}
	}

	teamOthers := filterOutRequester(teamRequests, email)
	if len(teamOthers) > 10 {
		teamOthers = teamOthers[:10]
	}

	recentMine := myRequests
	if len(recentMine) > 10 {
		recentMine = recentMine[:10]
	}

	chartInput := append([]domain.Request{}, teamRequests...)
	chartInput = append(chartInput, myRequests...)
	chartData := computeChartData(chartInput, span)
	chartData.BaseURL = "/partials/dashboard-chart"

	sparks, err := h.userSparks(ctx, email, myRequests, teamRequests)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load sessions. Please try again.")
		return
	}
	quickPolicies := h.quickPoliciesFor(ctx, email, myRequests, 3)

	data := ui.UserDashboardData{
		Stats:          stats,
		Chart:          chartData,
		MyRequests:     recentMine,
		TeamRequests:   teamOthers,
		Groups:         groups,
		ActiveSessions: myActiveSessionViews,
		QuickPolicies:  quickPolicies,
		Sparks:         sparks,
		UserEmail:      email,
	}

	component := ui.UserDashboardPage(h.layoutData(c, "Dashboard"), data)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

const sparkDays = 14

// sparkSampleTimes returns the end of each of the last n days, oldest first;
// the final sample is now so the last point matches the card's headline value.
func sparkSampleTimes(now time.Time, n int) []time.Time {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	ts := make([]time.Time, n)
	for i := 0; i < n-1; i++ {
		ts[i] = today.AddDate(0, 0, i-(n-2))
	}
	ts[n-1] = now
	return ts
}

// pendingSeries counts, at each sample time, the requests that were pending.
// A request stops being pending when its first session starts or, for
// denied/expired requests, at its last status change.
func pendingSeries(requests []domain.Request, sessionStart map[string]time.Time, ts []time.Time) []int {
	values := make([]int, len(ts))
	for _, r := range requests {
		end := r.UpdatedAt
		if start, ok := sessionStart[r.ID]; ok {
			end = start
		} else if r.Status == domain.RequestStatusActive || r.Status == domain.RequestStatusRevoked {
			// Its sessions all ended before the window, so it was activated before the first sample.
			continue
		}
		for i, t := range ts {
			if !r.CreatedAt.After(t) && (r.Status == domain.RequestStatusPending || end.After(t)) {
				values[i]++
			}
		}
	}
	return values
}

// firstSessionStart maps each request to the start of its earliest session.
func firstSessionStart(sessions []domain.Session) map[string]time.Time {
	starts := make(map[string]time.Time)
	for _, s := range sessions {
		if start, ok := starts[s.RequestID]; !ok || s.StartsAt.Before(start) {
			starts[s.RequestID] = s.StartsAt
		}
	}
	return starts
}

// activeSessionSeries counts, at each sample time, the sessions that were live.
func activeSessionSeries(sessions []domain.Session, ts []time.Time) []int {
	values := make([]int, len(ts))
	for _, s := range sessions {
		for i, t := range ts {
			if !s.StartsAt.After(t) && s.ExpiresAt.After(t) && (s.RevokedAt == nil || s.RevokedAt.After(t)) {
				values[i]++
			}
		}
	}
	return values
}

// userSparks builds one series per user dashboard stat card, using the same
// my/team split as computeUserStats and the active-session counters.
func (h *UIHandler) userSparks(ctx context.Context, email string, myRequests, teamRequests []domain.Request) (ui.UserSparks, error) {
	ts := sparkSampleTimes(time.Now(), sparkDays)
	sessions, err := h.sessionRepo.ListActiveSince(ctx, ts[0])
	if err != nil {
		return ui.UserSparks{}, err
	}

	myByID := make(map[string]bool, len(myRequests))
	for _, r := range myRequests {
		myByID[r.ID] = true
	}
	teamByID := make(map[string]bool, len(teamRequests))
	for _, r := range teamRequests {
		teamByID[r.ID] = true
	}

	var mySessions, teamSessions []domain.Session
	for _, s := range sessions {
		switch {
		case myByID[s.RequestID]:
			mySessions = append(mySessions, s)
		case teamByID[s.RequestID]:
			teamSessions = append(teamSessions, s)
		}
	}

	sessionStart := firstSessionStart(sessions)
	return ui.UserSparks{
		MyPending:          pendingSeries(myRequests, sessionStart, ts),
		MyActiveSessions:   activeSessionSeries(mySessions, ts),
		TeamPending:        pendingSeries(filterOutRequester(teamRequests, email), sessionStart, ts),
		TeamActiveSessions: activeSessionSeries(teamSessions, ts),
	}, nil
}

// quickPoliciesFor picks up to N policies the user is authorized to request,
// ordered by recent usage (the user's own request history). If usage data
// is unavailable, falls back to alphabetical order.
func (h *UIHandler) quickPoliciesFor(ctx context.Context, email string, myRequests []domain.Request, n int) []domain.Policy {
	authorized := h.policySvc.GetAuthorizedPolicies(ctx, email)
	if len(authorized) == 0 {
		return nil
	}
	counts := make(map[string]int, len(authorized))
	cutoff := time.Now().AddDate(0, 0, -30)
	for _, r := range myRequests {
		if r.CreatedAt.Before(cutoff) {
			continue
		}
		counts[r.PolicyName]++
	}
	sort.SliceStable(authorized, func(i, j int) bool {
		ci, cj := counts[authorized[i].Name], counts[authorized[j].Name]
		if ci != cj {
			return ci > cj
		}
		return authorized[i].Name < authorized[j].Name
	})
	if len(authorized) > n {
		authorized = authorized[:n]
	}
	return authorized
}

// computeUserStats counts pending requests. Team pending excludes the user's
// own requests (those are counted under MyPending instead).
func computeUserStats(email string, teamRequests, myRequests []domain.Request) ui.UserDashboardStats {
	var stats ui.UserDashboardStats
	for _, r := range myRequests {
		if r.Status == domain.RequestStatusPending {
			stats.MyPending++
		}
	}
	for _, r := range teamRequests {
		if r.Status == domain.RequestStatusPending && r.RequesterEmail != email {
			stats.TeamPending++
		}
	}
	return stats
}

func filterOutRequester(requests []domain.Request, email string) []domain.Request {
	out := make([]domain.Request, 0, len(requests))
	for _, r := range requests {
		if r.RequesterEmail != email {
			out = append(out, r)
		}
	}
	return out
}

// DashboardChartPartial renders the user-scoped chart section for HTMX span
// switching. Combines the requester's own requests with their teams' requests.
func (h *UIHandler) DashboardChartPartial(c *gin.Context) {
	ctx := c.Request.Context()
	span := c.DefaultQuery("span", "7d")

	email, _ := c.Get(middleware.GinKeyUserEmail)
	emailStr, _ := email.(string)

	var source []domain.Request
	groups := h.policySvc.GetUserGroups(ctx, emailStr)
	if len(groups) > 0 {
		team, err := h.requestSvc.ListRequestsByGroups(ctx, groups)
		if err != nil {
			c.String(http.StatusInternalServerError, "Unable to load team requests. Please try again.")
			return
		}
		source = append(source, team...)
	}
	mine, err := h.requestSvc.ListRequestsByRequester(ctx, emailStr)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load your requests. Please try again.")
		return
	}
	source = append(source, mine...)

	chartData := computeChartData(source, span)
	chartData.BaseURL = "/partials/dashboard-chart"
	component := ui.DashboardChartPartial(chartData)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// AdminDashboardChartPartial renders the system-wide chart section. Admin-only.
func (h *UIHandler) AdminDashboardChartPartial(c *gin.Context) {
	if !h.requireAdminPartial(c) {
		return
	}
	ctx := c.Request.Context()
	span := c.DefaultQuery("span", "7d")

	all, err := h.requestSvc.ListRequests(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load requests. Please try again.")
		return
	}

	chartData := computeChartData(all, span)
	chartData.BaseURL = "/admin/partials/dashboard-chart"
	component := ui.DashboardChartPartial(chartData)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// chartRange is the bucketing for a span: buckets[i] is the start of bucket i.
type chartRange struct {
	span     string
	buckets  []time.Time
	labelFmt string
}

// newChartRange builds the buckets for span ending at now. "all" starts at the
// month of the oldest request, so it needs the requests being charted.
func newChartRange(span string, now time.Time, requests []domain.Request) chartRange {
	var since time.Time
	next := func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	r := chartRange{span: span}

	switch span {
	case "1d":
		since = now.Add(-24 * time.Hour).Truncate(time.Hour)
		next = func(t time.Time) time.Time { return t.Add(time.Hour) }
		r.labelFmt = "15:04"
	case "1m":
		since = startOfDay(now.AddDate(0, 0, -30))
		r.labelFmt = "Jan 2"
	case "1y", "all":
		first := time.Date(now.Year()-1, now.Month(), 1, 0, 0, 0, 0, now.Location())
		if span == "all" {
			first = now
			for _, req := range requests {
				if req.CreatedAt.Before(first) {
					first = req.CreatedAt
				}
			}
			first = first.In(now.Location())
		}
		since = time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, now.Location())
		next = func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }
		r.labelFmt = "Jan 06"
	default:
		r.span = "7d"
		since = startOfDay(now.AddDate(0, 0, -7))
		r.labelFmt = "Mon 2"
	}

	for t := since; t.Before(now); t = next(t) {
		r.buckets = append(r.buckets, t)
	}
	return r
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// index returns the bucket t falls into, or -1 if it is before the range.
func (r chartRange) index(t time.Time) int {
	for i := len(r.buckets) - 1; i >= 0; i-- {
		if !t.Before(r.buckets[i]) {
			return i
		}
	}
	return -1
}

// ends returns each bucket's end, with the last one at now.
func (r chartRange) ends(now time.Time) []time.Time {
	ends := make([]time.Time, len(r.buckets))
	for i := range r.buckets {
		if i+1 < len(r.buckets) {
			ends[i] = r.buckets[i+1]
		} else {
			ends[i] = now
		}
	}
	return ends
}

// countCreated counts requests matching keep per bucket of creation time.
func (r chartRange) countCreated(requests []domain.Request, keep func(domain.Request) bool) []int {
	values := make([]int, len(r.buckets))
	for _, req := range requests {
		if !keep(req) {
			continue
		}
		if i := r.index(req.CreatedAt); i >= 0 {
			values[i]++
		}
	}
	return values
}

// computeChartData buckets activated requests into time slots for the chart.
func computeChartData(requests []domain.Request, span string) ui.ChartData {
	r := newChartRange(span, time.Now(), requests)

	// Filter to requests that were activated (active, expired, revoked)
	values := r.countCreated(requests, func(req domain.Request) bool {
		return req.Status == domain.RequestStatusActive || req.Status == domain.RequestStatusExpired || req.Status == domain.RequestStatusRevoked
	})

	labels := make([]string, len(r.buckets))
	for i, t := range r.buckets {
		labels[i] = t.Format(r.labelFmt)
	}

	return ui.ChartData{
		Labels: labels,
		Values: values,
		Span:   r.span,
	}
}

// DashboardStatsPartial renders the user-scoped stats section for HTMX polling.
func (h *UIHandler) DashboardStatsPartial(c *gin.Context) {
	ctx := c.Request.Context()
	email, _ := c.Get(middleware.GinKeyUserEmail)
	emailStr, _ := email.(string)

	activeSessions, err := h.sessionRepo.ListActive(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load sessions. Please try again.")
		return
	}

	groups := h.policySvc.GetUserGroups(ctx, emailStr)
	var teamRequests []domain.Request
	if len(groups) > 0 {
		teamRequests, err = h.requestSvc.ListRequestsByGroups(ctx, groups)
		if err != nil {
			c.String(http.StatusInternalServerError, "Unable to load team requests. Please try again.")
			return
		}
	}
	myRequests, err := h.requestSvc.ListRequestsByRequester(ctx, emailStr)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load your requests. Please try again.")
		return
	}

	stats := computeUserStats(emailStr, teamRequests, myRequests)
	myByID := make(map[string]bool, len(myRequests))
	for _, r := range myRequests {
		myByID[r.ID] = true
	}
	teamByID := make(map[string]bool, len(teamRequests))
	for _, r := range teamRequests {
		teamByID[r.ID] = true
	}
	for _, s := range activeSessions {
		switch {
		case myByID[s.RequestID]:
			stats.MyActiveSessions++
		case teamByID[s.RequestID]:
			stats.TeamActiveSessions++
		}
	}

	sparks, err := h.userSparks(ctx, emailStr, myRequests, teamRequests)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load sessions. Please try again.")
		return
	}

	component := ui.UserDashboardStatsPartialWithSpark(stats, sparks, stats.TeamPending)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// AdminDashboardStatsPartial renders the system-wide stats section. Admin-only.
func (h *UIHandler) AdminDashboardStatsPartial(c *gin.Context) {
	if !h.requireAdminPartial(c) {
		return
	}
	ctx := c.Request.Context()

	activeSessions, err := h.sessionRepo.ListActive(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load sessions. Please try again.")
		return
	}

	allRequests, err := h.requestSvc.ListRequests(ctx)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load requests. Please try again.")
		return
	}
	rng := newChartRange(c.DefaultQuery("span", "7d"), time.Now(), allRequests)
	sparks, err := h.adminSparks(ctx, allRequests, rng)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load sessions. Please try again.")
		return
	}
	component := ui.AdminDashboardStatsPartialWithSpark(computeAdminStats(allRequests, len(activeSessions), rng), sparks)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// AdminRequestsList renders the system-wide requests list. Admin-only.
func (h *UIHandler) AdminRequestsList(c *gin.Context) {
	if !h.requireAdmin(c) {
		return
	}
	ctx := c.Request.Context()

	page, err := h.requestSvc.ListRequestsPage(ctx, c.Query("status"), c.Query("q"), queryPage(c), requestsPerPage)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load requests. Please try again.")
		return
	}

	component := ui.RequestsListPageWith(h.layoutData(c, "All Requests"), requestsListData(c, page))
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// requestsPerPage is the page size of the requests list pages.
const requestsPerPage = 25

// UserRequestsList renders one page of the requester's own requests combined
// with requests from policy groups they belong to, newest first.
func (h *UIHandler) UserRequestsList(c *gin.Context) {
	ctx := c.Request.Context()
	email, _ := c.Get(middleware.GinKeyUserEmail)
	emailStr, _ := email.(string)

	groups := h.policySvc.GetUserGroups(ctx, emailStr)
	page, err := h.requestSvc.ListUserRequestsPage(ctx, emailStr, groups, c.Query("status"), c.Query("q"), queryPage(c), requestsPerPage)
	if err != nil {
		c.String(http.StatusInternalServerError, "Unable to load requests. Please try again.")
		return
	}

	component := ui.RequestsListPageWith(h.layoutData(c, "All Requests"), requestsListData(c, page))
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

func queryPage(c *gin.Context) int {
	page, _ := strconv.Atoi(c.Query("page"))
	return page
}

func requestsListData(c *gin.Context, page service.RequestPage) ui.RequestsListData {
	return ui.RequestsListData{
		Requests:      page.Requests,
		Query:         c.Query("q"),
		StatusFilter:  c.Query("status"),
		ShowRequester: true,
		Total:         page.Total,
		Page:          page.Page,
		Pages:         page.Pages(),
	}
}

// RequestForm renders the new request form page.
func (h *UIHandler) RequestForm(c *gin.Context) {
	ctx := c.Request.Context()

	userEmail, _ := c.Get(middleware.GinKeyUserEmail)
	authorizedPolicies := h.policySvc.GetAuthorizedPolicies(ctx, userEmail.(string))
	data := ui.RequestFormData{
		Policies:        authorizedPolicies,
		PreselectPolicy: c.Query("policy"),
	}
	// When a policy is preselected (e.g. via the dashboard quick-request),
	// resolve it so its permission sets, accounts, and approval flow render
	// server-side instead of waiting for a change event that never fires.
	// Policies flagged with an Error are shown but not pickable, so we leave
	// PreselectPolicyObj nil for them (no server-side options render).
	if data.PreselectPolicy != "" {
		for i := range authorizedPolicies {
			if authorizedPolicies[i].Name == data.PreselectPolicy && authorizedPolicies[i].Error == "" {
				data.PreselectPolicyObj = &authorizedPolicies[i]
				break
			}
		}
	}
	component := ui.RequestFormPageWith(h.layoutData(c, "New Request"), data)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// RequestDetail renders the full request detail page.
func (h *UIHandler) RequestDetail(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")

	req, err := h.requestSvc.GetRequest(ctx, id)
	if err != nil {
		c.String(http.StatusNotFound, "Request not found.")
		return
	}

	data := ui.RequestDetailData{
		Request:  *req,
		Policies: h.policies,
	}

	// Try to load sessions if the request is active or revoked
	if req.Status == domain.RequestStatusActive || req.Status == domain.RequestStatusRevoked || req.Status == domain.RequestStatusExpired {
		sessions, err := h.sessionSvc.GetSessionsByRequestID(ctx, id)
		if err == nil {
			data.Sessions = sessions
		}
	}

	if req.Status == domain.RequestStatusActive {
		email, _ := c.Get(middleware.GinKeyUserEmail)
		emailStr, _ := email.(string)
		data.PendingExtension, _ = h.extensionSvc.GetPendingExtension(ctx, id)
		if data.PendingExtension == nil && strings.EqualFold(emailStr, req.RequesterEmail) {
			if left, err := h.extensionSvc.RemainingExtension(ctx, id); err == nil && left >= time.Minute {
				data.ExtendOptions = domain.DurationPresets(left.Truncate(time.Minute))
			}
		}
	}

	// Load audit logs
	auditLogs, err := h.auditRepo.ListByRequestID(ctx, id)
	if err == nil {
		data.AuditLogs = auditLogs
	}

	component := ui.RequestDetailPage(h.layoutData(c, "Request "+req.ID[:8]), data)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// PolicyOptionsPartial returns the permission sets and accounts for a given policy (HTMX partial).
func (h *UIHandler) PolicyOptionsPartial(c *gin.Context) {
	ctx := c.Request.Context()
	policyName := c.Query("policy_name")

	userEmail, _ := c.Get(middleware.GinKeyUserEmail)
	authorizedPolicies := h.policySvc.GetAuthorizedPolicies(ctx, userEmail.(string))

	var matched *domain.Policy
	for i := range authorizedPolicies {
		if authorizedPolicies[i].Name == policyName {
			matched = &authorizedPolicies[i]
			break
		}
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	if matched == nil || matched.Error != "" {
		// Unknown or unavailable policy: clear the options so nothing can be
		// picked, and leave the approval preview untouched.
		_ = ui.PolicyOptionsPartial(nil, nil).Render(ctx, c.Writer)
		return
	}
	// Render the permission sets/accounts and update the approval preview (OOB).
	_ = ui.PolicyOptionsResponse(*matched).Render(ctx, c.Writer)
}

// CreateRequest handles the HTMX form submission to create a new request.
func (h *UIHandler) CreateRequest(c *gin.Context) {
	ctx := c.Request.Context()

	policyName := c.PostForm("policy_name")
	permissionSetName := c.PostForm("permission_set_name")
	accountIDs := c.PostFormArray("account_ids")
	durationStr := c.PostForm("duration")
	reason := c.PostForm("reason")

	userEmail, _ := c.Get(middleware.GinKeyUserEmail)
	userName, _ := c.Get(middleware.GinKeyUserName)

	var duration time.Duration
	if durationStr != "" {
		var err error
		duration, err = time.ParseDuration(durationStr)
		if err != nil {
			component := ui.RequestFormError("Invalid duration format. Use syntax like 1h, 30m, or 2h30m.")
			c.Header("Content-Type", "text/html; charset=utf-8")
			_ = component.Render(ctx, c.Writer)
			return
		}
	}

	req, err := h.requestSvc.CreateRequest(ctx, policyName, permissionSetName, accountIDs, userName.(string), userEmail.(string), duration, reason)
	if err != nil {
		component := ui.RequestFormError(err.Error())
		c.Header("Content-Type", "text/html; charset=utf-8")
		_ = component.Render(ctx, c.Writer)
		return
	}

	c.Header("HX-Redirect", "/requests/"+req.ID)
	c.Status(http.StatusOK)
}

// ExtendSession handles the HTMX form submission to extend a request's active sessions.
func (h *UIHandler) ExtendSession(c *gin.Context) {
	ctx := c.Request.Context()
	email, _ := c.Get(middleware.GinKeyUserEmail)
	emailStr, _ := email.(string)
	c.Header("Content-Type", "text/html; charset=utf-8")

	d, err := time.ParseDuration(c.PostForm("duration"))
	if err != nil {
		_ = ui.ActionError("Invalid duration format.").Render(ctx, c.Writer)
		return
	}
	ext, err := h.extensionSvc.RequestExtension(ctx, c.Param("id"), emailStr, d)
	if err != nil {
		_ = ui.ActionError(err.Error()).Render(ctx, c.Writer)
		return
	}
	msg := fmt.Sprintf("Session extended by %s.", d)
	if ext.Status == domain.ExtensionStatusPending {
		msg = fmt.Sprintf("Extension by %s requested. It waits for an approver.", d)
	}
	_ = ui.ActionSuccess(msg).Render(ctx, c.Writer)
}

// DecideExtension handles the HTMX approve/deny buttons of a pending extension.
func (h *UIHandler) DecideExtension(approve bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		email, _ := c.Get(middleware.GinKeyUserEmail)
		emailStr, _ := email.(string)
		c.Header("Content-Type", "text/html; charset=utf-8")

		var err error
		msg := "Extension approved. Sessions extended."
		if approve {
			err = h.extensionSvc.ApproveExtension(ctx, c.Param("id"), emailStr)
		} else {
			err = h.extensionSvc.DenyExtension(ctx, c.Param("id"), emailStr)
			msg = "Extension denied."
		}
		if err != nil {
			_ = ui.ActionError(err.Error()).Render(ctx, c.Writer)
			return
		}
		_ = ui.ActionSuccess(msg).Render(ctx, c.Writer)
	}
}

// ApproveRequest handles the HTMX button click to approve a request.
func (h *UIHandler) ApproveRequest(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")

	actorEmail, ok := c.Get(middleware.GinKeyUserEmail)
	if !ok {
		component := ui.ActionError("Your session has expired. Please log in again.")
		c.Header("Content-Type", "text/html; charset=utf-8")
		_ = component.Render(ctx, c.Writer)
		return
	}
	err := h.requestSvc.ApproveRequest(ctx, id, actorEmail.(string))
	if err != nil {
		component := ui.ActionError(err.Error())
		c.Header("Content-Type", "text/html; charset=utf-8")
		_ = component.Render(ctx, c.Writer)
		return
	}

	component := ui.ActionSuccess("Request approved and activated. Session is now live.")
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// DenyRequest handles the HTMX button click to deny a request.
func (h *UIHandler) DenyRequest(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")

	actorEmail, ok := c.Get(middleware.GinKeyUserEmail)
	if !ok {
		component := ui.ActionError("Your session has expired. Please log in again.")
		c.Header("Content-Type", "text/html; charset=utf-8")
		_ = component.Render(ctx, c.Writer)
		return
	}
	err := h.requestSvc.DenyRequest(ctx, id, actorEmail.(string), "Denied via UI")
	if err != nil {
		component := ui.ActionError(err.Error())
		c.Header("Content-Type", "text/html; charset=utf-8")
		_ = component.Render(ctx, c.Writer)
		return
	}

	component := ui.ActionSuccess("Request denied.")
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// RevokeSession handles the HTMX button click to revoke an active session.
func (h *UIHandler) RevokeSession(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")

	actorEmail, _ := c.Get(middleware.GinKeyUserEmail)
	err := h.sessionSvc.RevokeSession(ctx, id, actorEmail.(string))
	if err != nil {
		component := ui.ActionError(err.Error())
		c.Header("Content-Type", "text/html; charset=utf-8")
		_ = component.Render(ctx, c.Writer)
		return
	}

	component := ui.ActionSuccess("Session revoked successfully.")
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// ApproveRequestStream handles SSE streaming for approve+activate with progress.
func (h *UIHandler) ApproveRequestStream(c *gin.Context) {
	id := c.Param("id")

	actorEmail, ok := c.Get(middleware.GinKeyUserEmail)
	if !ok {
		c.String(http.StatusUnauthorized, "Your session has expired.")
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.String(http.StatusInternalServerError, "Streaming not supported.")
		return
	}

	ctx := c.Request.Context()

	progressFn := func(current, total int, accountID string) {
		var buf bytes.Buffer
		_ = ui.SessionProgressPartial(current, total, h.policies.AccountDisplayName(accountID), "Activating").Render(ctx, &buf)
		writeSSEEvent(c.Writer, "progress", buf.String())
		flusher.Flush()
	}

	err := h.requestSvc.ApproveRequestWithProgress(ctx, id, actorEmail.(string), progressFn)
	if err != nil {
		var buf bytes.Buffer
		_ = ui.ActionError(err.Error()).Render(ctx, &buf)
		writeSSEEvent(c.Writer, "complete", buf.String())
		flusher.Flush()
		return
	}

	var buf bytes.Buffer
	_ = ui.ActionSuccess("Request approved and activated. Session is now live.").Render(ctx, &buf)
	writeSSEEvent(c.Writer, "complete", buf.String())
	flusher.Flush()
}

// RevokeRequestSessionsStream handles SSE streaming for bulk session revocation with progress.
func (h *UIHandler) RevokeRequestSessionsStream(c *gin.Context) {
	id := c.Param("id")

	actorEmail, ok := c.Get(middleware.GinKeyUserEmail)
	if !ok {
		c.String(http.StatusUnauthorized, "Your session has expired.")
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.String(http.StatusInternalServerError, "Streaming not supported.")
		return
	}

	ctx := c.Request.Context()

	progressFn := func(current, total int, accountID string) {
		var buf bytes.Buffer
		_ = ui.SessionProgressPartial(current, total, h.policies.AccountDisplayName(accountID), "Revoking").Render(ctx, &buf)
		writeSSEEvent(c.Writer, "progress", buf.String())
		flusher.Flush()
	}

	err := h.sessionSvc.RevokeRequestSessions(ctx, id, actorEmail.(string), progressFn)
	if err != nil {
		var buf bytes.Buffer
		_ = ui.ActionError(err.Error()).Render(ctx, &buf)
		writeSSEEvent(c.Writer, "complete", buf.String())
		flusher.Flush()
		return
	}

	var buf bytes.Buffer
	_ = ui.ActionSuccess("All sessions revoked successfully.").Render(ctx, &buf)
	writeSSEEvent(c.Writer, "complete", buf.String())
	flusher.Flush()
}

// Policies renders the policies gallery page.
func (h *UIHandler) Policies(c *gin.Context) {
	ctx := c.Request.Context()

	userEmail, _ := c.Get(middleware.GinKeyUserEmail)
	policies := h.policySvc.GetVisiblePolicies(ctx, userEmail.(string))

	component := ui.PoliciesPage(h.layoutData(c, "Policies"), policies)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// PolicyDetailPartial renders the policy detail panel (HTMX partial).
func (h *UIHandler) PolicyDetailPartial(c *gin.Context) {
	ctx := c.Request.Context()
	policyName := c.Query("name")

	userEmail, _ := c.Get(middleware.GinKeyUserEmail)
	policies := h.policySvc.GetVisiblePolicies(ctx, userEmail.(string))

	for _, p := range policies {
		if p.Name == policyName {
			component := ui.PolicyDetailPartial(p)
			c.Header("Content-Type", "text/html; charset=utf-8")
			_ = component.Render(ctx, c.Writer)
			return
		}
	}

	c.String(http.StatusNotFound, "Policy not found")
}

// Settings renders the signed-in user's settings.
func (h *UIHandler) Settings(c *gin.Context) {
	ctx := c.Request.Context()
	prefs, err := h.preferences.Get(ctx, c.GetString(middleware.GinKeyUserEmail))
	if err != nil {
		c.String(http.StatusInternalServerError, "Failed to load settings")
		return
	}
	component := ui.SettingsPage(h.layoutData(c, "Settings"), ui.SettingsData{Preferences: prefs, Saved: c.Query("saved") != ""})
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// SaveNotificationSettings stores the events the signed-in user ticked.
func (h *UIHandler) SaveNotificationSettings(c *gin.Context) {
	ticked := make(map[string]bool)
	for _, event := range c.PostFormArray("events") {
		ticked[event] = true
	}
	prefs := make(domain.NotificationPreferences)
	for _, group := range [][]domain.NotificationEvent{domain.PersonalNotificationEvents, domain.TeamNotificationEvents} {
		for _, event := range group {
			prefs[event] = ticked[string(event)]
		}
	}
	if err := h.preferences.Save(c.Request.Context(), c.GetString(middleware.GinKeyUserEmail), prefs); err != nil {
		c.String(http.StatusInternalServerError, "Failed to save settings")
		return
	}
	c.Redirect(http.StatusSeeOther, "/settings?saved=1")
}

// AuditPage renders the SSO audit page with latest results and running status. Admin-only.
func (h *UIHandler) AuditPage(c *gin.Context) {
	if !h.requireAdmin(c) {
		return
	}
	ctx := c.Request.Context()
	isRunning := h.auditSvc.IsRunning()
	latestResult, _ := h.auditSvc.GetLatestResult(ctx)
	component := ui.AuditPage(h.layoutData(c, "Audit"), isRunning, latestResult)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_ = component.Render(ctx, c.Writer)
}

// RunAudit triggers a new audit scan and redirects back to the audit page. Admin-only.
func (h *UIHandler) RunAudit(c *gin.Context) {
	if !h.requireAdmin(c) {
		return
	}
	if err := h.auditSvc.StartAudit(c.Request.Context()); err != nil {
		if errors.Is(err, service.ErrAuditInProgress) {
			c.Redirect(http.StatusSeeOther, "/admin/audit")
			return
		}
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	c.Redirect(http.StatusSeeOther, "/admin/audit")
}

// writeSSEEvent writes a single SSE event with the given event type and data.
// SSE data fields cannot contain bare newlines, so each line is sent as a separate data: line.
func writeSSEEvent(w http.ResponseWriter, event, data string) {
	fmt.Fprintf(w, "event: %s\n", event)
	for _, line := range strings.Split(data, "\n") {
		fmt.Fprintf(w, "data: %s\n", line)
	}
	fmt.Fprint(w, "\n")
}
