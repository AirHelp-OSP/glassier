package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// contextKey is a custom type for context.WithValue keys to avoid collisions.
type contextKey string

const (
	// SessionCookieName is the name of the cookie used to store the user session.
	SessionCookieName = "glassier_session"

	// ContextKeyUserEmail is the context key for the authenticated user's email.
	ContextKeyUserEmail contextKey = "user_email"

	// ContextKeyUserName is the context key for the authenticated user's display name.
	ContextKeyUserName contextKey = "user_name"

	// GinKeyUserEmail is the Gin context key for the authenticated user's email.
	GinKeyUserEmail = "user_email"

	// GinKeyUserName is the Gin context key for the authenticated user's display name.
	GinKeyUserName = "user_name"

	ctxKeyUserEmail = ContextKeyUserEmail
	ctxKeyUserName  = ContextKeyUserName

	// sessionMaxAge is the maximum age of a session cookie (8 hours).
	sessionMaxAge = 8 * time.Hour
)

// SessionData holds the minimal user information stored in the session cookie.
type SessionData struct {
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	ExpiresAt time.Time `json:"expires_at"`
}

// AuthMiddleware returns a Gin middleware that enforces OIDC authentication
// on all routes except public paths (/health, /metrics, /auth/*).
func AuthMiddleware(logger *zap.Logger, cookieSecret []byte) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path

		// Skip authentication for public paths
		if isPublicPath(path) {
			c.Next()
			return
		}

		// Check for session cookie
		cookieValue, err := c.Cookie(SessionCookieName)
		if err != nil || cookieValue == "" {
			logger.Debug("No session cookie found, redirecting to login",
				zap.String("path", path),
			)
			redirectToLogin(c)
			return
		}

		// Decode and verify the session cookie
		session, err := decodeSessionCookie(cookieValue, cookieSecret)
		if err != nil {
			logger.Debug("Invalid session cookie",
				zap.Error(err),
				zap.String("path", path),
			)
			// Clear the invalid cookie
			clearSessionCookie(c)
			redirectToLogin(c)
			return
		}

		// Check if session has expired
		if time.Now().After(session.ExpiresAt) {
			logger.Debug("Session expired",
				zap.String("email", session.Email),
				zap.String("path", path),
			)
			clearSessionCookie(c)
			redirectToLogin(c)
			return
		}

		// Store user info in Gin context for UI handlers
		c.Set(GinKeyUserEmail, session.Email)
		c.Set(GinKeyUserName, session.Name)

		// Also store in request context for Huma API handlers
		ctx := context.WithValue(c.Request.Context(), ctxKeyUserEmail, session.Email)
		ctx = context.WithValue(ctx, ctxKeyUserName, session.Name)
		c.Request = c.Request.WithContext(ctx)

		c.Next()
	}
}

// isPublicPath returns true if the path should be accessible without authentication.
func isPublicPath(path string) bool {
	if path == "/health" || path == "/metrics" {
		return true
	}
	if strings.HasPrefix(path, "/auth/") || path == "/auth" {
		return true
	}
	return false
}

// redirectToLogin sends the user to the login endpoint. A page load carries
// the requested page along so the login can end there instead of on the
// dashboard. Form submissions and API calls do not: replaying the first loses
// its body, and the others are not pages to land on. HTMX requests get
// HX-Redirect with the page the user is on, because htmx would follow a 302
// inside the XHR and swap the login page into the targeted fragment.
func redirectToLogin(c *gin.Context) {
	var returnTo string
	if c.GetHeader("HX-Request") != "" {
		if u, err := url.Parse(c.GetHeader("HX-Current-URL")); err == nil && u.Path != "" {
			returnTo = u.RequestURI()
		}
		c.Header("HX-Redirect", loginURL(returnTo))
		c.AbortWithStatus(http.StatusOK)
		return
	}

	isPageLoad := (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) &&
		!strings.HasPrefix(c.Request.URL.Path, "/api/")
	if isPageLoad {
		returnTo = c.Request.URL.RequestURI()
	}
	c.Redirect(http.StatusFound, loginURL(returnTo))
	c.Abort()
}

func loginURL(returnTo string) string {
	if returnTo = SafeReturnPath(returnTo); returnTo != "" {
		return "/auth/login?return_to=" + url.QueryEscape(returnTo)
	}
	return "/auth/login"
}

// SafeReturnPath returns target when it is a page of this app, or "" when it
// is not. Every post-login redirect goes through it, so a crafted link cannot
// send a freshly logged-in user to another host or back into the login flow.
func SafeReturnPath(target string) string {
	// Browsers treat "\" as "/" and "///host" as "//host", so both could
	// point at another host even though url.Parse sees no host.
	if target == "" || target[0] != '/' || strings.HasPrefix(target, "//") || strings.ContainsRune(target, '\\') {
		return ""
	}
	u, err := url.Parse(target)
	if err != nil || u.IsAbs() || u.Host != "" || u.User != nil {
		return ""
	}
	if p := path.Clean(u.Path); p == "/auth" || strings.HasPrefix(p, "/auth/") {
		return ""
	}
	return target
}

// SetSessionCookie creates and sets a signed session cookie on the response.
func SetSessionCookie(c *gin.Context, email, name string, cookieSecret []byte, secure bool) {
	session := SessionData{
		Email:     email,
		Name:      name,
		ExpiresAt: time.Now().Add(sessionMaxAge),
	}

	value, err := encodeSessionCookie(session, cookieSecret)
	if err != nil {
		return
	}

	maxAge := int(sessionMaxAge.Seconds())
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(SessionCookieName, value, maxAge, "/", "", secure, true)
}

// clearSessionCookie removes the session cookie from the response.
func clearSessionCookie(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(SessionCookieName, "", -1, "/", "", false, true)
}

// ClearSessionCookie is the exported version for use by the auth handler.
func ClearSessionCookie(c *gin.Context) {
	clearSessionCookie(c)
}

// encodeSessionCookie serializes and signs the session data.
// Format: base64(json) + "." + base64(hmac-sha256).
func encodeSessionCookie(session SessionData, secret []byte) (string, error) {
	data, err := json.Marshal(session)
	if err != nil {
		return "", err
	}

	payload := base64.RawURLEncoding.EncodeToString(data)
	signature := computeHMAC(payload, secret)

	return payload + "." + signature, nil
}

// decodeSessionCookie verifies the signature and deserializes session data.
func decodeSessionCookie(value string, secret []byte) (*SessionData, error) {
	parts := strings.SplitN(value, ".", 2)
	if len(parts) != 2 {
		return nil, errInvalidCookie
	}

	payload := parts[0]
	signature := parts[1]

	// Verify HMAC signature
	expected := computeHMAC(payload, secret)
	if !hmac.Equal([]byte(signature), []byte(expected)) {
		return nil, errInvalidSignature
	}

	// Decode payload
	data, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, err
	}

	var session SessionData
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, err
	}

	return &session, nil
}

// computeHMAC computes an HMAC-SHA256 of the message with the given key.
func computeHMAC(message string, key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// UserEmailFromContext returns the authenticated user's email from a standard context.
func UserEmailFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxKeyUserEmail).(string)
	return v
}

// UserNameFromContext returns the authenticated user's display name from a standard context.
func UserNameFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxKeyUserName).(string)
	return v
}

// Sentinel errors for session cookie validation.
var (
	errInvalidCookie    = &cookieError{"invalid cookie format"}
	errInvalidSignature = &cookieError{"invalid cookie signature"}
)

type cookieError struct {
	msg string
}

func (e *cookieError) Error() string {
	return e.msg
}
