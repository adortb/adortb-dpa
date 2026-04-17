package audience

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"
)

// AudienceType 受众类型
type AudienceType string

const (
	AudienceViewers          AudienceType = "viewers"
	AudienceCartAbandoners   AudienceType = "cart_abandoners"
	AudienceRecentPurchasers AudienceType = "recent_purchasers"
)

// ScoredProduct 商品及其相关性得分
type ScoredProduct struct {
	ProductID string  `json:"product_id"`
	Score     float64 `json:"score"`
	EventType string  `json:"event_type"`
	LastEvent time.Time `json:"last_event"`
}

// RetargetingEngine 基于用户行为构建 retargeting 受众
type RetargetingEngine struct {
	db *sql.DB
}

// NewRetargetingEngine 创建 RetargetingEngine
func NewRetargetingEngine(db *sql.DB) *RetargetingEngine {
	return &RetargetingEngine{db: db}
}

// GetProducts 根据受众类型和回看窗口返回带得分的商品列表
func (e *RetargetingEngine) GetProducts(
	ctx context.Context,
	userID string,
	audienceType AudienceType,
	window LookbackWindow,
	limit int,
) ([]ScoredProduct, error) {
	if limit <= 0 {
		limit = 5
	}

	switch audienceType {
	case AudienceViewers:
		return e.getViewerProducts(ctx, userID, window, limit)
	case AudienceCartAbandoners:
		return e.getCartAbandonerProducts(ctx, userID, window, limit)
	case AudienceRecentPurchasers:
		return e.getPurchaserProducts(ctx, userID, window, limit)
	default:
		return nil, fmt.Errorf("unknown audience type: %s", audienceType)
	}
}

// getViewerProducts 浏览者：浏览过但未购买的商品
func (e *RetargetingEngine) getViewerProducts(
	ctx context.Context, userID string, window LookbackWindow, limit int,
) ([]ScoredProduct, error) {
	rows, err := e.db.QueryContext(ctx, `
		SELECT product_id, MAX(event_time) AS last_event
		FROM user_product_events
		WHERE user_id = $1
		  AND event_time > $2
		  AND event_type = 'view'
		  AND product_id NOT IN (
		      SELECT product_id FROM user_product_events
		      WHERE user_id = $1 AND event_type = 'purchase'
		  )
		GROUP BY product_id
		ORDER BY last_event DESC
		LIMIT $3
	`, userID, window.Since(), limit)
	if err != nil {
		return nil, fmt.Errorf("viewer products: %w", err)
	}
	defer rows.Close()
	return scanScoredProducts(rows, window, "view")
}

// getCartAbandonerProducts 加购未购买的商品（权重更高）
func (e *RetargetingEngine) getCartAbandonerProducts(
	ctx context.Context, userID string, window LookbackWindow, limit int,
) ([]ScoredProduct, error) {
	rows, err := e.db.QueryContext(ctx, `
		SELECT product_id, MAX(event_time) AS last_event
		FROM user_product_events
		WHERE user_id = $1
		  AND event_time > $2
		  AND event_type = 'add_to_cart'
		  AND product_id NOT IN (
		      SELECT product_id FROM user_product_events
		      WHERE user_id = $1 AND event_type = 'purchase'
		  )
		GROUP BY product_id
		ORDER BY last_event DESC
		LIMIT $3
	`, userID, window.Since(), limit)
	if err != nil {
		return nil, fmt.Errorf("cart abandoner products: %w", err)
	}
	defer rows.Close()
	products, err := scanScoredProducts(rows, window, "add_to_cart")
	if err != nil {
		return nil, err
	}
	// 加购权重×1.5
	for i := range products {
		products[i].Score *= 1.5
	}
	return products, nil
}

// getPurchaserProducts 最近购买的商品（推荐关联商品场景）
func (e *RetargetingEngine) getPurchaserProducts(
	ctx context.Context, userID string, window LookbackWindow, limit int,
) ([]ScoredProduct, error) {
	rows, err := e.db.QueryContext(ctx, `
		SELECT product_id, MAX(event_time) AS last_event
		FROM user_product_events
		WHERE user_id = $1
		  AND event_time > $2
		  AND event_type = 'purchase'
		GROUP BY product_id
		ORDER BY last_event DESC
		LIMIT $3
	`, userID, window.Since(), limit)
	if err != nil {
		return nil, fmt.Errorf("purchaser products: %w", err)
	}
	defer rows.Close()
	return scanScoredProducts(rows, window, "purchase")
}

// MergeAndRank 合并多类受众结果并按分数排序
func MergeAndRank(products []ScoredProduct, limit int) []ScoredProduct {
	// 去重，保留最高分
	best := make(map[string]ScoredProduct, len(products))
	for _, p := range products {
		if existing, ok := best[p.ProductID]; !ok || p.Score > existing.Score {
			best[p.ProductID] = p
		}
	}

	merged := make([]ScoredProduct, 0, len(best))
	for _, p := range best {
		merged = append(merged, p)
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].Score > merged[j].Score
	})

	if limit > 0 && len(merged) > limit {
		return merged[:limit]
	}
	return merged
}

func scanScoredProducts(rows *sql.Rows, window LookbackWindow, eventType string) ([]ScoredProduct, error) {
	now := time.Now().UTC()
	var products []ScoredProduct
	for rows.Next() {
		var pid string
		var lastEvent time.Time
		if err := rows.Scan(&pid, &lastEvent); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		age := now.Sub(lastEvent)
		score := window.WeightForAge(age)
		products = append(products, ScoredProduct{
			ProductID: pid,
			Score:     score,
			EventType: eventType,
			LastEvent: lastEvent,
		})
	}
	return products, rows.Err()
}
