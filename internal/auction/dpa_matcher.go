package auction

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/adortb/adortb-dpa/internal/audience"
	"github.com/adortb/adortb-dpa/internal/catalog"
	tmpl "github.com/adortb/adortb-dpa/internal/template"
)

// Campaign DPA 活动（轻量版，供 Matcher 使用）
type Campaign struct {
	ID            int64
	AdvertiserID  int64
	FeedID        int64
	TemplateID    int64
	AudienceType  audience.AudienceType
	LookbackDays  int
	RecencyWeight float64
	Status        string
}

// CampaignStore 提供活动数据存取
type CampaignStore struct {
	db *sql.DB
}

// NewCampaignStore 创建 CampaignStore
func NewCampaignStore(db *sql.DB) *CampaignStore {
	return &CampaignStore{db: db}
}

// Get 按 ID 查询活动
func (s *CampaignStore) Get(ctx context.Context, id int64) (*Campaign, error) {
	c := &Campaign{}
	err := s.db.QueryRowContext(ctx, `
		SELECT id, advertiser_id, feed_id, template_id, audience_type,
		       lookback_days, recency_weight, status
		FROM dpa_campaigns WHERE id = $1
	`, id).Scan(
		&c.ID, &c.AdvertiserID, &c.FeedID, &c.TemplateID, &c.AudienceType,
		&c.LookbackDays, &c.RecencyWeight, &c.Status,
	)
	if err != nil {
		return nil, fmt.Errorf("get campaign %d: %w", id, err)
	}
	return c, nil
}

// Create 创建活动
func (s *CampaignStore) Create(ctx context.Context, c *Campaign) error {
	return s.db.QueryRowContext(ctx, `
		INSERT INTO dpa_campaigns
		    (advertiser_id, name, feed_id, template_id, audience_type, lookback_days, recency_weight, status)
		VALUES ($1, '', $2, $3, $4, $5, $6, 'active')
		RETURNING id
	`, c.AdvertiserID, c.FeedID, c.TemplateID, c.AudienceType,
		c.LookbackDays, c.RecencyWeight).Scan(&c.ID)
}

// MatchRequest DPA 匹配请求（来自 DSP 竞价）
type MatchRequest struct {
	UserID      string
	CampaignID  int64
	TemplateID  int64
	MaxProducts int
}

// MatchResult DPA 匹配结果
type MatchResult struct {
	AdMarkup     string           `json:"ad_markup"`
	ProductsUsed []string         `json:"products_used"`
	RenderTimeMs int64            `json:"render_time_ms"`
}

// DPAMatcher 核心匹配引擎：收到 bid request 查用户历史商品 → 渲染广告
type DPAMatcher struct {
	campaigns  *CampaignStore
	products   *catalog.ProductStore
	templates  *tmpl.TemplateStore
	retargeter *audience.RetargetingEngine
	renderer   *tmpl.Renderer
}

// NewDPAMatcher 创建 DPAMatcher
func NewDPAMatcher(
	campaigns *CampaignStore,
	products *catalog.ProductStore,
	templates *tmpl.TemplateStore,
	retargeter *audience.RetargetingEngine,
	renderer *tmpl.Renderer,
) *DPAMatcher {
	return &DPAMatcher{
		campaigns:  campaigns,
		products:   products,
		templates:  templates,
		retargeter: retargeter,
		renderer:   renderer,
	}
}

// Match 执行 DPA 匹配并返回渲染结果
func (m *DPAMatcher) Match(ctx context.Context, req MatchRequest) (*MatchResult, error) {
	start := time.Now()

	if req.MaxProducts <= 0 {
		req.MaxProducts = 3
	}

	// 1. 加载活动配置
	campaign, err := m.campaigns.Get(ctx, req.CampaignID)
	if err != nil {
		return nil, fmt.Errorf("load campaign: %w", err)
	}
	if campaign.Status != "active" {
		return nil, fmt.Errorf("campaign %d is not active", req.CampaignID)
	}

	// 2. 确定模板 ID
	templateID := req.TemplateID
	if templateID == 0 {
		templateID = campaign.TemplateID
	}

	// 3. 查询用户 retargeting 商品
	window := audience.LookbackWindow{
		Days:          campaign.LookbackDays,
		RecencyWeight: campaign.RecencyWeight,
	}
	scored, err := m.retargeter.GetProducts(ctx, req.UserID, campaign.AudienceType, window, req.MaxProducts*2)
	if err != nil {
		return nil, fmt.Errorf("retargeting: %w", err)
	}
	if len(scored) == 0 {
		return nil, fmt.Errorf("no retargeting products for user %s", req.UserID)
	}

	// 4. 按分数排序后取 top N 商品 ID
	ranked := audience.MergeAndRank(scored, req.MaxProducts)
	productIDs := make([]string, 0, len(ranked))
	for _, s := range ranked {
		productIDs = append(productIDs, s.ProductID)
	}

	// 5. 从 catalog 加载商品详情
	products, err := m.products.GetByIDs(ctx, campaign.FeedID, productIDs)
	if err != nil {
		return nil, fmt.Errorf("load products: %w", err)
	}
	if len(products) == 0 {
		return nil, fmt.Errorf("products not found in catalog feed %d", campaign.FeedID)
	}

	// 6. 加载模板
	template, err := m.templates.Get(ctx, templateID)
	if err != nil {
		return nil, fmt.Errorf("load template: %w", err)
	}

	// 7. 渲染广告
	var markup string
	if len(products) == 1 || template.AdType == tmpl.AdTypeBannerSingle {
		markup, err = m.renderer.RenderSingle(template, products[0])
	} else {
		markup, err = m.renderer.RenderCarousel(template, products)
	}
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}

	used := make([]string, 0, len(products))
	for _, p := range products {
		used = append(used, p.ProductID)
	}

	return &MatchResult{
		AdMarkup:     markup,
		ProductsUsed: used,
		RenderTimeMs: time.Since(start).Milliseconds(),
	}, nil
}
