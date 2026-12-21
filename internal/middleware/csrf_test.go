package middleware

import (
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("CSRF Protection", func() {
	var engine *gin.Engine

	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
		engine = gin.New()
		csrf, err := CSRFProtection([]string{"https://trusted.example.com", ""})
		Expect(err).NotTo(HaveOccurred())
		engine.Use(csrf)
		ok := func(c *gin.Context) { c.Status(http.StatusOK) }
		engine.POST("/requests/:id/approve", ok)
		engine.GET("/requests/:id/approve/stream", RequireSameOrigin(), ok)
		engine.GET("/live/stream", ok)
		engine.GET("/requests/:id", ok)
	})

	do := func(method, path string, headers map[string]string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		engine.ServeHTTP(w, req)
		return w.Code
	}

	It("allows same-origin POST", func() {
		Expect(do("POST", "/requests/1/approve", map[string]string{"Sec-Fetch-Site": "same-origin"})).To(Equal(http.StatusOK))
	})

	It("rejects cross-site POST", func() {
		Expect(do("POST", "/requests/1/approve", map[string]string{"Sec-Fetch-Site": "cross-site"})).To(Equal(http.StatusForbidden))
	})

	It("rejects POST with a foreign Origin when Sec-Fetch-Site is absent", func() {
		Expect(do("POST", "/requests/1/approve", map[string]string{"Origin": "https://evil.com"})).To(Equal(http.StatusForbidden))
	})

	It("allows non-browser POST without Origin or Sec-Fetch-Site ", func() {
		Expect(do("POST", "/requests/1/approve", nil)).To(Equal(http.StatusOK))
	})

	It("allows same-origin EventSource stream", func() {
		Expect(do("GET", "/requests/1/approve/stream", map[string]string{"Sec-Fetch-Site": "same-origin"})).To(Equal(http.StatusOK))
	})

	It("rejects cross-site navigation to a stream endpoint", func() {
		Expect(do("GET", "/requests/1/approve/stream", map[string]string{"Sec-Fetch-Site": "cross-site"})).To(Equal(http.StatusForbidden))
	})

	It("allows cross-site POST from a trusted CORS origin", func() {
		Expect(do("POST", "/requests/1/approve", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://trusted.example.com"})).To(Equal(http.StatusOK))
	})

	It("rejects an invalid trusted origin", func() {
		_, err := CSRFProtection([]string{"https://example.com/path"})
		Expect(err).To(HaveOccurred())
	})

	It("only requires same-origin on routes that opt in", func() {
		Expect(do("GET", "/live/stream", map[string]string{"Sec-Fetch-Site": "cross-site"})).To(Equal(http.StatusOK))
	})

	It("allows cross-site navigation to read-only pages", func() {
		Expect(do("GET", "/requests/1", map[string]string{"Sec-Fetch-Site": "cross-site"})).To(Equal(http.StatusOK))
	})
})
