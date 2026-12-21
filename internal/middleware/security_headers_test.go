package middleware

import (
	"net/http"
	"net/http/httptest"

	"github.com/gin-contrib/secure"
	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Security Headers Middleware", func() {
	var engine *gin.Engine

	csp := "default-src 'self'; script-src 'self' 'unsafe-inline' https://unpkg.com https://cdn.jsdelivr.net; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; font-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

	setupEngine := func(isDevelopment bool) {
		gin.SetMode(gin.TestMode)
		engine = gin.New()
		engine.Use(secure.New(secure.Config{
			IsDevelopment:         isDevelopment,
			SSLRedirect:           false,
			SSLProxyHeaders:       map[string]string{"X-Forwarded-Proto": "https"},
			STSSeconds:            315360000,
			STSIncludeSubdomains:  true,
			FrameDeny:             true,
			ContentTypeNosniff:    true,
			BrowserXssFilter:      true,
			IENoOpen:              true,
			ReferrerPolicy:        "strict-origin-when-cross-origin",
			ContentSecurityPolicy: csp,
		}))
		engine.GET("/test", func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})
	}

	Describe("production mode", func() {
		BeforeEach(func() {
			setupEngine(false)
		})

		It("sets X-Frame-Options header", func() {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/test", nil)
			engine.ServeHTTP(w, req)

			Expect(w.Header().Get("X-Frame-Options")).To(Equal("DENY"))
		})

		It("sets X-Content-Type-Options header", func() {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/test", nil)
			engine.ServeHTTP(w, req)

			Expect(w.Header().Get("X-Content-Type-Options")).To(Equal("nosniff"))
		})

		It("sets X-XSS-Protection header", func() {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/test", nil)
			engine.ServeHTTP(w, req)

			Expect(w.Header().Get("X-Xss-Protection")).To(Equal("1; mode=block"))
		})

		It("sets Content-Security-Policy header", func() {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/test", nil)
			engine.ServeHTTP(w, req)

			Expect(w.Header().Get("Content-Security-Policy")).To(Equal(csp))
		})

		It("sets Referrer-Policy header", func() {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/test", nil)
			engine.ServeHTTP(w, req)

			Expect(w.Header().Get("Referrer-Policy")).To(Equal("strict-origin-when-cross-origin"))
		})

		It("sets Strict-Transport-Security header when X-Forwarded-Proto is https", func() {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/test", nil)
			req.Header.Set("X-Forwarded-Proto", "https")
			engine.ServeHTTP(w, req)

			Expect(w.Header().Get("Strict-Transport-Security")).To(Equal("max-age=315360000; includeSubdomains"))
		})

		It("does not redirect HTTP to HTTPS (reverse proxy handles SSL)", func() {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/test", nil)
			engine.ServeHTTP(w, req)

			Expect(w.Code).To(Equal(http.StatusOK))
		})
	})

	Describe("development mode", func() {
		BeforeEach(func() {
			setupEngine(true)
		})

		It("does not set security headers", func() {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/test", nil)
			engine.ServeHTTP(w, req)

			Expect(w.Code).To(Equal(http.StatusOK))
			Expect(w.Header().Get("X-Frame-Options")).To(BeEmpty())
			Expect(w.Header().Get("X-Content-Type-Options")).To(BeEmpty())
			Expect(w.Header().Get("Content-Security-Policy")).To(BeEmpty())
			Expect(w.Header().Get("Strict-Transport-Security")).To(BeEmpty())
			Expect(w.Header().Get("Referrer-Policy")).To(BeEmpty())
		})
	})
})
