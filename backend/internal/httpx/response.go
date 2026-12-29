package httpx

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
)

const moneyPlaces = 2

type successBody struct {
	Data any `json:"data"`
	Meta any `json:"meta,omitempty"`
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func WriteData(c *gin.Context, status int, data any) {
	c.JSON(status, successBody{Data: data})
}

func WriteList(c *gin.Context, data, meta any) {
	c.JSON(http.StatusOK, successBody{Data: data, Meta: meta})
}

func Money(amount decimal.Decimal) string {
	return amount.StringFixed(moneyPlaces)
}

func Convert[From, To any](items []From, change func(From) To) []To {
	converted := make([]To, len(items))
	for i, item := range items {
		converted[i] = change(item)
	}
	return converted
}

func WriteError(c *gin.Context, err error) {
	var known *apperr.Error
	if !errors.As(err, &known) {
		_ = c.Error(err)
		known = apperr.Internal()
	}
	c.AbortWithStatusJSON(known.Status, errorBody{Error: errorDetail{
		Code: known.Code, Message: known.Message, Fields: known.Fields,
	}})
}
