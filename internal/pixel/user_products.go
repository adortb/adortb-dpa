package pixel

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// UserProductSummary 用户×商品的互动摘要
type UserProductSummary struct {
	ProductID string    `json:"product_id"`
	EventType EventType `json:"event_type"`
	LastEvent time.Time `json:"last_event"`
	EventCount int      `json:"event_count"`
}

// UserProductStore 查询用户×商品行为数据
type UserProductStore struct {
	db *sql.DB
}

// NewUserProductStore 创建 UserProductStore
func NewUserProductStore(db *sql.DB) *UserProductStore {
	return &UserProductStore{db: db}
}

// GetRecentProducts 查询用户最近 lookbackDays 天内浏览的商品（排除已购买）
func (s *UserProductStore) GetRecentProducts(ctx context.Context, userID string, lookbackDays int, limit int) ([]string, error) {
	if lookbackDays <= 0 {
		lookbackDays = 30
	}
	if limit <= 0 {
		limit = 5
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT product_id
		FROM user_product_events
		WHERE user_id = $1
		  AND event_time > NOW() - $2::interval
		  AND event_type IN ('view', 'add_to_cart')
		  AND product_id NOT IN (
		      SELECT product_id FROM user_product_events
		      WHERE user_id = $1 AND event_type = 'purchase'
		  )
		GROUP BY product_id
		ORDER BY MAX(event_time) DESC
		LIMIT $3
	`, userID, fmt.Sprintf("%d days", lookbackDays), limit)
	if err != nil {
		return nil, fmt.Errorf("query recent products: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var pid string
		if err := rows.Scan(&pid); err != nil {
			return nil, fmt.Errorf("scan product_id: %w", err)
		}
		ids = append(ids, pid)
	}
	return ids, rows.Err()
}

// GetSummary 返回用户与各商品的互动摘要
func (s *UserProductStore) GetSummary(ctx context.Context, userID string, lookbackDays int) ([]UserProductSummary, error) {
	if lookbackDays <= 0 {
		lookbackDays = 30
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT product_id, event_type, MAX(event_time) AS last_event, COUNT(*) AS cnt
		FROM user_product_events
		WHERE user_id = $1
		  AND event_time > NOW() - $2::interval
		GROUP BY product_id, event_type
		ORDER BY last_event DESC
	`, userID, fmt.Sprintf("%d days", lookbackDays))
	if err != nil {
		return nil, fmt.Errorf("query summary: %w", err)
	}
	defer rows.Close()

	var summaries []UserProductSummary
	for rows.Next() {
		var s UserProductSummary
		if err := rows.Scan(&s.ProductID, &s.EventType, &s.LastEvent, &s.EventCount); err != nil {
			return nil, fmt.Errorf("scan summary: %w", err)
		}
		summaries = append(summaries, s)
	}
	return summaries, rows.Err()
}

// HasPurchased 检查用户是否已购买某商品
func (s *UserProductStore) HasPurchased(ctx context.Context, userID, productID string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM user_product_events
		WHERE user_id = $1 AND product_id = $2 AND event_type = 'purchase'
	`, userID, productID).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check purchase: %w", err)
	}
	return count > 0, nil
}

// DeduplicateEvents 事件去重：同用户同商品同类型 1 秒内的事件视为重复
func (s *UserProductStore) DeduplicateEvents(ctx context.Context, userID, productID string, eventType EventType, within time.Duration) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM user_product_events
		WHERE user_id = $1
		  AND product_id = $2
		  AND event_type = $3
		  AND event_time > NOW() - $4::interval
	`, userID, productID, eventType, fmt.Sprintf("%.0f seconds", within.Seconds())).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("dedup check: %w", err)
	}
	return count > 0, nil
}
