package template

import (
	"fmt"

	"github.com/adortb/adortb-dpa/internal/catalog"
)

// PreviewRequest 预览请求
type PreviewRequest struct {
	Template *DPATemplate
	Products []catalog.Product
}

// PreviewResult 预览结果
type PreviewResult struct {
	Markup       string   `json:"markup"`
	ProductsUsed []string `json:"products_used"`
	AdType       AdType   `json:"ad_type"`
}

// Previewer 生成广告预览（不依赖外部数据，纯渲染）
type Previewer struct {
	renderer *Renderer
}

// NewPreviewer 创建 Previewer
func NewPreviewer(renderer *Renderer) *Previewer {
	return &Previewer{renderer: renderer}
}

// Preview 根据请求生成预览结果
func (p *Previewer) Preview(req PreviewRequest) (*PreviewResult, error) {
	if req.Template == nil {
		return nil, fmt.Errorf("template required")
	}
	if len(req.Products) == 0 {
		return nil, fmt.Errorf("at least one product required")
	}

	var markup string
	var err error

	switch req.Template.AdType {
	case AdTypeBannerSingle:
		markup, err = p.renderer.RenderSingle(req.Template, req.Products[0])
	case AdTypeBannerCarousel, AdTypeNative:
		markup, err = p.renderer.RenderCarousel(req.Template, req.Products)
	default:
		markup, err = p.renderer.RenderSingle(req.Template, req.Products[0])
	}

	if err != nil {
		return nil, fmt.Errorf("render preview: %w", err)
	}

	used := make([]string, 0, len(req.Products))
	for _, pr := range req.Products {
		used = append(used, pr.ProductID)
	}

	return &PreviewResult{
		Markup:       markup,
		ProductsUsed: used,
		AdType:       req.Template.AdType,
	}, nil
}
