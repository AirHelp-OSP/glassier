package middleware

import (
	"net/http"
	"net/http/httptest"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("CORS Middleware", func() {
	var engine *gin.Engine

	setupEngine := func(allowedOrigins []string) {
		gin.SetMode(gin.TestMode)
		engine = gin.New()
		engine.Use(cors.New(CORSConfig(allowedOrigins)))
		engine.GET("/api/requests", func(c *gin.Context) {
			c.String(http.StatusOK, "ok")
		})
	}

	It("sets CORS headers for allowed origin", func() {
		setupEngine([]string{"https://glassier.example.com"})

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/requests", nil)
		req.Header.Set("Origin", "https://glassier.example.com")
		engine.ServeHTTP(w, req)

		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Header().Get("Access-Control-Allow-Origin")).To(Equal("https://glassier.example.com"))
		Expect(w.Header().Get("Access-Control-Allow-Credentials")).To(Equal("true"))
		Expect(w.Header().Get("Access-Control-Expose-Headers")).To(ContainSubstring("X-Total-Count"))
	})

	It("rejects requests from disallowed origin with 403", func() {
		setupEngine([]string{"https://glassier.example.com"})

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/requests", nil)
		req.Header.Set("Origin", "https://evil.com")
		engine.ServeHTTP(w, req)

		Expect(w.Code).To(Equal(http.StatusForbidden))
		Expect(w.Header().Get("Access-Control-Allow-Origin")).To(BeEmpty())
	})

	It("handles OPTIONS preflight with 204", func() {
		setupEngine([]string{"https://glassier.example.com"})

		w := httptest.NewRecorder()
		req := httptest.NewRequest("OPTIONS", "/api/requests", nil)
		req.Header.Set("Origin", "https://glassier.example.com")
		req.Header.Set("Access-Control-Request-Method", "POST")
		engine.ServeHTTP(w, req)

		Expect(w.Code).To(Equal(http.StatusNoContent))
		Expect(w.Header().Get("Access-Control-Allow-Origin")).To(Equal("https://glassier.example.com"))
		Expect(w.Header().Get("Access-Control-Allow-Methods")).To(ContainSubstring("POST"))
	})

	It("passes through requests without Origin header", func() {
		setupEngine([]string{"https://glassier.example.com"})

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/requests", nil)
		engine.ServeHTTP(w, req)

		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Header().Get("Access-Control-Allow-Origin")).To(BeEmpty())
	})

	It("supports multiple allowed origins", func() {
		setupEngine([]string{"https://app1.example.com", "https://app2.example.com"})

		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/requests", nil)
		req.Header.Set("Origin", "https://app2.example.com")
		engine.ServeHTTP(w, req)

		Expect(w.Code).To(Equal(http.StatusOK))
		Expect(w.Header().Get("Access-Control-Allow-Origin")).To(Equal("https://app2.example.com"))
	})
})
