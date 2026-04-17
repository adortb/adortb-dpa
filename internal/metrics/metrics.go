package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	PixelEventsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "dpa",
		Name:      "pixel_events_total",
		Help:      "Pixel 事件总数",
	}, []string{"event_type"})

	FeedSyncDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "dpa",
		Name:      "feed_sync_duration_seconds",
		Help:      "Feed 同步耗时",
		Buckets:   prometheus.DefBuckets,
	}, []string{"feed_id"})

	FeedProductsTotal = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: "dpa",
		Name:      "feed_products_total",
		Help:      "Feed 商品总数",
	}, []string{"feed_id"})

	MatchRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "dpa",
		Name:      "match_requests_total",
		Help:      "DPA 匹配请求总数",
	}, []string{"status"})

	MatchDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Namespace: "dpa",
		Name:      "match_duration_ms",
		Help:      "DPA 匹配耗时(ms)",
		Buckets:   []float64{1, 2, 5, 10, 20, 50, 100},
	})

	RenderDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "dpa",
		Name:      "render_duration_ms",
		Help:      "广告渲染耗时(ms)",
		Buckets:   []float64{1, 2, 5, 10, 20, 50},
	}, []string{"ad_type"})

	HTTPRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "dpa",
		Name:      "http_requests_total",
		Help:      "HTTP 请求总数",
	}, []string{"method", "path", "status"})
)
