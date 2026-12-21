package handler //nolint:testpackage

import (
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/middleware"
	"go.uber.org/zap"
)

var _ = Describe("RegisterAPIRoutes", func() {
	It("puts /api behind middleware registered on the engine before it", func() {
		gin.SetMode(gin.TestMode)
		router := NewRouter()
		router.Engine.Use(middleware.AuthMiddleware(zap.NewNop(), []byte("secret")))
		RegisterAPIRoutes(router.Engine, nil, nil, nil)

		for _, path := range []string{"/api/requests", "/api/sessions", "/api/requests/x", "/api/requests/x/sessions"} {
			w := httptest.NewRecorder()
			router.Engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			Expect(w.Code).To(Equal(http.StatusFound), path)
			Expect(w.Header().Get("Location")).To(Equal("/auth/login"), path)
		}
	})
})
