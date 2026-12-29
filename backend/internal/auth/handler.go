package auth

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/users"
)

const (
	refreshCookie     = "marketlab_refresh"
	refreshCookiePath = "/api/v1/auth"
)

type Handler struct {
	service       *Service
	secureCookies bool
	now           func() time.Time
}

func NewHandler(service *Service, secureCookies bool, now func() time.Time) *Handler {
	return &Handler{service: service, secureCookies: secureCookies, now: now}
}

type sessionResponse struct {
	AccessToken string         `json:"access_token"`
	ExpiresAt   time.Time      `json:"expires_at"`
	User        users.Response `json:"user"`
}

func (h *Handler) Register(c *gin.Context) {
	var input struct {
		Email       string `json:"email"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	if !httpx.ReadJSON(c, &input) {
		return
	}
	session, err := h.service.Register(c.Request.Context(), input.Email, input.Password, input.DisplayName)
	h.respond(c, http.StatusCreated, session, err)
}

func (h *Handler) Login(c *gin.Context) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.ReadJSON(c, &input) {
		return
	}
	session, err := h.service.Login(c.Request.Context(), input.Email, input.Password)
	h.respond(c, http.StatusOK, session, err)
}

func (h *Handler) Refresh(c *gin.Context) {
	token, err := c.Cookie(refreshCookie)
	if err != nil || token == "" {
		httpx.WriteError(c, apperr.SessionExpired())
		return
	}
	session, err := h.service.Refresh(c.Request.Context(), token)
	h.respond(c, http.StatusOK, session, err)
}

func (h *Handler) Logout(c *gin.Context) {
	if token, err := c.Cookie(refreshCookie); err == nil && token != "" {
		if err := h.service.Logout(c.Request.Context(), token); err != nil {
			httpx.WriteError(c, err)
			return
		}
	}
	h.setCookie(c, "", -1)
	c.Status(http.StatusNoContent)
}

func (h *Handler) respond(c *gin.Context, status int, session Session, err error) {
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	h.setCookie(c, session.RefreshToken, int(session.RefreshExpiresAt.Sub(h.now()).Seconds()))
	httpx.WriteData(c, status, sessionResponse{
		AccessToken: session.AccessToken,
		ExpiresAt:   session.AccessExpiresAt.UTC(),
		User:        users.NewResponse(session.User),
	})
}

func (h *Handler) setCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: refreshCookie, Value: value, Path: refreshCookiePath, MaxAge: maxAge,
		HttpOnly: true, Secure: h.secureCookies, SameSite: http.SameSiteStrictMode,
	})
}

func RequireUser(tokens *AccessTokens) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, found := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !found {
			httpx.WriteError(c, apperr.Unauthenticated())
			return
		}
		userID, _, err := tokens.Verify(token)
		if err != nil {
			httpx.WriteError(c, apperr.Unauthenticated())
			return
		}
		httpx.SetUserID(c, userID)
		c.Next()
	}
}

func UserKey(c *gin.Context) string {
	return httpx.UserID(c).String()
}
