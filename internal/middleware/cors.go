package middleware

import (
	"time"

	"github.com/gin-contrib/cors"
)

// CORSConfig is the CORS policy for the given allowed origins.
func CORSConfig(allowedOrigins []string) cors.Config {
	return cors.Config{
		AllowOrigins:     allowedOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Content-Type", "Authorization"},
		ExposeHeaders:    []string{"X-Total-Count"},
		AllowCredentials: true,
		MaxAge:           24 * time.Hour,
	}
}
