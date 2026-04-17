package template

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"html/template"
	"sync"
	"time"

	"github.com/adortb/adortb-dpa/internal/catalog"
)

// AdType 广告模板类型
type AdType string

const (
	AdTypeBannerSingle   AdType = "banner_single"
	AdTypeBannerCarousel AdType = "banner_carousel"
	AdTypeNative         AdType = "native"
)

// DPATemplate 广告模板
type DPATemplate struct {
	ID           int64          `json:"id"`
	AdvertiserID int64          `json:"advertiser_id"`
	Name         string         `json:"name"`
	AdType       AdType         `json:"ad_type"`
	HTMLTemplate string         `json:"html_template,omitempty"`
	NativeTemplate map[string]interface{} `json:"native_template,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

// TemplateStore 提供模板元数据存取
type TemplateStore struct {
	db *sql.DB
}

// NewTemplateStore 创建 TemplateStore
func NewTemplateStore(db *sql.DB) *TemplateStore {
	return &TemplateStore{db: db}
}

// Get 按 ID 查询模板
func (s *TemplateStore) Get(ctx context.Context, id int64) (*DPATemplate, error) {
	t := &DPATemplate{}
	err := s.db.QueryRowContext(ctx, `
		SELECT id, advertiser_id, name, ad_type, html_template, native_template, created_at
		FROM dpa_templates WHERE id = $1
	`, id).Scan(&t.ID, &t.AdvertiserID, &t.Name, &t.AdType,
		&t.HTMLTemplate, &t.NativeTemplate, &t.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("get template %d: %w", id, err)
	}
	return t, nil
}

// Create 保存模板
func (s *TemplateStore) Create(ctx context.Context, t *DPATemplate) error {
	return s.db.QueryRowContext(ctx, `
		INSERT INTO dpa_templates (advertiser_id, name, ad_type, html_template, native_template)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at
	`, t.AdvertiserID, t.Name, t.AdType, t.HTMLTemplate, t.NativeTemplate).
		Scan(&t.ID, &t.CreatedAt)
}

// Renderer 将商品数据注入广告模板生成最终 markup
type Renderer struct {
	mu    sync.RWMutex
	cache map[int64]*template.Template // 编译缓存
}

// NewRenderer 创建 Renderer
func NewRenderer() *Renderer {
	return &Renderer{
		cache: make(map[int64]*template.Template),
	}
}

// RenderSingle 渲染单商品广告
func (r *Renderer) RenderSingle(tmpl *DPATemplate, product catalog.Product) (string, error) {
	t, err := r.compile(tmpl)
	if err != nil {
		return "", fmt.Errorf("compile template %d: %w", tmpl.ID, err)
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, productTemplateData(product)); err != nil {
		return "", fmt.Errorf("execute template %d: %w", tmpl.ID, err)
	}
	return buf.String(), nil
}

// RenderCarousel 渲染多商品轮播广告
func (r *Renderer) RenderCarousel(tmpl *DPATemplate, products []catalog.Product) (string, error) {
	if len(products) == 0 {
		return "", fmt.Errorf("no products for carousel")
	}

	t, err := r.compile(tmpl)
	if err != nil {
		return "", fmt.Errorf("compile template %d: %w", tmpl.ID, err)
	}

	var all bytes.Buffer
	for _, p := range products {
		var buf bytes.Buffer
		if err := t.Execute(&buf, productTemplateData(p)); err != nil {
			return "", fmt.Errorf("render product %s: %w", p.ProductID, err)
		}
		all.Write(buf.Bytes())
	}
	return fmt.Sprintf(`<div class="adortb-carousel">%s</div>`, all.String()), nil
}

// Invalidate 清除指定模板的编译缓存（模板更新后调用）
func (r *Renderer) Invalidate(templateID int64) {
	r.mu.Lock()
	delete(r.cache, templateID)
	r.mu.Unlock()
}

func (r *Renderer) compile(tmpl *DPATemplate) (*template.Template, error) {
	r.mu.RLock()
	if t, ok := r.cache[tmpl.ID]; ok {
		r.mu.RUnlock()
		return t, nil
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	// double check
	if t, ok := r.cache[tmpl.ID]; ok {
		return t, nil
	}

	t, err := template.New(fmt.Sprintf("dpa_%d", tmpl.ID)).Parse(tmpl.HTMLTemplate)
	if err != nil {
		return nil, fmt.Errorf("parse template: %w", err)
	}
	r.cache[tmpl.ID] = t
	return t, nil
}

// ProductTemplateVars 模板变量（snake_case 映射到 Go struct）
type ProductTemplateVars struct {
	ID           string
	Title        string
	Description  string
	ImageURL     string
	Link         string
	Price        float64
	SalePrice    float64
	Currency     string
	Brand        string
	Category     string
	Availability string
	ProductID    string
}

func productTemplateData(p catalog.Product) ProductTemplateVars {
	return ProductTemplateVars{
		ID:           fmt.Sprintf("%d", p.ID),
		Title:        p.Title,
		Description:  p.Description,
		ImageURL:     p.ImageURL,
		Link:         p.Link,
		Price:        p.Price,
		SalePrice:    p.SalePrice,
		Currency:     p.Currency,
		Brand:        p.Brand,
		Category:     p.Category,
		Availability: p.Availability,
		ProductID:    p.ProductID,
	}
}
