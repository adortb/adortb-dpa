package template

import (
	"strings"
	"testing"

	"github.com/adortb/adortb-dpa/internal/catalog"
)

func makeTestProduct(id, title string, price float64) catalog.Product {
	return catalog.Product{
		ID:           1,
		ProductID:    id,
		Title:        title,
		ImageURL:     "https://img.example.com/" + id + ".jpg",
		Link:         "https://example.com/" + id,
		Price:        price,
		SalePrice:    price * 0.8,
		Currency:     "CNY",
		Brand:        "TestBrand",
		Availability: "in stock",
	}
}

func makeTestTemplate(id int64, adType AdType, html string) *DPATemplate {
	return &DPATemplate{
		ID:           id,
		AdvertiserID: 100,
		Name:         "Test Template",
		AdType:       adType,
		HTMLTemplate: html,
	}
}

func TestRenderSingle(t *testing.T) {
	r := NewRenderer()
	tmpl := makeTestTemplate(1, AdTypeBannerSingle,
		`<div><img src="{{.ImageURL}}"><h2>{{.Title}}</h2><p>¥{{.Price}}</p></div>`)
	product := makeTestProduct("P001", "测试商品", 99.99)

	markup, err := r.RenderSingle(tmpl, product)
	if err != nil {
		t.Fatalf("RenderSingle: %v", err)
	}
	if !strings.Contains(markup, "测试商品") {
		t.Errorf("markup missing title: %s", markup)
	}
	if !strings.Contains(markup, "99.99") {
		t.Errorf("markup missing price: %s", markup)
	}
	if !strings.Contains(markup, "P001.jpg") {
		t.Errorf("markup missing image: %s", markup)
	}
}

func TestRenderSingle_CachesCompiledTemplate(t *testing.T) {
	r := NewRenderer()
	tmpl := makeTestTemplate(2, AdTypeBannerSingle, `<span>{{.Title}}</span>`)
	product := makeTestProduct("P002", "缓存测试", 50)

	// 第一次渲染
	markup1, err := r.RenderSingle(tmpl, product)
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	// 第二次渲染应命中缓存
	markup2, err := r.RenderSingle(tmpl, product)
	if err != nil {
		t.Fatalf("second render: %v", err)
	}
	if markup1 != markup2 {
		t.Error("cached render should produce same output")
	}
}

func TestRenderSingle_InvalidTemplate(t *testing.T) {
	r := NewRenderer()
	tmpl := makeTestTemplate(3, AdTypeBannerSingle, `{{.Nonexistent.Field`)
	product := makeTestProduct("P003", "错误模板", 10)

	_, err := r.RenderSingle(tmpl, product)
	if err == nil {
		t.Error("expected error for invalid template syntax")
	}
}

func TestRenderCarousel(t *testing.T) {
	r := NewRenderer()
	tmpl := makeTestTemplate(4, AdTypeBannerCarousel, `<div>{{.Title}}</div>`)
	products := []catalog.Product{
		makeTestProduct("P010", "商品一", 100),
		makeTestProduct("P011", "商品二", 200),
		makeTestProduct("P012", "商品三", 300),
	}

	markup, err := r.RenderCarousel(tmpl, products)
	if err != nil {
		t.Fatalf("RenderCarousel: %v", err)
	}
	for _, p := range products {
		if !strings.Contains(markup, p.Title) {
			t.Errorf("carousel missing product title: %s", p.Title)
		}
	}
	if !strings.Contains(markup, "adortb-carousel") {
		t.Error("carousel wrapper class missing")
	}
}

func TestRenderCarousel_NoProducts(t *testing.T) {
	r := NewRenderer()
	tmpl := makeTestTemplate(5, AdTypeBannerCarousel, `<div>{{.Title}}</div>`)
	_, err := r.RenderCarousel(tmpl, nil)
	if err == nil {
		t.Error("expected error for empty product list")
	}
}

func TestInvalidateCache(t *testing.T) {
	r := NewRenderer()
	tmpl := makeTestTemplate(6, AdTypeBannerSingle, `<b>{{.Title}}</b>`)
	product := makeTestProduct("P020", "缓存失效测试", 30)

	if _, err := r.RenderSingle(tmpl, product); err != nil {
		t.Fatalf("first render: %v", err)
	}

	// 更新模板内容后应清除缓存
	tmpl.HTMLTemplate = `<i>{{.Title}}</i>`
	r.Invalidate(tmpl.ID)

	markup, err := r.RenderSingle(tmpl, product)
	if err != nil {
		t.Fatalf("render after invalidate: %v", err)
	}
	if !strings.Contains(markup, "<i>") {
		t.Errorf("should use new template after invalidate, got: %s", markup)
	}
}

func TestPreviewer(t *testing.T) {
	renderer := NewRenderer()
	previewer := NewPreviewer(renderer)

	tmpl := makeTestTemplate(7, AdTypeBannerSingle, `<div>{{.ProductID}}: {{.Title}}</div>`)
	products := []catalog.Product{makeTestProduct("PREV001", "预览商品", 88)}

	result, err := previewer.Preview(PreviewRequest{Template: tmpl, Products: products})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if !strings.Contains(result.Markup, "PREV001") {
		t.Errorf("preview markup missing product id: %s", result.Markup)
	}
	if len(result.ProductsUsed) != 1 || result.ProductsUsed[0] != "PREV001" {
		t.Errorf("ProductsUsed = %v, want [PREV001]", result.ProductsUsed)
	}
}

func TestPreviewer_NoTemplate(t *testing.T) {
	previewer := NewPreviewer(NewRenderer())
	_, err := previewer.Preview(PreviewRequest{Products: []catalog.Product{makeTestProduct("x", "x", 1)}})
	if err == nil {
		t.Error("expected error for nil template")
	}
}

func TestPreviewer_NoProducts(t *testing.T) {
	previewer := NewPreviewer(NewRenderer())
	tmpl := makeTestTemplate(8, AdTypeBannerSingle, `{{.Title}}`)
	_, err := previewer.Preview(PreviewRequest{Template: tmpl})
	if err == nil {
		t.Error("expected error for empty products")
	}
}
