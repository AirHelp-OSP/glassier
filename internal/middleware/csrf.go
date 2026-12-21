package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// CSRFProtection rejects cross-origin non-safe requests using Sec-Fetch-Site/Origin.
// Origins allowed by CORS are trusted too, otherwise their credentialed requests would be rejected.
func CSRFProtection(trustedOrigins []string) (gin.HandlerFunc, error) {
	cop := http.NewCrossOriginProtection()
	for _, origin := range trustedOrigins {
		if origin == "" {
			continue
		}
		if err := cop.AddTrustedOrigin(origin); err != nil {
			return nil, err
		}
	}
	return func(c *gin.Context) {
		if err := cop.Check(c.Request); err != nil {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	}, nil
}

// RequireSameOrigin guards GET routes that change state (EventSource can only GET), which
// CSRFProtection lets through as safe methods. A cross-site navigation is never same-origin.
func RequireSameOrigin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("Sec-Fetch-Site") != "same-origin" {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	}
}
