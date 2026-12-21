package handler //nolint:testpackage

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/zitadel/oidc/v3/pkg/client/rp"
	"go.uber.org/zap"
	"golang.org/x/oauth2"
)

var _ = Describe("AuthHandler.Callback state verification", func() {
	var engine *gin.Engine

	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
		engine = gin.New()
		h := &AuthHandler{logger: zap.NewNop()}
		engine.GET("/auth/callback", h.Callback)
	})

	callback := func(state, cookieState string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/auth/callback?code=abc&state="+state, nil)
		if cookieState != "" {
			req.AddCookie(&http.Cookie{Name: stateCookieName, Value: cookieState})
		}
		engine.ServeHTTP(w, req)
		return w
	}

	It("rejects a callback without a state cookie", func() {
		Expect(callback("attacker", "").Code).To(Equal(http.StatusBadRequest))
	})

	It("rejects a callback whose state does not match the cookie", func() {
		Expect(callback("attacker", "expected").Code).To(Equal(http.StatusBadRequest))
	})

	It("lets a callback with matching state past the state check", func() {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/auth/callback?state=expected", nil)
		req.AddCookie(&http.Cookie{Name: stateCookieName, Value: "expected"})
		engine.ServeHTTP(w, req)

		Expect(w.Code).To(Equal(http.StatusBadRequest))
		Expect(w.Body.String()).To(Equal("missing authorization code"))
	})

	It("clears the state cookie", func() {
		w := callback("attacker", "expected")
		Expect(w.Header().Get("Set-Cookie")).To(ContainSubstring(stateCookieName + "=;"))
	})
})

var _ = Describe("AuthHandler return to the requested page", func() {
	var engine *gin.Engine

	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
		provider, err := rp.NewRelyingPartyOAuth(&oauth2.Config{
			ClientID: "glassier",
			Endpoint: oauth2.Endpoint{AuthURL: "https://idp.example/authorize"},
		})
		Expect(err).NotTo(HaveOccurred())
		h := &AuthHandler{logger: zap.NewNop(), provider: provider}
		engine = gin.New()
		engine.GET("/auth/login", h.Login)
		engine.GET("/after-login", func(c *gin.Context) { c.String(http.StatusOK, h.postLoginTarget(c)) })
	})

	returnCookie := func(w *httptest.ResponseRecorder) *http.Cookie {
		for _, c := range w.Result().Cookies() {
			if c.Name == returnToCookieName {
				return c
			}
		}
		return nil
	}

	afterLogin := func(cookieValue string) string {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/after-login", nil)
		if cookieValue != "" {
			req.AddCookie(&http.Cookie{Name: returnToCookieName, Value: cookieValue})
		}
		engine.ServeHTTP(w, req)
		return w.Body.String()
	}

	login := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/auth/login"+query, nil))
		return w
	}

	expectCleared := func(w *httptest.ResponseRecorder) {
		cookie := returnCookie(w)
		Expect(cookie).NotTo(BeNil())
		Expect(cookie.MaxAge).To(BeNumerically("<", 0))
		Expect(cookie.Path).To(Equal("/auth/callback"))
	}

	It("remembers the requested page across the login round trip", func() {
		w := login("?return_to=" + url.QueryEscape("/requests?status=pending&page=2"))

		Expect(w.Code).To(Equal(http.StatusFound))
		cookie := returnCookie(w)
		Expect(cookie).NotTo(BeNil())
		Expect(cookie.MaxAge).To(BeNumerically(">", 0))
		Expect(afterLogin(cookie.Value)).To(Equal("/requests?status=pending&page=2"))
	})

	It("clears the remembered page when it is on another host", func() {
		expectCleared(login("?return_to=" + url.QueryEscape("//evil.example/")))
	})

	It("clears the remembered page when none is requested", func() {
		expectCleared(login(""))
	})

	It("clears the remembered page when it is too long to store", func() {
		expectCleared(login("?return_to=" + url.QueryEscape("/requests?q="+strings.Repeat("a", maxReturnToLen))))
	})

	It("lands on the dashboard when a later login has no page after an abandoned one", func() {
		first := returnCookie(login("?return_to=" + url.QueryEscape("/requests/new")))
		Expect(first).NotTo(BeNil())

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
		req.AddCookie(first)
		engine.ServeHTTP(w, req)
		expectCleared(w)
	})

	It("lands on the dashboard when no page was requested", func() {
		Expect(afterLogin("")).To(Equal("/"))
	})

	It("lands on the dashboard when the remembered page is not local", func() {
		Expect(afterLogin("https://evil.example/")).To(Equal("/"))
	})
})
