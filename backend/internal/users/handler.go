package users

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
)

type Response struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	CreatedAt   time.Time `json:"created_at"`
}

func NewResponse(user User) Response {
	return Response{ID: user.ID, Email: user.Email, DisplayName: user.DisplayName, CreatedAt: user.CreatedAt.UTC()}
}

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler {
	return &Handler{pool: pool}
}

func (h *Handler) Me(c *gin.Context) {
	user, err := Find(c.Request.Context(), h.pool, httpx.UserID(c))
	respond(c, user, err)
}

func (h *Handler) UpdateMe(c *gin.Context) {
	var input struct {
		DisplayName string `json:"display_name"`
	}
	if !httpx.ReadJSON(c, &input) {
		return
	}
	user, err := Rename(c.Request.Context(), h.pool, httpx.UserID(c), input.DisplayName)
	respond(c, user, err)
}

func respond(c *gin.Context, user User, err error) {
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	httpx.WriteData(c, http.StatusOK, NewResponse(user))
}
