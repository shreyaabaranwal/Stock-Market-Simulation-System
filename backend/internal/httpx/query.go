package httpx

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
)

const maximumOffset = 1_000_000

type Query struct {
	c        *gin.Context
	problems map[string]string
}

type Page struct {
	Limit  int
	Offset int
}

type PageMeta struct {
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

func NewQuery(c *gin.Context) *Query {
	return &Query{c: c, problems: map[string]string{}}
}

func (q *Query) Text(name string) string {
	value := strings.TrimSpace(q.c.Query(name))
	if len(value) > 100 || strings.ContainsRune(value, 0) {
		q.problems[name] = "This value is not valid."
		return ""
	}
	return value
}

func (q *Query) Choice(name string, allowed ...string) string {
	value := q.c.DefaultQuery(name, allowed[0])
	if !slices.Contains(allowed, value) {
		q.problems[name] = "Use one of: " + strings.Join(allowed, ", ") + "."
	}
	return value
}

func (q *Query) Number(name string, fallback, minimum, maximum int) int {
	text := q.c.Query(name)
	if text == "" {
		return fallback
	}
	value, err := strconv.Atoi(text)
	if err != nil || value < minimum || value > maximum {
		q.problems[name] = fmt.Sprintf("Use a whole number from %d to %d.", minimum, maximum)
		return fallback
	}
	return value
}

func (q *Query) Page(fallback, maximum int) Page {
	return Page{Limit: q.Number("limit", fallback, 1, maximum), Offset: q.Number("offset", 0, 0, maximumOffset)}
}

func (q *Query) Valid() bool {
	if len(q.problems) > 0 {
		WriteError(q.c, apperr.Validation(q.problems))
		return false
	}
	return true
}

func (p Page) Meta(total int) PageMeta {
	return PageMeta{Total: total, Limit: p.Limit, Offset: p.Offset}
}
