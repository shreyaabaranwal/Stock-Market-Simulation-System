package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
)

const userIDKey = "user_id"

func SetUserID(c *gin.Context, id uuid.UUID) {
	c.Set(userIDKey, id)
}

func UserID(c *gin.Context) uuid.UUID {
	id, _ := c.MustGet(userIDKey).(uuid.UUID)
	return id
}

func ReadJSON(c *gin.Context, target any) bool {
	if mediaType, _, err := mime.ParseMediaType(c.ContentType()); err != nil || mediaType != "application/json" {
		WriteError(c, apperr.UnsupportedMediaType())
		return false
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if err == nil {
		if _, trailing := decoder.Token(); !errors.Is(trailing, io.EOF) {
			err = errors.New("unexpected content after the JSON value")
		}
	}
	if err == nil {
		return true
	}
	WriteError(c, describeJSONError(err))
	return false
}

func describeJSONError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return apperr.BodyTooLarge()
	}
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) && wrongType.Field != "" {
		return apperr.InvalidJSON(map[string]string{wrongType.Field: "This value has the wrong type."})
	}
	if name, found := strings.CutPrefix(err.Error(), "json: unknown field "); found {
		return apperr.InvalidJSON(map[string]string{strings.Trim(name, `"`): "This field is not recognised."})
	}
	return apperr.InvalidJSON(nil)
}
