package catalog

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// FeedFormat 支持的商品 feed 格式
type FeedFormat string

const (
	FeedFormatCSV    FeedFormat = "csv"
	FeedFormatJSON   FeedFormat = "json"
	FeedFormatXML    FeedFormat = "xml"
	FeedFormatGoogle FeedFormat = "google" // Google Shopping RSS
)

// Feed 代表商品 feed 配置
type Feed struct {
	ID               int64      `json:"id"`
	AdvertiserID     int64      `json:"advertiser_id"`
	Name             string     `json:"name"`
	SourceURL        string     `json:"source_url"`
	Format           FeedFormat `json:"format"`
	FetchIntervalMin int        `json:"fetch_interval_min"`
	LastFetchedAt    *time.Time `json:"last_fetched_at,omitempty"`
	Status           string     `json:"status"`
}

// FeedStore 提供 feed 元数据存取
type FeedStore struct {
	db *sql.DB
}

// NewFeedStore 创建 FeedStore
func NewFeedStore(db *sql.DB) *FeedStore {
	return &FeedStore{db: db}
}

// Create 创建新 feed
func (s *FeedStore) Create(ctx context.Context, f *Feed) error {
	return s.db.QueryRowContext(ctx, `
		INSERT INTO product_feeds (advertiser_id, name, source_url, format, fetch_interval_min, status)
		VALUES ($1, $2, $3, $4, $5, 'active')
		RETURNING id
	`, f.AdvertiserID, f.Name, f.SourceURL, f.Format, f.FetchIntervalMin).Scan(&f.ID)
}

// Get 按 ID 查询 feed
func (s *FeedStore) Get(ctx context.Context, id int64) (*Feed, error) {
	f := &Feed{}
	err := s.db.QueryRowContext(ctx, `
		SELECT id, advertiser_id, name, source_url, format, fetch_interval_min, last_fetched_at, status
		FROM product_feeds WHERE id = $1
	`, id).Scan(
		&f.ID, &f.AdvertiserID, &f.Name, &f.SourceURL, &f.Format,
		&f.FetchIntervalMin, &f.LastFetchedAt, &f.Status,
	)
	if err != nil {
		return nil, fmt.Errorf("get feed %d: %w", id, err)
	}
	return f, nil
}

// ListDue 返回需要同步的 feed（超过 fetch_interval_min 未更新）
func (s *FeedStore) ListDue(ctx context.Context) ([]Feed, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, advertiser_id, name, source_url, format, fetch_interval_min, last_fetched_at, status
		FROM product_feeds
		WHERE status = 'active'
		  AND (last_fetched_at IS NULL
		       OR last_fetched_at < NOW() - INTERVAL '1 minute' * fetch_interval_min)
	`)
	if err != nil {
		return nil, fmt.Errorf("list due feeds: %w", err)
	}
	defer rows.Close()

	var feeds []Feed
	for rows.Next() {
		var f Feed
		if err := rows.Scan(
			&f.ID, &f.AdvertiserID, &f.Name, &f.SourceURL, &f.Format,
			&f.FetchIntervalMin, &f.LastFetchedAt, &f.Status,
		); err != nil {
			return nil, fmt.Errorf("scan feed: %w", err)
		}
		feeds = append(feeds, f)
	}
	return feeds, rows.Err()
}

// MarkFetched 更新 last_fetched_at
func (s *FeedStore) MarkFetched(ctx context.Context, feedID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE product_feeds SET last_fetched_at = NOW() WHERE id = $1`, feedID)
	return err
}

// FeedParser 解析不同格式的商品 feed
type FeedParser struct{}

// NewFeedParser 创建 FeedParser
func NewFeedParser() *FeedParser { return &FeedParser{} }

// Parse 根据格式解析 reader 中的商品列表
func (p *FeedParser) Parse(feedID int64, format FeedFormat, r io.Reader) ([]Product, error) {
	switch format {
	case FeedFormatCSV:
		return p.parseCSV(feedID, r)
	case FeedFormatJSON:
		return p.parseJSON(feedID, r)
	case FeedFormatXML:
		return p.parseXML(feedID, r)
	case FeedFormatGoogle:
		return p.parseGoogleShopping(feedID, r)
	default:
		return nil, fmt.Errorf("unsupported feed format: %s", format)
	}
}

func (p *FeedParser) parseCSV(feedID int64, r io.Reader) ([]Product, error) {
	cr := csv.NewReader(r)
	headers, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("read csv header: %w", err)
	}

	colIndex := make(map[string]int, len(headers))
	for i, h := range headers {
		colIndex[strings.ToLower(strings.TrimSpace(h))] = i
	}

	required := []string{"id", "title"}
	for _, req := range required {
		if _, ok := colIndex[req]; !ok {
			return nil, fmt.Errorf("missing required CSV column: %s", req)
		}
	}

	var products []Product
	for {
		record, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read csv record: %w", err)
		}

		prod := Product{
			FeedID:    feedID,
			ProductID: getCol(record, colIndex, "id"),
			Title:     getCol(record, colIndex, "title"),
			ImageURL:  getCol(record, colIndex, "image_link"),
			Link:      getCol(record, colIndex, "link"),
			Currency:  getCol(record, colIndex, "currency"),
			Brand:     getCol(record, colIndex, "brand"),
			Category:  getCol(record, colIndex, "google_product_category"),
			Availability: getCol(record, colIndex, "availability"),
			Status:    "active",
		}
		prod.Price = parseFloat(getCol(record, colIndex, "price"))
		prod.SalePrice = parseFloat(getCol(record, colIndex, "sale_price"))

		if prod.ProductID == "" {
			continue
		}
		products = append(products, prod)
	}
	return products, nil
}

func (p *FeedParser) parseJSON(feedID int64, r io.Reader) ([]Product, error) {
	var raw []map[string]interface{}
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode json feed: %w", err)
	}

	products := make([]Product, 0, len(raw))
	for _, item := range raw {
		prod := Product{
			FeedID:       feedID,
			ProductID:    stringVal(item, "id", "product_id", "sku"),
			Title:        stringVal(item, "title", "name"),
			Description:  stringVal(item, "description"),
			ImageURL:     stringVal(item, "image_link", "image_url"),
			Link:         stringVal(item, "link", "url"),
			Currency:     stringVal(item, "currency"),
			Brand:        stringVal(item, "brand"),
			Category:     stringVal(item, "category", "google_product_category"),
			Availability: stringVal(item, "availability"),
			Status:       "active",
		}
		prod.Price = floatVal(item, "price")
		prod.SalePrice = floatVal(item, "sale_price")
		if prod.ProductID == "" {
			continue
		}
		products = append(products, prod)
	}
	return products, nil
}

// googleRSS 用于解析 Google Shopping Feed XML
type googleRSS struct {
	XMLName xml.Name    `xml:"rss"`
	Channel rssChannel  `xml:"channel"`
}

type rssChannel struct {
	Items []rssItem `xml:"item"`
}

type rssItem struct {
	ID           string  `xml:"http://base.google.com/ns/1.0 id"`
	Title        string  `xml:"title"`
	Description  string  `xml:"description"`
	Link         string  `xml:"link"`
	ImageLink    string  `xml:"http://base.google.com/ns/1.0 image_link"`
	Price        string  `xml:"http://base.google.com/ns/1.0 price"`
	SalePrice    string  `xml:"http://base.google.com/ns/1.0 sale_price"`
	Brand        string  `xml:"http://base.google.com/ns/1.0 brand"`
	Category     string  `xml:"http://base.google.com/ns/1.0 google_product_category"`
	Availability string  `xml:"http://base.google.com/ns/1.0 availability"`
	Condition    string  `xml:"http://base.google.com/ns/1.0 condition"`
}

func (p *FeedParser) parseGoogleShopping(feedID int64, r io.Reader) ([]Product, error) {
	var rss googleRSS
	if err := xml.NewDecoder(r).Decode(&rss); err != nil {
		return nil, fmt.Errorf("decode google shopping feed: %w", err)
	}

	products := make([]Product, 0, len(rss.Channel.Items))
	for _, item := range rss.Channel.Items {
		if item.ID == "" {
			continue
		}
		prod := Product{
			FeedID:       feedID,
			ProductID:    item.ID,
			Title:        item.Title,
			Description:  item.Description,
			ImageURL:     item.ImageLink,
			Link:         item.Link,
			Brand:        item.Brand,
			Category:     item.Category,
			Availability: item.Availability,
			Status:       "active",
		}
		prod.Price = parseFloat(strings.Fields(item.Price)[0])
		if len(strings.Fields(item.SalePrice)) > 0 {
			prod.SalePrice = parseFloat(strings.Fields(item.SalePrice)[0])
		}
		products = append(products, prod)
	}
	return products, nil
}

// xmlProduct 通用 XML 商品节点
type xmlProduct struct {
	XMLName      xml.Name `xml:"product"`
	ID           string   `xml:"id"`
	Title        string   `xml:"title"`
	Description  string   `xml:"description"`
	ImageURL     string   `xml:"image_url"`
	Link         string   `xml:"link"`
	Price        string   `xml:"price"`
	SalePrice    string   `xml:"sale_price"`
	Brand        string   `xml:"brand"`
	Category     string   `xml:"category"`
	Availability string   `xml:"availability"`
}

func (p *FeedParser) parseXML(feedID int64, r io.Reader) ([]Product, error) {
	type xmlRoot struct {
		Products []xmlProduct `xml:"product"`
	}
	var root xmlRoot
	if err := xml.NewDecoder(r).Decode(&root); err != nil {
		return nil, fmt.Errorf("decode xml feed: %w", err)
	}

	products := make([]Product, 0, len(root.Products))
	for _, item := range root.Products {
		if item.ID == "" {
			continue
		}
		products = append(products, Product{
			FeedID:       feedID,
			ProductID:    item.ID,
			Title:        item.Title,
			Description:  item.Description,
			ImageURL:     item.ImageURL,
			Link:         item.Link,
			Price:        parseFloat(item.Price),
			SalePrice:    parseFloat(item.SalePrice),
			Brand:        item.Brand,
			Category:     item.Category,
			Availability: item.Availability,
			Status:       "active",
		})
	}
	return products, nil
}

// --- helpers ---

func getCol(record []string, index map[string]int, key string) string {
	if i, ok := index[key]; ok && i < len(record) {
		return strings.TrimSpace(record[i])
	}
	return ""
}

func parseFloat(s string) float64 {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, " USD EUR CNY JPY GBP") // 去掉货币后缀
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func stringVal(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return fmt.Sprintf("%v", v)
		}
	}
	return ""
}

func floatVal(m map[string]interface{}, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch t := v.(type) {
			case float64:
				return t
			case string:
				return parseFloat(t)
			}
		}
	}
	return 0
}
