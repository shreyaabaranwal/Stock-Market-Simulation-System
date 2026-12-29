package market

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

const (
	defaultRanking = 5
	maximumRanking = 50
	defaultPage    = 50
	maximumPage    = 100
	defaultCandles = 300
	maximumCandles = 1000
	defaultTape    = 30
)

type Handler struct {
	reader *Reader
}

func NewHandler(reader *Reader) *Handler {
	return &Handler{reader: reader}
}

type meta struct {
	Simulated bool `json:"simulated"`
	*httpx.PageMeta
	Sectors []string `json:"sectors,omitempty"`
}

func write(c *gin.Context, data any, err error) {
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	httpx.WriteList(c, data, meta{Simulated: true})
}

type quoteResponse struct {
	Symbol        string `json:"symbol"`
	Name          string `json:"name"`
	Sector        string `json:"sector"`
	Price         string `json:"price"`
	PreviousClose string `json:"previous_close"`
	Change        string `json:"change"`
	ChangePercent string `json:"change_percent"`
	Open          string `json:"open"`
	High          string `json:"high"`
	Low           string `json:"low"`
	Volume        int64  `json:"volume"`
	MarketCap     string `json:"market_cap"`
}

func money(value decimal.Decimal) string {
	return value.StringFixed(moneyPlaces)
}

func newQuoteResponse(q Quoted) quoteResponse {
	return quoteResponse{
		Symbol: q.Symbol, Name: q.Name, Sector: q.Sector,
		Price: money(q.Price), PreviousClose: money(q.PreviousClose),
		Change: money(q.Change()), ChangePercent: money(q.ChangePercent()),
		Open: money(q.Open), High: money(q.High), Low: money(q.Low),
		Volume: q.Volume, MarketCap: money(q.MarketCap()),
	}
}

func convert[From, To any](items []From, change func(From) To) []To {
	converted := make([]To, len(items))
	for i, item := range items {
		converted[i] = change(item)
	}
	return converted
}

type statusResponse struct {
	SimulatedAt time.Time         `json:"simulated_at"`
	Phase       simulation.Phase  `json:"phase"`
	Regime      simulation.Regime `json:"regime"`
	Live        bool              `json:"live"`
}

type indexResponse struct {
	Name          string `json:"name"`
	Value         string `json:"value"`
	Change        string `json:"change"`
	ChangePercent string `json:"change_percent"`
}

func (h *Handler) Overview(c *gin.Context) {
	ctx := c.Request.Context()
	status, err := h.reader.Status(ctx)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	indices, err := h.reader.Indices(ctx)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	breadth, err := h.reader.Breadth(ctx)
	write(c, gin.H{
		"status": statusResponse{
			SimulatedAt: status.At.In(simulation.IST), Phase: status.Phase, Regime: status.Regime, Live: status.Live,
		},
		"indices": convert(indices, func(i Index) indexResponse {
			return indexResponse{
				Name: i.Name, Value: money(i.Value), Change: money(i.Change()), ChangePercent: money(i.ChangePercent()),
			}
		}),
		"breadth": gin.H{"advancing": breadth.Advancing, "declining": breadth.Declining, "unchanged": breadth.Unchanged},
	}, err)
}

func (h *Handler) Ranking(ranking Ranking) gin.HandlerFunc {
	return func(c *gin.Context) {
		query := httpx.NewQuery(c)
		limit := query.Number("limit", defaultRanking, 1, maximumRanking)
		if !query.Valid() {
			return
		}
		stocks, err := h.reader.Ranked(c.Request.Context(), ranking, limit)
		write(c, convert(stocks, newQuoteResponse), err)
	}
}

func (h *Handler) Stocks(c *gin.Context) {
	query := httpx.NewQuery(c)
	search := Search{
		Text:       query.Text("search"),
		Sector:     query.Text("sector"),
		Sort:       query.Choice("sort", "symbol", "name", "sector", "price", "change", "volume", "market_cap"),
		Descending: query.Choice("order", "asc", "desc") == "desc",
		Page:       query.Page(defaultPage, maximumPage),
	}
	if !query.Valid() {
		return
	}
	stocks, total, err := h.reader.Search(c.Request.Context(), search)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	sectors, err := h.reader.Sectors(c.Request.Context())
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	page := search.Page.Meta(total)
	httpx.WriteList(c, convert(stocks, newQuoteResponse), meta{Simulated: true, PageMeta: &page, Sectors: sectors})
}

type fundamentalsResponse struct {
	PriceToEarnings  *string `json:"price_to_earnings"`
	PriceToBook      string  `json:"price_to_book"`
	EarningsPerShare string  `json:"earnings_per_share"`
	BookValue        string  `json:"book_value_per_share"`
	DividendYield    string  `json:"dividend_yield"`
	DebtToEquity     string  `json:"debt_to_equity"`
	Beta             string  `json:"beta"`
	AverageVolume    int64   `json:"average_daily_volume"`
	YearHigh         string  `json:"year_high"`
	YearLow          string  `json:"year_low"`
}

type detailResponse struct {
	quoteResponse
	Description  string               `json:"description"`
	TickSize     string               `json:"tick_size"`
	Fundamentals fundamentalsResponse `json:"fundamentals"`
	Related      []quoteResponse      `json:"related"`
}

func symbolOf(c *gin.Context) string {
	return NormaliseSymbol(c.Param("symbol"))
}

func (h *Handler) Stock(c *gin.Context) {
	detail, err := h.reader.Detail(c.Request.Context(), symbolOf(c))
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	var earningsRatio *string
	if ratio := detail.PriceToEarnings(); ratio != nil {
		text := money(*ratio)
		earningsRatio = &text
	}
	write(c, detailResponse{
		quoteResponse: newQuoteResponse(detail.Quoted),
		Description:   detail.Description,
		TickSize:      money(detail.TickSize),
		Fundamentals: fundamentalsResponse{
			PriceToEarnings: earningsRatio, PriceToBook: money(detail.PriceToBook()),
			EarningsPerShare: money(detail.EarningsPerShare), BookValue: money(detail.BookValue),
			DividendYield: money(detail.DividendYield()), DebtToEquity: money(detail.DebtToEquity),
			Beta: money(detail.Beta), AverageVolume: detail.AverageVolume,
			YearHigh: money(detail.YearHigh), YearLow: money(detail.YearLow),
		},
		Related: convert(detail.Related, newQuoteResponse),
	}, nil)
}

type candleResponse struct {
	Time   time.Time `json:"time"`
	Open   string    `json:"open"`
	High   string    `json:"high"`
	Low    string    `json:"low"`
	Close  string    `json:"close"`
	Volume int64     `json:"volume"`
}

func newCandleResponse(candle simulation.Candle) candleResponse {
	return candleResponse{
		Time: candle.Start.In(simulation.IST), Open: money(candle.Open), High: money(candle.High),
		Low: money(candle.Low), Close: money(candle.Close), Volume: candle.Volume,
	}
}

func (h *Handler) History(c *gin.Context) {
	query := httpx.NewQuery(c)
	timeframe := simulation.Timeframe(query.Choice("timeframe", "1d", "1m", "5m", "15m", "1h", "1w", "1M"))
	limit := query.Number("limit", defaultCandles, 1, maximumCandles)
	if !query.Valid() {
		return
	}
	candles, err := h.reader.History(c.Request.Context(), symbolOf(c), timeframe, limit)
	write(c, convert(candles, newCandleResponse), err)
}

type levelResponse struct {
	Price    string `json:"price"`
	Quantity int64  `json:"quantity"`
}

func newLevelResponse(level matching.Level) levelResponse {
	return levelResponse{Price: money(level.Price), Quantity: level.Quantity}
}

func (h *Handler) OrderBook(c *gin.Context) {
	book, err := h.reader.Book(c.Request.Context(), symbolOf(c))
	write(c, gin.H{
		"price": money(book.Price),
		"bids":  convert(book.Depth.Bids, newLevelResponse),
		"asks":  convert(book.Depth.Asks, newLevelResponse),
	}, err)
}

type printResponse struct {
	SimulatedAt time.Time `json:"simulated_at"`
	Side        string    `json:"side"`
	Price       string    `json:"price"`
	Quantity    int64     `json:"quantity"`
}

func (h *Handler) Tape(c *gin.Context) {
	query := httpx.NewQuery(c)
	limit := query.Number("limit", defaultTape, 1, maximumPage)
	if !query.Valid() {
		return
	}
	prints, err := h.reader.Tape(c.Request.Context(), symbolOf(c), limit)
	write(c, convert(prints, func(p Print) printResponse {
		return printResponse{SimulatedAt: p.At.In(simulation.IST), Side: p.Side, Price: money(p.Price), Quantity: p.Quantity}
	}), err)
}

type newsResponse struct {
	ID            int64     `json:"id"`
	Symbol        *string   `json:"symbol"`
	Headline      string    `json:"headline"`
	ImpactPercent string    `json:"impact_percent"`
	Minutes       int       `json:"duration_minutes"`
	SimulatedAt   time.Time `json:"simulated_at"`
}

func (h *Handler) News(c *gin.Context) {
	query := httpx.NewQuery(c)
	symbol := strings.ToUpper(query.Text("symbol"))
	page := query.Page(20, maximumPage)
	if !query.Valid() {
		return
	}
	news, total, err := h.reader.News(c.Request.Context(), symbol, page)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	pageMeta := page.Meta(total)
	httpx.WriteList(c, convert(news, func(n News) newsResponse {
		return newsResponse{
			ID: n.ID, Symbol: n.Symbol, Headline: n.Headline, ImpactPercent: money(n.Impact.Mul(hundred)),
			Minutes: n.Minutes, SimulatedAt: n.At.In(simulation.IST),
		}
	}), meta{Simulated: true, PageMeta: &pageMeta})
}

func (h *Handler) Register(routes gin.IRoutes) {
	routes.GET("/market/overview", h.Overview)
	routes.GET("/market/gainers", h.Ranking(Gainers))
	routes.GET("/market/losers", h.Ranking(Losers))
	routes.GET("/market/active", h.Ranking(MostActive))
	routes.GET("/market/events", h.News)
	routes.GET("/stocks", h.Stocks)
	routes.GET("/stocks/:symbol", h.Stock)
	routes.GET("/stocks/:symbol/history", h.History)
	routes.GET("/stocks/:symbol/orderbook", h.OrderBook)
	routes.GET("/stocks/:symbol/trades", h.Tape)
}
