package handler //nolint:testpackage

import (
	"bytes"
	"net/http"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
)

var _ = Describe("computeChartData", func() {
	It("uses 7d as default span", func() {
		result := computeChartData(nil, "invalid")
		Expect(result.Span).To(Equal("7d"))
	})

	It("returns empty values when no requests match", func() {
		result := computeChartData(nil, "7d")
		Expect(result.Span).To(Equal("7d"))
		Expect(result.Labels).NotTo(BeEmpty())
		for _, v := range result.Values {
			Expect(v).To(Equal(0))
		}
	})

	It("only counts activated requests (active, expired, revoked)", func() {
		now := time.Now()
		requests := []domain.Request{
			{Status: domain.RequestStatusActive, CreatedAt: now.Add(-1 * time.Hour)},
			{Status: domain.RequestStatusExpired, CreatedAt: now.Add(-2 * time.Hour)},
			{Status: domain.RequestStatusRevoked, CreatedAt: now.Add(-3 * time.Hour)},
			{Status: domain.RequestStatusPending, CreatedAt: now.Add(-1 * time.Hour)},
			{Status: domain.RequestStatusPending, CreatedAt: now.Add(-1 * time.Hour)},
			{Status: domain.RequestStatusDenied, CreatedAt: now.Add(-1 * time.Hour)},
		}

		result := computeChartData(requests, "7d")
		total := 0
		for _, v := range result.Values {
			total += v
		}
		Expect(total).To(Equal(3))
	})

	It("excludes requests older than the span", func() {
		now := time.Now()
		requests := []domain.Request{
			{Status: domain.RequestStatusActive, CreatedAt: now.Add(-1 * time.Hour)},
			{Status: domain.RequestStatusActive, CreatedAt: now.Add(-30 * 24 * time.Hour)}, // way older than 7d
		}

		result := computeChartData(requests, "7d")
		total := 0
		for _, v := range result.Values {
			total += v
		}
		Expect(total).To(Equal(1))
	})

	It("generates hourly buckets for 1d span", func() {
		result := computeChartData(nil, "1d")
		Expect(result.Span).To(Equal("1d"))
		Expect(len(result.Labels)).To(BeNumerically(">=", 23))
		Expect(len(result.Labels)).To(BeNumerically("<=", 25))
	})

	It("generates daily buckets for 1m span", func() {
		result := computeChartData(nil, "1m")
		Expect(result.Span).To(Equal("1m"))
		Expect(len(result.Labels)).To(BeNumerically(">=", 29))
		Expect(len(result.Labels)).To(BeNumerically("<=", 31))
	})
})

var _ = Describe("writeSSEEvent", func() {
	It("formats a single-line event correctly", func() {
		var buf bytes.Buffer
		writeSSEEvent(writerFunc(func(p []byte) (int, error) {
			return buf.Write(p)
		}), "progress", "hello")

		output := buf.String()
		Expect(output).To(ContainSubstring("event: progress\n"))
		Expect(output).To(ContainSubstring("data: hello\n"))
		Expect(output).To(HaveSuffix("\n\n"))
	})

	It("splits multi-line data into separate data fields", func() {
		var buf bytes.Buffer
		writeSSEEvent(writerFunc(func(p []byte) (int, error) {
			return buf.Write(p)
		}), "complete", "line1\nline2\nline3")

		output := buf.String()
		Expect(output).To(ContainSubstring("data: line1\n"))
		Expect(output).To(ContainSubstring("data: line2\n"))
		Expect(output).To(ContainSubstring("data: line3\n"))
	})
})

// writerFunc adapts a function into http.ResponseWriter for testing writeSSEEvent.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Header() http.Header         { return http.Header{} }
func (f writerFunc) WriteHeader(int)             {}
func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

var _ = Describe("dashboard sparkline series", func() {
	now := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	ts := sparkSampleTimes(now, 3)

	It("samples at the end of each past day and at now for today", func() {
		Expect(ts).To(Equal([]time.Time{
			time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC),
			time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC),
			now,
		}))
	})

	It("counts a request as pending until its session starts or it is decided", func() {
		approvedID := "approved"
		requests := []domain.Request{
			{ID: "still-pending", Status: domain.RequestStatusPending, CreatedAt: now.Add(-30 * time.Hour)},
			{ID: approvedID, Status: domain.RequestStatusRevoked, CreatedAt: now.Add(-40 * time.Hour), UpdatedAt: now.Add(-time.Hour)},
			{ID: "denied", Status: domain.RequestStatusDenied, CreatedAt: now.Add(-20 * time.Hour), UpdatedAt: now.Add(-10 * time.Hour)},
		}
		sessionStart := map[string]time.Time{approvedID: now.Add(-36 * time.Hour)}
		Expect(pendingSeries(requests, sessionStart, ts)).To(Equal([]int{1, 2, 1}))
	})

	It("does not count a request activated before the window as pending when cleanup revokes it later", func() {
		requests := []domain.Request{
			{ID: "late-cleanup", Status: domain.RequestStatusRevoked, CreatedAt: now.Add(-72 * time.Hour), UpdatedAt: now.Add(-time.Hour)},
		}
		Expect(pendingSeries(requests, map[string]time.Time{}, ts)).To(Equal([]int{0, 0, 0}))
	})

	It("counts sessions live at each sample, honouring revocation", func() {
		revoked := now.Add(-14 * time.Hour)
		sessions := []domain.Session{
			{StartsAt: now.Add(-40 * time.Hour), ExpiresAt: now.Add(time.Hour)},
			{StartsAt: now.Add(-20 * time.Hour), ExpiresAt: now.Add(time.Hour), RevokedAt: &revoked},
		}
		Expect(activeSessionSeries(sessions, ts)).To(Equal([]int{1, 2, 1}))
	})
})

var _ = Describe("analytics ranges", func() {
	It("uses monthly buckets for 1y", func() {
		result := computeChartData(nil, "1y")
		Expect(result.Span).To(Equal("1y"))
		Expect(result.Labels).To(HaveLen(13))
	})

	It("keeps February in the 1y range on a leap day", func() {
		rng := newChartRange("1y", time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC), nil)
		Expect(rng.buckets).To(HaveLen(13))
		Expect(rng.buckets[0]).To(Equal(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)))
	})

	It("starts all-time at the oldest request's month in the current zone", func() {
		now := time.Date(2027, 3, 15, 12, 0, 0, 0, time.UTC)
		oldest := time.Date(2027, 1, 1, 0, 30, 0, 0, time.FixedZone("EET", 2*60*60))
		rng := newChartRange("all", now, []domain.Request{{CreatedAt: oldest}})
		Expect(rng.buckets[0]).To(Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)))
	})

	It("starts all-time at the month of the oldest request", func() {
		now := time.Now()
		requests := []domain.Request{
			{Status: domain.RequestStatusActive, CreatedAt: time.Date(now.Year()-2, now.Month(), 1, 12, 0, 0, 0, now.Location())},
			{Status: domain.RequestStatusActive, CreatedAt: now},
		}
		result := computeChartData(requests, "all")
		Expect(result.Span).To(Equal("all"))
		Expect(result.Labels).To(HaveLen(25))
		Expect(result.Values[0]).To(Equal(1))
		Expect(result.Values[24]).To(Equal(1))
	})

	It("counts admin totals within the selected range only", func() {
		now := time.Now()
		requests := []domain.Request{
			{Status: domain.RequestStatusDenied, CreatedAt: now.Add(-time.Hour)},
			{Status: domain.RequestStatusDenied, CreatedAt: now.AddDate(0, -6, 0)},
			{Status: domain.RequestStatusPending, CreatedAt: now.AddDate(-3, 0, 0)},
		}
		week := computeAdminStats(requests, 0, newChartRange("7d", now, requests))
		Expect(week.TotalRequests).To(Equal(1))
		Expect(week.DeniedRequests).To(Equal(1))
		Expect(week.PendingRequests).To(Equal(1))

		year := computeAdminStats(requests, 0, newChartRange("1y", now, requests))
		Expect(year.TotalRequests).To(Equal(2))
		Expect(year.DeniedRequests).To(Equal(2))

		all := computeAdminStats(requests, 0, newChartRange("all", now, requests))
		Expect(all.TotalRequests).To(Equal(3))
		Expect(all.Span).To(Equal("all"))
	})
})
