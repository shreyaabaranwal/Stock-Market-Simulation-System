package orders

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/market"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

const (
	defaultPage = 50
	maximumPage = 100
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) Register(routes gin.IRoutes) {
	routes.POST("/orders", h.Place)
	routes.POST("/orders/estimate", h.Estimate)
	routes.GET("/orders", h.List)
	routes.GET("/orders/:id", h.Show)
	routes.GET("/trades", h.Trades)
}

type orderResponse struct {
	ID                uuid.UUID       `json:"id"`
	ClientOrderID     string          `json:"client_order_id"`
	Symbol            string          `json:"symbol"`
	Side              matching.Side   `json:"side"`
	Type              Type            `json:"type"`
	TimeInForce       TimeInForce     `json:"time_in_force"`
	Quantity          int64           `json:"quantity"`
	FilledQuantity    int64           `json:"filled_quantity"`
	RemainingQuantity int64           `json:"remaining_quantity"`
	LimitPrice        *string         `json:"limit_price"`
	AveragePrice      *string         `json:"average_price"`
	Fees              string          `json:"fees"`
	ReservedCash      string          `json:"reserved_cash"`
	Status            Status          `json:"status"`
	Reason            *string         `json:"reason"`
	ReasonCode        *string         `json:"reason_code"`
	WaitingFor        *string         `json:"waiting_for"`
	ExpiresAt         *time.Time      `json:"expires_at"`
	SimulatedAt       time.Time       `json:"simulated_at"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
	Trades            []tradeResponse `json:"trades,omitempty"`
}

type tradeResponse struct {
	ID          int64         `json:"id"`
	OrderID     uuid.UUID     `json:"order_id"`
	Sequence    int           `json:"execution_sequence"`
	Symbol      string        `json:"symbol"`
	Side        matching.Side `json:"side"`
	Quantity    int64         `json:"quantity"`
	Price       string        `json:"price"`
	Gross       string        `json:"gross"`
	Fee         string        `json:"fee"`
	RealisedPnL string        `json:"realised_pnl"`
	SimulatedAt time.Time     `json:"simulated_at"`
}

func newOrderResponse(v View) orderResponse {
	response := orderResponse{
		ID: v.ID, ClientOrderID: v.ClientOrderID, Symbol: v.Symbol, Side: v.Side, Type: v.Type,
		TimeInForce: v.TimeInForce, Quantity: v.Quantity, FilledQuantity: v.FilledQuantity,
		RemainingQuantity: v.Remaining(), LimitPrice: optional(v.LimitPrice), AveragePrice: optional(v.AveragePrice),
		Fees: httpx.Money(v.Fees), ReservedCash: httpx.Money(v.ReservedCash), Status: v.Status,
		Reason: v.Reason, ReasonCode: v.ReasonCode, SimulatedAt: v.SimulatedAt.In(simulation.IST),
		CreatedAt: v.CreatedAt.UTC(), UpdatedAt: v.UpdatedAt.UTC(),
	}
	if v.ExpiresAt != nil {
		expiry := v.ExpiresAt.In(simulation.IST)
		response.ExpiresAt = &expiry
	}
	if waiting := v.WaitingFor(); waiting != "" {
		response.WaitingFor = &waiting
	}
	return response
}

func newTradeResponse(t Trade) tradeResponse {
	return tradeResponse{
		ID: t.ID, OrderID: t.OrderID, Sequence: t.Sequence, Symbol: t.Symbol, Side: t.Side, Quantity: t.Quantity,
		Price: httpx.Money(t.Price), Gross: httpx.Money(t.Gross), Fee: httpx.Money(t.Fee),
		RealisedPnL: httpx.Money(t.Realised), SimulatedAt: t.SimulatedAt.In(simulation.IST),
	}
}

func optional(amount *decimal.Decimal) *string {
	if amount == nil {
		return nil
	}
	text := httpx.Money(*amount)
	return &text
}

func (h *Handler) Place(c *gin.Context) {
	var request Request
	if !httpx.ReadJSON(c, &request) {
		return
	}
	order, created, err := h.service.Place(c.Request.Context(), httpx.UserID(c), request)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	if order.Status == Rejected {
		httpx.WriteError(c, apperr.OrderRejected(*order.ReasonCode, *order.Reason, order.ID.String()))
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	h.writeOrder(c, status, order.ID)
}

func (h *Handler) Show(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.WriteError(c, apperr.OrderNotFound())
		return
	}
	h.writeOrder(c, http.StatusOK, id)
}

func (h *Handler) writeOrder(c *gin.Context, status int, id uuid.UUID) {
	view, trades, err := h.service.Find(c.Request.Context(), httpx.UserID(c), id)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	response := newOrderResponse(view)
	response.Trades = httpx.Convert(trades, newTradeResponse)
	httpx.WriteData(c, status, response)
}

func (h *Handler) List(c *gin.Context) {
	query := httpx.NewQuery(c)
	group := query.Choice("status", "all", "open", "completed", "stopped", "rejected")
	symbol := query.Text("symbol")
	page := query.Page(defaultPage, maximumPage)
	if !query.Valid() {
		return
	}
	views, total, err := h.service.List(c.Request.Context(), httpx.UserID(c), group, filterSymbol(symbol), page)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	httpx.WriteList(c, httpx.Convert(views, newOrderResponse), page.Meta(total))
}

func (h *Handler) Trades(c *gin.Context) {
	query := httpx.NewQuery(c)
	symbol := query.Text("symbol")
	page := query.Page(defaultPage, maximumPage)
	if !query.Valid() {
		return
	}
	trades, total, err := h.service.Trades(c.Request.Context(), httpx.UserID(c), filterSymbol(symbol), page)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	httpx.WriteList(c, httpx.Convert(trades, newTradeResponse), page.Meta(total))
}

func filterSymbol(text string) string {
	if symbol := market.NormaliseSymbol(text); symbol != "" {
		return symbol
	}
	return text
}

type estimateResponse struct {
	Price           string  `json:"price"`
	Gross           string  `json:"gross"`
	Fee             string  `json:"fee"`
	Total           string  `json:"total"`
	Reserved        string  `json:"reserved"`
	AvailableCash   string  `json:"available_cash"`
	AvailableShares int64   `json:"available_shares"`
	ProblemCode     *string `json:"problem_code"`
	Problem         *string `json:"problem"`
}

func (h *Handler) Estimate(c *gin.Context) {
	var request Request
	if !httpx.ReadJSON(c, &request) {
		return
	}
	estimate, err := h.service.Estimate(c.Request.Context(), httpx.UserID(c), request)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	total := estimate.Gross.Add(estimate.Fee)
	if request.Side == matching.Sell {
		total = estimate.Gross.Sub(estimate.Fee)
	}
	response := estimateResponse{
		Price: httpx.Money(estimate.Price), Gross: httpx.Money(estimate.Gross), Fee: httpx.Money(estimate.Fee),
		Total: httpx.Money(total), Reserved: httpx.Money(estimate.Reservation),
		AvailableCash: httpx.Money(estimate.AvailableCash), AvailableShares: estimate.AvailableShares,
	}
	if estimate.ProblemCode != "" {
		response.ProblemCode, response.Problem = &estimate.ProblemCode, &estimate.Problem
	}
	httpx.WriteData(c, http.StatusOK, response)
}
