package handler

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/zitadel/oidc/v3/pkg/client/rp"
	httphelper "github.com/zitadel/oidc/v3/pkg/http"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"glassier/internal/config"
	"glassier/internal/middleware"
	"go.uber.org/zap"
)

const (
	stateCookieName    = "glassier_oidc_state"
	returnToCookieName = "glassier_return_to"
	maxReturnToLen     = 2048
)

// AuthHandler handles OIDC authentication routes.
type AuthHandler struct {
	provider       rp.RelyingParty
	logger         *zap.Logger
	cookieSecret   []byte
	secureCookie   bool
	internalIssuer string
	externalIssuer string

	requireEmailVerified bool
}

// NewOIDCRelyingParty creates and returns an OIDC relying party (RP) instance
// configured from the application config. This is intended to be created once
// and injected via fx.
func NewOIDCRelyingParty(cfg *config.Config) (rp.RelyingParty, error) {
	if cfg.OIDC.Issuer == "" || cfg.OIDC.ClientID == "" {
		return nil, fmt.Errorf("OIDC configuration incomplete: OIDC_ISSUER and OIDC_CLIENT_ID are required")
	}

	cookieKey := generateCookieKey()
	cookieHandler := httphelper.NewCookieHandler(cookieKey, cookieKey)

	scopes := []string{oidc.ScopeOpenID, "profile", "email"}

	options := []rp.Option{
		rp.WithCookieHandler(cookieHandler),
		rp.WithVerifierOpts(rp.WithIssuedAtOffset(5)),
	}

	// Use PKCE if no client secret is configured (public client)
	if cfg.OIDC.ClientSecret == "" {
		options = append(options, rp.WithPKCE(cookieHandler))
	}

	provider, err := rp.NewRelyingPartyOIDC(
		context.Background(),
		cfg.OIDC.Issuer,
		cfg.OIDC.ClientID,
		cfg.OIDC.ClientSecret,
		cfg.OIDC.RedirectURL,
		scopes,
		options...,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create OIDC relying party: %w", err)
	}

	return provider, nil
}

// NewAuthHandler creates a new AuthHandler.
func NewAuthHandler(provider rp.RelyingParty, logger *zap.Logger, cfg *config.Config) *AuthHandler {
	cookieSecret := []byte(cfg.SessionSecret)
	if len(cookieSecret) == 0 {
		logger.Warn("SESSION_SECRET not set, using a random key: sessions will not survive restarts or work across replicas")
		cookieSecret = generateCookieKey()
	}

	// Determine if cookies should be secure (HTTPS-only).
	// Use secure cookies when the redirect URL starts with https.
	secureCookie := strings.HasPrefix(cfg.OIDC.RedirectURL, "https://")

	// External issuer defaults to internal issuer if not set
	externalIssuer := cfg.OIDC.ExternalIssuer
	if externalIssuer == "" {
		externalIssuer = cfg.OIDC.Issuer
	}

	if !cfg.OIDC.RequireEmailVerified {
		logger.Warn("OIDC_REQUIRE_EMAIL_VERIFIED is disabled: logins are accepted without the email_verified claim")
	}

	return &AuthHandler{
		provider:       provider,
		logger:         logger,
		cookieSecret:   cookieSecret,
		secureCookie:   secureCookie,
		internalIssuer: cfg.OIDC.Issuer,
		externalIssuer: externalIssuer,

		requireEmailVerified: cfg.OIDC.RequireEmailVerified,
	}
}

// CookieSecret returns the cookie signing secret so it can be shared
// with the auth middleware.
func (h *AuthHandler) CookieSecret() []byte {
	return h.cookieSecret
}

// RegisterAuthRoutes registers the OIDC authentication routes on the Gin engine.
func RegisterAuthRoutes(engine *gin.Engine, handler *AuthHandler) {
	engine.GET("/auth/login", handler.Login)
	engine.GET("/auth/callback", handler.Callback)
	engine.POST("/auth/logout", handler.Logout)
}

// Login redirects the user to the OIDC provider's authorization endpoint.
func (h *AuthHandler) Login(c *gin.Context) {
	state := generateState()
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(stateCookieName, state, 600, "/auth/callback", "", h.secureCookie, true)
	// Browsers silently drop cookies over ~4 KB, and escaping can grow the value.
	if returnTo := middleware.SafeReturnPath(c.Query("return_to")); returnTo != "" && len(returnTo) <= maxReturnToLen {
		c.SetCookie(returnToCookieName, returnTo, 600, "/auth/callback", "", h.secureCookie, true)
	} else {
		c.SetCookie(returnToCookieName, "", -1, "/auth/callback", "", h.secureCookie, true)
	}
	authURL := rp.AuthURL(state, h.provider)

	// Rewrite internal issuer to external issuer for browser access
	if h.internalIssuer != h.externalIssuer {
		authURL = strings.Replace(authURL, h.internalIssuer, h.externalIssuer, 1)
	}

	c.Redirect(http.StatusFound, authURL)
}

// Callback handles the OIDC callback after the user authenticates with the provider.
// It exchanges the authorization code for tokens and sets a session cookie.
func (h *AuthHandler) Callback(c *gin.Context) {
	ctx := c.Request.Context()

	expectedState, _ := c.Cookie(stateCookieName)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(stateCookieName, "", -1, "/auth/callback", "", h.secureCookie, true)
	if expectedState == "" || subtle.ConstantTimeCompare([]byte(expectedState), []byte(c.Query("state"))) != 1 {
		h.logger.Warn("OIDC state mismatch in callback")
		c.String(http.StatusBadRequest, "invalid state")
		return
	}

	// Exchange the authorization code for tokens
	code := c.Query("code")
	if code == "" {
		h.logger.Error("No authorization code in callback")
		c.String(http.StatusBadRequest, "missing authorization code")
		return
	}

	tokens, err := rp.CodeExchange[*oidc.IDTokenClaims](ctx, code, h.provider)
	if err != nil {
		h.logger.Error("Failed to exchange authorization code",
			zap.Error(err),
		)
		c.String(http.StatusInternalServerError, "authentication failed")
		return
	}

	// Extract user info from the ID token claims.
	// IDTokenClaims embeds UserInfoProfile and UserInfoEmail which provide
	// direct field access to Name, Email, PreferredUsername, and Subject.
	claims := tokens.IDTokenClaims

	email := claims.Email
	name := claims.Name

	// Fall back to the subject if no name claim is present
	if name == "" {
		name = claims.PreferredUsername
	}
	if name == "" {
		name = claims.Subject
	}

	// Email is the identity key for policy and group lookups. Some IdPs never
	// send email_verified, so enforcing it is opt-in.
	if email == "" || (h.requireEmailVerified && !bool(claims.EmailVerified)) {
		h.logger.Warn("Rejected login without a verified email claim",
			zap.String("subject", claims.Subject),
			zap.String("email", email),
		)
		c.String(http.StatusForbidden, "authentication failed: verified email required")
		return
	}

	h.logger.Info("User authenticated via OIDC",
		zap.String("email", email),
		zap.String("name", name),
	)

	// Set session cookie
	middleware.SetSessionCookie(c, email, name, h.cookieSecret, h.secureCookie)

	c.Redirect(http.StatusFound, h.postLoginTarget(c))
}

// postLoginTarget returns the page the user asked for before logging in, or
// the dashboard when there is none, and clears the remembered page.
func (h *AuthHandler) postLoginTarget(c *gin.Context) string {
	remembered, _ := c.Cookie(returnToCookieName)
	c.SetCookie(returnToCookieName, "", -1, "/auth/callback", "", h.secureCookie, true)
	if p := middleware.SafeReturnPath(remembered); p != "" {
		return p
	}
	return "/"
}

// Logout clears the session cookie and redirects to the home page.
func (h *AuthHandler) Logout(c *gin.Context) {
	middleware.ClearSessionCookie(c)
	c.Redirect(http.StatusFound, "/auth/login")
}

// generateState creates a random state string for OIDC auth requests.
func generateState() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// generateCookieKey creates a random 32-byte key for cookie encryption/signing.
func generateCookieKey() []byte {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	return key
}
