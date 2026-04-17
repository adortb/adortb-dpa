package catalog

import (
	"strings"
	"testing"
)

func TestParseCSV(t *testing.T) {
	csv := `id,title,image_link,link,price,sale_price,brand,availability
SKU001,商品A,https://img.example.com/a.jpg,https://example.com/a,99.00,79.00,BrandX,in stock
SKU002,商品B,https://img.example.com/b.jpg,https://example.com/b,199.00,,BrandY,out of stock
`
	p := NewFeedParser()
	products, err := p.Parse(1, FeedFormatCSV, strings.NewReader(csv))
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(products) != 2 {
		t.Fatalf("expected 2 products, got %d", len(products))
	}

	a := products[0]
	if a.ProductID != "SKU001" {
		t.Errorf("product_id = %q, want SKU001", a.ProductID)
	}
	if a.Price != 99.00 {
		t.Errorf("price = %v, want 99.00", a.Price)
	}
	if a.SalePrice != 79.00 {
		t.Errorf("sale_price = %v, want 79.00", a.SalePrice)
	}
	if a.FeedID != 1 {
		t.Errorf("feed_id = %d, want 1", a.FeedID)
	}

	b := products[1]
	if b.SalePrice != 0 {
		t.Errorf("sale_price = %v, want 0 for empty", b.SalePrice)
	}
}

func TestParseCSV_MissingRequiredColumn(t *testing.T) {
	csv := `title,price\nItem,10.00\n`
	p := NewFeedParser()
	_, err := p.Parse(1, FeedFormatCSV, strings.NewReader(csv))
	if err == nil {
		t.Fatal("expected error for missing 'id' column")
	}
}

func TestParseJSON(t *testing.T) {
	jsonData := `[
		{"id":"J001","title":"JSON商品","image_url":"https://img.example.com/j.jpg","link":"https://example.com/j","price":55.5},
		{"product_id":"J002","name":"另一商品","price":"88.8"}
	]`
	p := NewFeedParser()
	products, err := p.Parse(2, FeedFormatJSON, strings.NewReader(jsonData))
	if err != nil {
		t.Fatalf("parse JSON: %v", err)
	}
	if len(products) != 2 {
		t.Fatalf("expected 2, got %d", len(products))
	}
	if products[0].ProductID != "J001" {
		t.Errorf("product_id = %q, want J001", products[0].ProductID)
	}
	if products[0].Price != 55.5 {
		t.Errorf("price = %v, want 55.5", products[0].Price)
	}
	// 测试备用字段 product_id / name
	if products[1].ProductID != "J002" {
		t.Errorf("product_id = %q, want J002", products[1].ProductID)
	}
}

func TestParseJSON_SkipsEmptyID(t *testing.T) {
	jsonData := `[{"title":"无ID商品","price":10}]`
	p := NewFeedParser()
	products, err := p.Parse(1, FeedFormatJSON, strings.NewReader(jsonData))
	if err != nil {
		t.Fatalf("parse JSON: %v", err)
	}
	if len(products) != 0 {
		t.Errorf("expected 0 products (no id), got %d", len(products))
	}
}

func TestParseXML(t *testing.T) {
	xmlData := `<products>
		<product>
			<id>X001</id>
			<title>XML商品</title>
			<image_url>https://img.example.com/x.jpg</image_url>
			<link>https://example.com/x</link>
			<price>120.00</price>
			<brand>XMLBrand</brand>
			<availability>in stock</availability>
		</product>
	</products>`
	p := NewFeedParser()
	products, err := p.Parse(3, FeedFormatXML, strings.NewReader(xmlData))
	if err != nil {
		t.Fatalf("parse XML: %v", err)
	}
	if len(products) != 1 {
		t.Fatalf("expected 1, got %d", len(products))
	}
	prod := products[0]
	if prod.ProductID != "X001" {
		t.Errorf("product_id = %q, want X001", prod.ProductID)
	}
	if prod.Price != 120.00 {
		t.Errorf("price = %v, want 120.00", prod.Price)
	}
	if prod.Availability != "in stock" {
		t.Errorf("availability = %q", prod.Availability)
	}
}

func TestParseGoogleShopping(t *testing.T) {
	rss := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:g="http://base.google.com/ns/1.0">
  <channel>
    <item>
      <g:id>G001</g:id>
      <title>Google商品</title>
      <link>https://example.com/g</link>
      <g:image_link>https://img.example.com/g.jpg</g:image_link>
      <g:price>299.00 CNY</g:price>
      <g:sale_price>249.00 CNY</g:sale_price>
      <g:brand>GoogleBrand</g:brand>
      <g:availability>in stock</g:availability>
    </item>
  </channel>
</rss>`
	p := NewFeedParser()
	products, err := p.Parse(4, FeedFormatGoogle, strings.NewReader(rss))
	if err != nil {
		t.Fatalf("parse Google Shopping: %v", err)
	}
	if len(products) != 1 {
		t.Fatalf("expected 1, got %d", len(products))
	}
	prod := products[0]
	if prod.ProductID != "G001" {
		t.Errorf("product_id = %q, want G001", prod.ProductID)
	}
	if prod.Price != 299.00 {
		t.Errorf("price = %v, want 299.00", prod.Price)
	}
}

func TestParseUnsupportedFormat(t *testing.T) {
	p := NewFeedParser()
	_, err := p.Parse(1, "yaml", strings.NewReader(""))
	if err == nil {
		t.Fatal("expected error for unsupported format")
	}
}

func TestParseFloat(t *testing.T) {
	cases := []struct {
		input string
		want  float64
	}{
		{"99.99", 99.99},
		{"99.99 USD", 99.99},
		{"  199  ", 199},
		{"", 0},
	}
	for _, c := range cases {
		got := parseFloat(c.input)
		if got != c.want {
			t.Errorf("parseFloat(%q) = %v, want %v", c.input, got, c.want)
		}
	}
}
