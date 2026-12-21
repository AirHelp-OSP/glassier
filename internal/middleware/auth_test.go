package middleware //nolint:testpackage

import (
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/zap"
)

var _ = Describe("isPublicPath", func() {
	DescribeTable("correctly classifies paths",
		func(path string, expected bool) {
			Expect(isPublicPath(path)).To(Equal(expected))
		},
		Entry("health endpoint", "/health", true),
		Entry("metrics endpoint", "/metrics", true),
		Entry("auth login", "/auth/login", true),
		Entry("auth callback", "/auth/callback", true),
		Entry("auth bare", "/auth", true),
		Entry("removed slack webhooks", "/slack/commands", false),
		Entry("root", "/", false),
		Entry("requests list", "/requests", false),
		Entry("API requests", "/api/requests", false),
		Entry("sessions", "/sessions", false),
		Entry("audit", "/admin/audit", false),
	)
})

var _ = Describe("Session Cookie", func() {
	var secret []byte

	BeforeEach(func() {
		secret = []byte("test-secret-key-32-bytes-long!!")
	})

	Describe("encode and decode round-trip", func() {
		It("preserves session data", func() {
			session := SessionData{
				Email:     "alice@example.com",
				Name:      "Alice",
				ExpiresAt: time.Now().Add(8 * time.Hour).Truncate(time.Second),
			}

			encoded, err := encodeSessionCookie(session, secret)
			Expect(err).NotTo(HaveOccurred())
			Expect(encoded).To(ContainSubstring("."))

			decoded, err := decodeSessionCookie(encoded, secret)
			Expect(err).NotTo(HaveOccurred())
			Expect(decoded.Email).To(Equal(session.Email))
			Expect(decoded.Name).To(Equal(session.Name))
			Expect(decoded.ExpiresAt.Unix()).To(Equal(session.ExpiresAt.Unix()))
		})
	})

	Describe("decode with invalid input", func() {
		It("rejects cookie without separator", func() {
			_, err := decodeSessionCookie("noseparator", secret)
			Expect(err).To(Equal(errInvalidCookie))
		})

		It("rejects cookie with tampered signature", func() {
			session := SessionData{
				Email:     "alice@example.com",
				Name:      "Alice",
				ExpiresAt: time.Now().Add(8 * time.Hour),
			}

			encoded, err := encodeSessionCookie(session, secret)
			Expect(err).NotTo(HaveOccurred())

			// Tamper with signature
			tampered := encoded[:len(encoded)-3] + "xxx"
			_, err = decodeSessionCookie(tampered, secret)
			Expect(err).To(Equal(errInvalidSignature))
		})

		It("rejects cookie signed with different secret", func() {
			session := SessionData{
				Email:     "alice@example.com",
				Name:      "Alice",
				ExpiresAt: time.Now().Add(8 * time.Hour),
			}

			encoded, err := encodeSessionCookie(session, secret)
			Expect(err).NotTo(HaveOccurred())

			otherSecret := []byte("different-secret-key-32-bytes!!")
			_, err = decodeSessionCookie(encoded, otherSecret)
			Expect(err).To(Equal(errInvalidSignature))
		})
	})
})

var _ = Describe("AuthMiddleware", func() {
	var (
		engine *gin.Engine
		logger *zap.Logger
		secret []byte
	)

	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
		logger = zap.NewNop()
		secret = []byte("test-secret-key-32-bytes-long!!")
	})

	setupEngine := func() {
		engine = gin.New()
		engine.Use(AuthMiddleware(logger, secret))
		engine.GET("/health", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
		engine.GET("/auth/login", func(c *gin.Context) { c.String(http.StatusOK, "login") })
		engine.POST("/dashboard", func(c *gin.Context) { c.String(http.StatusOK, "posted") })
		engine.GET("/dashboard", func(c *gin.Context) {
			email, _ := c.Get(GinKeyUserEmail)
			name, _ := c.Get(GinKeyUserName)
			c.String(http.StatusOK, "%s|%s", email, name)
		})
	}

	It("allows public paths without authentication", func() {
		setupEngine()

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/health", nil)
		engine.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))

		w = httptest.NewRecorder()
		req = httptest.NewRequest("GET", "/auth/login", nil)
		engine.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
	})

	It("redirects to login when no session cookie is present", func() {
		setupEngine()

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/dashboard", nil)
		engine.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusFound))
		Expect(w.Header().Get("Location")).To(Equal("/auth/login?return_to=%2Fdashboard"))
	})

	It("redirects to login when session cookie is invalid", func() {
		setupEngine()

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/dashboard", nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "bad-cookie"})
		engine.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusFound))
		Expect(w.Header().Get("Location")).To(Equal("/auth/login?return_to=%2Fdashboard"))
	})

	It("redirects to login when session cookie is expired", func() {
		setupEngine()

		session := SessionData{
			Email:     "alice@example.com",
			Name:      "Alice",
			ExpiresAt: time.Now().Add(-1 * time.Hour),
		}
		cookieValue, err := encodeSessionCookie(session, secret)
		Expect(err).NotTo(HaveOccurred())

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/dashboard", nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookieValue})
		engine.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusFound))
		Expect(w.Header().Get("Location")).To(Equal("/auth/login?return_to=%2Fdashboard"))
	})

	It("sets context values for valid session", func() {
		setupEngine()

		session := SessionData{
			Email:     "alice@example.com",
			Name:      "Alice",
			ExpiresAt: time.Now().Add(1 * time.Hour),
		}
		cookieValue, err := encodeSessionCookie(session, secret)
		Expect(err).NotTo(HaveOccurred())

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/dashboard", nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookieValue})
		engine.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Body.String()).To(Equal("alice@example.com|Alice"))
	})

	It("keeps the query string of the requested page", func() {
		setupEngine()

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/dashboard?tab=pending", nil)
		engine.ServeHTTP(w, req)
		Expect(w.Header().Get("Location")).To(Equal("/auth/login?return_to=%2Fdashboard%3Ftab%3Dpending"))
	})

	It("does not ask to return to a form submission", func() {
		setupEngine()

		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/dashboard", nil)
		engine.ServeHTTP(w, req)
		Expect(w.Header().Get("Location")).To(Equal("/auth/login"))
	})

	It("treats HEAD like a page load", func() {
		setupEngine()
		engine.HEAD("/dashboard", func(c *gin.Context) { c.Status(http.StatusOK) })

		w := httptest.NewRecorder()
		req := httptest.NewRequest("HEAD", "/dashboard", nil)
		engine.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusFound))
		Expect(w.Header().Get("Location")).To(Equal("/auth/login?return_to=%2Fdashboard"))
	})

	It("does not ask to return to an API call", func() {
		setupEngine()
		engine.GET("/api/requests", func(c *gin.Context) { c.String(http.StatusOK, "api") })

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/requests", nil)
		engine.ServeHTTP(w, req)
		Expect(w.Header().Get("Location")).To(Equal("/auth/login"))
	})

	It("sends HTMX requests to login with HX-Redirect back to the current page", func() {
		setupEngine()

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/dashboard", nil)
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Current-URL", "https://glassier.example/requests?status=pending")
		engine.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Header().Get("Location")).To(BeEmpty())
		Expect(w.Header().Get("HX-Redirect")).To(Equal("/auth/login?return_to=%2Frequests%3Fstatus%3Dpending"))
		Expect(w.Body.String()).To(BeEmpty())
	})

	It("sends HTMX form submissions to login with HX-Redirect", func() {
		setupEngine()

		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/dashboard", nil)
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Current-URL", "https://glassier.example/requests/new")
		engine.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Header().Get("HX-Redirect")).To(Equal("/auth/login?return_to=%2Frequests%2Fnew"))
	})

	It("drops an unsafe HX-Current-URL", func() {
		setupEngine()

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/dashboard", nil)
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Current-URL", "https://glassier.example/auth/login")
		engine.ServeHTTP(w, req)
		Expect(w.Header().Get("HX-Redirect")).To(Equal("/auth/login"))
	})

	It("sends HTMX requests without HX-Current-URL to plain login", func() {
		setupEngine()

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/dashboard", nil)
		req.Header.Set("HX-Request", "true")
		engine.ServeHTTP(w, req)
		Expect(w.Header().Get("HX-Redirect")).To(Equal("/auth/login"))
	})
})

var _ = Describe("SafeReturnPath", func() {
	DescribeTable("keeps local pages and drops everything else",
		func(target, expected string) {
			Expect(SafeReturnPath(target)).To(Equal(expected))
		},
		Entry("local page", "/requests/new", "/requests/new"),
		Entry("local page with query", "/requests?status=pending", "/requests?status=pending"),
		Entry("empty", "", ""),
		Entry("relative path", "requests/new", ""),
		Entry("absolute URL", "https://evil.example/requests/new", ""),
		Entry("protocol-relative URL", "//evil.example/requests/new", ""),
		Entry("backslash host", "/\\evil.example/requests/new", ""),
		Entry("auth endpoint", "/auth/login", ""),
		Entry("auth callback", "/auth/callback?code=x", ""),
		Entry("auth with trailing slash", "/auth/", ""),
		Entry("dot segments into auth", "/x/../auth/login", ""),
		Entry("encoded dot segments into auth", "/x/%2e%2e/auth/login", ""),
		Entry("dot segment then backslash host", "/./\\evil.example/path", ""),
		Entry("backslash anywhere", "/a\\b", ""),
		Entry("tab", "/\t/evil.example", ""),
		Entry("control character", "/requests\x00", ""),
		Entry("userinfo", "//user@evil.example/", ""),
		Entry("triple slash host", "///evil.example/", ""),
		Entry("local page with dot segments", "/a/../requests", "/a/../requests"),
		Entry("page named like auth", "/authors", "/authors"),
	)
})
