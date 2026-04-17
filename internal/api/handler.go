package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/adortb/adortb-dpa/internal/auction"
	"github.com/adortb/adortb-dpa/internal/catalog"
	"github.com/adortb/adortb-dpa/internal/metrics"
	"github.com/adortb/adortb-dpa/internal/pixel"
	tmpl "github.com/adortb/adortb-dpa/internal/template"
)

// Handler 整合所有 HTTP 路由
type Handler struct {
	feeds      *catalog.FeedStore
	updater    *catalog.Updater
	collector  *pixel.Collector
	userProds  *pixel.UserProductStore
	matcher    *auction.DPAMatcher
	templates  *tmpl.TemplateStore
	renderer   *tmpl.Renderer
	campaigns  *auction.CampaignStore
	logger     *slog.Logger
}

// NewHandler 创建 Handler
func NewHandler(
	feeds *catalog.FeedStore,
	updater *catalog.Updater,
	collector *pixel.Collector,
	userProds *pixel.UserProductStore,
	matcher *auction.DPAMatcher,
	templates *tmpl.TemplateStore,
	renderer *tmpl.Renderer,
	campaigns *auction.CampaignStore,
) *Handler {
	return &Handler{
		feeds:     feeds,
		updater:   updater,
		collector: collector,
		userProds: userProds,
		matcher:   matcher,
		templates: templates,
		renderer:  renderer,
		campaigns: campaigns,
		logger:    slog.Default(),
	}
}

// RegisterRoutes 注册所有路由到 mux
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/v1/feeds", h.withMetrics(h.handleFeeds))
	mux.HandleFunc("/v1/feeds/", h.withMetrics(h.handleFeedByID))
	mux.HandleFunc("/v1/pixel/event", h.withCORS(h.withMetrics(h.handlePixelEvent)))
	mux.HandleFunc("/v1/users/", h.withMetrics(h.handleUserProducts))
	mux.HandleFunc("/v1/campaigns/dpa", h.withMetrics(h.handleCreateCampaign))
	mux.HandleFunc("/v1/render", h.withMetrics(h.handleRender))
	mux.HandleFunc("/health", h.handleHealth)
}

// handleFeeds POST /v1/feeds - 创建 feed
func (h *Handler) handleFeeds(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		AdvertiserID     int64             `json:"advertiser_id"`
		Name             string            `json:"name"`
		SourceURL        string            `json:"source_url"`
		Format           catalog.FeedFormat `json:"format"`
		FetchIntervalMin int               `json:"fetch_interval_min"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid body: %v", err))
		return
	}
	if req.AdvertiserID == 0 || req.Name == "" {
		writeError(w, http.StatusBadRequest, "advertiser_id and name required")
		return
	}
	if req.FetchIntervalMin == 0 {
		req.FetchIntervalMin = 60
	}

	feed := &catalog.Feed{
		AdvertiserID:     req.AdvertiserID,
		Name:             req.Name,
		SourceURL:        req.SourceURL,
		Format:           req.Format,
		FetchIntervalMin: req.FetchIntervalMin,
	}
	if err := h.feeds.Create(r.Context(), feed); err != nil {
		h.logger.Error("create feed", "error", err)
		writeError(w, http.StatusInternalServerError, "create feed failed")
		return
	}
	writeJSON(w, http.StatusCreated, feed)
}

// handleFeedByID 路由：/v1/feeds/:id 和 /v1/feeds/:id/sync
func (h *Handler) handleFeedByID(w http.ResponseWriter, r *http.Request) {
	// 路径解析
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/feeds/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "feed id required")
		return
	}

	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid feed id")
		return
	}

	if len(parts) >= 2 && parts[1] == "sync" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		h.handleFeedSync(w, r, id)
		return
	}

	writeError(w, http.StatusNotFound, "not found")
}

func (h *Handler) handleFeedSync(w http.ResponseWriter, r *http.Request, feedID int64) {
	feed, err := h.feeds.Get(r.Context(), feedID)
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("feed %d not found", feedID))
		return
	}

	start := time.Now()
	if err := h.updater.SyncFeed(r.Context(), feed); err != nil {
		h.logger.Error("sync feed", "feed_id", feedID, "error", err)
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("sync failed: %v", err))
		return
	}

	elapsed := time.Since(start).Seconds()
	metrics.FeedSyncDuration.WithLabelValues(strconv.FormatInt(feedID, 10)).Observe(elapsed)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"feed_id": feedID,
		"status":  "synced",
		"elapsed": elapsed,
	})
}

// handlePixelEvent POST /v1/pixel/event
func (h *Handler) handlePixelEvent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var e pixel.Event
	if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid body: %v", err))
		return
	}

	// 事件去重检查（1 秒内）
	isDup, err := h.userProds.DeduplicateEvents(
		r.Context(), e.UserID, e.ProductID, e.EventType, time.Second,
	)
	if err != nil {
		h.logger.Warn("dedup check", "error", err)
	}
	if isDup {
		writeJSON(w, http.StatusOK, map[string]string{"status": "deduplicated"})
		return
	}

	if err := h.collector.Track(e); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	metrics.PixelEventsTotal.WithLabelValues(string(e.EventType)).Inc()
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleUserProducts GET /v1/users/:uid/products
func (h *Handler) handleUserProducts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// /v1/users/{uid}/products
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/users/"), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] != "products" {
		writeError(w, http.StatusBadRequest, "path must be /v1/users/{uid}/products")
		return
	}
	uid := parts[0]

	lookback := 30
	if s := r.URL.Query().Get("lookback_days"); s != "" {
		if v, err := strconv.Atoi(s); err == nil && v > 0 {
			lookback = v
		}
	}

	productIDs, err := h.userProds.GetRecentProducts(r.Context(), uid, lookback, 20)
	if err != nil {
		h.logger.Error("get user products", "uid", uid, "error", err)
		writeError(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"user_id":   uid,
		"products":  productIDs,
		"lookback":  lookback,
	})
}

// handleCreateCampaign POST /v1/campaigns/dpa
func (h *Handler) handleCreateCampaign(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var c auction.Campaign
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid body: %v", err))
		return
	}
	if c.AdvertiserID == 0 || c.FeedID == 0 || c.TemplateID == 0 {
		writeError(w, http.StatusBadRequest, "advertiser_id, feed_id, template_id required")
		return
	}
	if c.LookbackDays == 0 {
		c.LookbackDays = 30
	}
	if c.RecencyWeight == 0 {
		c.RecencyWeight = 1.0
	}

	if err := h.campaigns.Create(r.Context(), &c); err != nil {
		h.logger.Error("create campaign", "error", err)
		writeError(w, http.StatusInternalServerError, "create campaign failed")
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// handleRender POST /v1/render - DPA 动态渲染（供 DSP 调用）
func (h *Handler) handleRender(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req auction.MatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid body: %v", err))
		return
	}
	if req.UserID == "" || req.CampaignID == 0 {
		writeError(w, http.StatusBadRequest, "user_id and campaign_id required")
		return
	}

	start := time.Now()
	result, err := h.matcher.Match(r.Context(), req)
	metrics.MatchDuration.Observe(float64(time.Since(start).Milliseconds()))

	if err != nil {
		metrics.MatchRequestsTotal.WithLabelValues("error").Inc()
		h.logger.Warn("dpa match", "user_id", req.UserID, "campaign_id", req.CampaignID, "error", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	metrics.MatchRequestsTotal.WithLabelValues("ok").Inc()
	writeJSON(w, http.StatusOK, result)
}

// handleHealth GET /health
func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// withCORS 允许跨域（pixel 接口需要）
func (h *Handler) withCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

// withMetrics 记录 HTTP 请求指标
func (h *Handler) withMetrics(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next(rw, r)
		metrics.HTTPRequestsTotal.WithLabelValues(
			r.Method, r.URL.Path, strconv.Itoa(rw.status),
		).Inc()
	}
}

// statusWriter 捕获响应状态码
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (sw *statusWriter) WriteHeader(code int) {
	sw.status = code
	sw.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) //nolint
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
