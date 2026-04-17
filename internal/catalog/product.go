package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Product 代表商品信息
type Product struct {
	ID           int64             `json:"id"`
	FeedID       int64             `json:"feed_id"`
	ProductID    string            `json:"product_id"`
	Title        string            `json:"title"`
	Description  string            `json:"description"`
	ImageURL     string            `json:"image_url"`
	Link         string            `json:"link"`
	Price        float64           `json:"price"`
	SalePrice    float64           `json:"sale_price"`
	Currency     string            `json:"currency"`
	Brand        string            `json:"brand"`
	Category     string            `json:"category"`
	Availability string            `json:"availability"`
	Attributes   map[string]string `json:"attributes,omitempty"`
	Status       string            `json:"status"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

// ProductStore 提供商品数据存取
type ProductStore struct {
	db *sql.DB
}

// NewProductStore 创建 ProductStore
func NewProductStore(db *sql.DB) *ProductStore {
	return &ProductStore{db: db}
}

// UpsertBatch 批量插入或更新商品，利用 ON CONFLICT 实现幂等
func (s *ProductStore) UpsertBatch(ctx context.Context, products []Product) error {
	if len(products) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO products_dpa
			(feed_id, product_id, title, description, image_url, link,
			 price, sale_price, currency, brand, category, availability,
			 attributes, status, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NOW())
		ON CONFLICT (feed_id, product_id) DO UPDATE SET
			title        = EXCLUDED.title,
			description  = EXCLUDED.description,
			image_url    = EXCLUDED.image_url,
			link         = EXCLUDED.link,
			price        = EXCLUDED.price,
			sale_price   = EXCLUDED.sale_price,
			currency     = EXCLUDED.currency,
			brand        = EXCLUDED.brand,
			category     = EXCLUDED.category,
			availability = EXCLUDED.availability,
			attributes   = EXCLUDED.attributes,
			status       = EXCLUDED.status,
			updated_at   = NOW()
	`)
	if err != nil {
		return fmt.Errorf("prepare stmt: %w", err)
	}
	defer stmt.Close()

	for _, p := range products {
		attrsJSON, err := json.Marshal(p.Attributes)
		if err != nil {
			return fmt.Errorf("marshal attributes for %s: %w", p.ProductID, err)
		}
		if _, err := stmt.ExecContext(ctx,
			p.FeedID, p.ProductID, p.Title, p.Description, p.ImageURL, p.Link,
			p.Price, p.SalePrice, p.Currency, p.Brand, p.Category, p.Availability,
			attrsJSON, p.Status,
		); err != nil {
			return fmt.Errorf("upsert product %s: %w", p.ProductID, err)
		}
	}

	return tx.Commit()
}

// GetByIDs 按 product_id 列表查商品（同一 feed）
func (s *ProductStore) GetByIDs(ctx context.Context, feedID int64, productIDs []string) ([]Product, error) {
	if len(productIDs) == 0 {
		return nil, nil
	}

	// 构建 IN 参数
	args := make([]interface{}, 0, len(productIDs)+1)
	args = append(args, feedID)
	placeholders := make([]byte, 0, len(productIDs)*5)
	for i, pid := range productIDs {
		if i > 0 {
			placeholders = append(placeholders, ',')
		}
		placeholders = append(placeholders, []byte(fmt.Sprintf("$%d", i+2))...)
		args = append(args, pid)
	}

	query := fmt.Sprintf(`
		SELECT id, feed_id, product_id, title, description, image_url, link,
		       price, sale_price, currency, brand, category, availability,
		       attributes, status, updated_at
		FROM products_dpa
		WHERE feed_id = $1 AND product_id IN (%s) AND status = 'active'
	`, placeholders)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query products: %w", err)
	}
	defer rows.Close()

	return scanProducts(rows)
}

// GetByFeed 获取 feed 下所有有效商品（分页）
func (s *ProductStore) GetByFeed(ctx context.Context, feedID int64, limit, offset int) ([]Product, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, feed_id, product_id, title, description, image_url, link,
		       price, sale_price, currency, brand, category, availability,
		       attributes, status, updated_at
		FROM products_dpa
		WHERE feed_id = $1 AND status = 'active'
		ORDER BY id
		LIMIT $2 OFFSET $3
	`, feedID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("query feed products: %w", err)
	}
	defer rows.Close()

	return scanProducts(rows)
}

func scanProducts(rows *sql.Rows) ([]Product, error) {
	var products []Product
	for rows.Next() {
		var p Product
		var attrsJSON []byte
		if err := rows.Scan(
			&p.ID, &p.FeedID, &p.ProductID, &p.Title, &p.Description,
			&p.ImageURL, &p.Link, &p.Price, &p.SalePrice, &p.Currency,
			&p.Brand, &p.Category, &p.Availability, &attrsJSON, &p.Status, &p.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan product: %w", err)
		}
		if len(attrsJSON) > 0 {
			if err := json.Unmarshal(attrsJSON, &p.Attributes); err != nil {
				p.Attributes = nil
			}
		}
		products = append(products, p)
	}
	return products, rows.Err()
}
