package handler

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/gin-gonic/gin"
	"glassier/internal/middleware"
	"glassier/internal/repository"
	"glassier/internal/service"
)

type Router struct {
	Engine *gin.Engine
}

func NewRouter() *Router {
	return &Router{Engine: gin.Default()}
}

// RegisterAPIRoutes mounts Huma on /api and registers its operations. Call it only after all
// engine middleware is registered: a Gin group copies the engine's middleware at creation time.
func RegisterAPIRoutes(engine *gin.Engine, requestSvc *service.RequestService, sessionSvc *service.SessionService, sessionRepo repository.SessionRepository) {
	config := huma.DefaultConfig("Glassier API", "1.0.0")
	config.Info.Description = "Break glass policy system for temporary elevated IAM access"
	config.Servers = []*huma.Server{
		{URL: "/api"},
	}

	api := humagin.NewWithGroup(engine, engine.Group("/api"), config)

	// Huma's docs UI (Stoplight Elements) embeds apiDescriptionUrl="/openapi.yaml"
	// because getAPIPrefix requires a full URL with scheme to detect the /api prefix.
	// Redirect the root-level spec paths to the actual /api-prefixed endpoints.
	engine.GET("/openapi.yaml", func(c *gin.Context) {
		c.Redirect(http.StatusTemporaryRedirect, "/api/openapi.yaml")
	})
	engine.GET("/openapi.json", func(c *gin.Context) {
		c.Redirect(http.StatusTemporaryRedirect, "/api/openapi.json")
	})

	registerRequestRoutes(api, requestSvc)
	registerSessionRoutes(api, sessionSvc, sessionRepo)
}

// RegisterStaticRoutes serves static assets (CSS, JS) for the UI.
func RegisterStaticRoutes(engine *gin.Engine) {
	engine.Static("/static", "./assets")
}

// RegisterUIRoutes registers all HTMX UI routes on the Gin engine.
func RegisterUIRoutes(engine *gin.Engine, handler *UIHandler) {
	engine.GET("/", handler.Dashboard)
	engine.GET("/partials/dashboard-stats", handler.DashboardStatsPartial)
	engine.GET("/partials/dashboard-chart", handler.DashboardChartPartial)
	engine.GET("/partials/policy-options", handler.PolicyOptionsPartial)
	engine.GET("/policies", handler.Policies)
	engine.GET("/partials/policy-detail", handler.PolicyDetailPartial)
	engine.GET("/requests", handler.UserRequestsList)
	engine.GET("/requests/new", handler.RequestForm)
	engine.GET("/requests/:id", handler.RequestDetail)
	engine.POST("/requests", handler.CreateRequest)
	engine.POST("/requests/:id/approve", handler.ApproveRequest)
	engine.POST("/requests/:id/deny", handler.DenyRequest)
	engine.POST("/sessions/:id/revoke", handler.RevokeSession)
	engine.POST("/requests/:id/extend", handler.ExtendSession)
	engine.POST("/extensions/:id/approve", handler.DecideExtension(true))
	engine.POST("/extensions/:id/deny", handler.DecideExtension(false))
	engine.GET("/requests/:id/approve/stream", middleware.RequireSameOrigin(), handler.ApproveRequestStream)
	engine.GET("/requests/:id/revoke-sessions/stream", middleware.RequireSameOrigin(), handler.RevokeRequestSessionsStream)

	engine.GET("/settings", handler.Settings)
	engine.POST("/settings/notifications", handler.SaveNotificationSettings)

	admin := engine.Group("/admin")
	admin.GET("/analytics", handler.AdminAnalytics)
	admin.GET("/requests", handler.AdminRequestsList)
	admin.GET("/audit", handler.AuditPage)
	admin.POST("/audit/run", handler.RunAudit)
	admin.GET("/partials/dashboard-stats", handler.AdminDashboardStatsPartial)
	admin.GET("/partials/dashboard-chart", handler.AdminDashboardChartPartial)

	// Preserve old admin bookmarks pointing at the legacy /audit URL.
	engine.GET("/audit", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/admin/audit")
	})
}
