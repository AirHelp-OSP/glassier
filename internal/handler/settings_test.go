package handler //nolint:testpackage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/domain"
	"glassier/internal/middleware"
)

type fakePreferences map[string]domain.NotificationPreferences

func (f fakePreferences) Get(_ context.Context, email string) (domain.NotificationPreferences, error) {
	return f[email], nil
}

func (f fakePreferences) Save(_ context.Context, email string, prefs domain.NotificationPreferences) error {
	f[email] = prefs
	return nil
}

func (f fakePreferences) ListSubscribers(context.Context, domain.NotificationEvent) ([]string, error) {
	return nil, nil
}

var _ = Describe("SaveNotificationSettings", func() {
	It("stores the ticked events for the signed-in user and ignores unknown ones", func() {
		gin.SetMode(gin.TestMode)
		prefs := fakePreferences{}
		h := &UIHandler{preferences: prefs}
		engine := gin.New()
		engine.Use(func(c *gin.Context) { c.Set(middleware.GinKeyUserEmail, "alice@example.com") })
		engine.POST("/settings/notifications", h.SaveNotificationSettings)

		form := url.Values{"events": {string(domain.NotifyMySessionEnded), string(domain.NotifyTeamApprovalNeeded), "bogus"}}
		req := httptest.NewRequest(http.MethodPost, "/settings/notifications", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		Expect(w.Code).To(Equal(http.StatusSeeOther))
		Expect(w.Header().Get("Location")).To(Equal("/settings?saved=1"))
		Expect(prefs).To(HaveLen(1))
		saved := prefs["alice@example.com"]
		Expect(saved).To(HaveLen(len(domain.PersonalNotificationEvents) + len(domain.TeamNotificationEvents)))
		for event, enabled := range saved {
			Expect(enabled).To(Equal(event == domain.NotifyMySessionEnded || event == domain.NotifyTeamApprovalNeeded), string(event))
		}
	})
})
