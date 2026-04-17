package catalog

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// Updater 负责定期拉取并增量更新商品 feed
type Updater struct {
	feeds    *FeedStore
	products *ProductStore
	parser   *FeedParser
	client   *http.Client
	logger   *slog.Logger

	batchSize int
}

// UpdaterConfig 可选配置
type UpdaterConfig struct {
	BatchSize      int
	HTTPTimeout    time.Duration
	MaxConcurrency int
}

// NewUpdater 创建 Updater
func NewUpdater(feeds *FeedStore, products *ProductStore, cfg UpdaterConfig) *Updater {
	if cfg.BatchSize == 0 {
		cfg.BatchSize = 500
	}
	if cfg.HTTPTimeout == 0 {
		cfg.HTTPTimeout = 30 * time.Second
	}
	if cfg.MaxConcurrency == 0 {
		cfg.MaxConcurrency = 4
	}
	return &Updater{
		feeds:     feeds,
		products:  products,
		parser:    NewFeedParser(),
		client:    &http.Client{Timeout: cfg.HTTPTimeout},
		logger:    slog.Default(),
		batchSize: cfg.BatchSize,
	}
}

// RunOnce 同步所有到期的 feed（单次）
func (u *Updater) RunOnce(ctx context.Context) error {
	due, err := u.feeds.ListDue(ctx)
	if err != nil {
		return fmt.Errorf("list due feeds: %w", err)
	}
	if len(due) == 0 {
		return nil
	}

	// 并发拉取，控制并发度
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	errs := make(chan error, len(due))

	for _, f := range due {
		f := f
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			if err := u.SyncFeed(ctx, &f); err != nil {
				u.logger.Error("sync feed failed", "feed_id", f.ID, "error", err)
				errs <- err
			}
		}()
	}

	wg.Wait()
	close(errs)

	var firstErr error
	for e := range errs {
		if firstErr == nil {
			firstErr = e
		}
	}
	return firstErr
}

// SyncFeed 同步单个 feed
func (u *Updater) SyncFeed(ctx context.Context, f *Feed) error {
	if f.SourceURL == "" {
		return fmt.Errorf("feed %d has no source_url", f.ID)
	}

	body, err := u.fetchURL(ctx, f.SourceURL)
	if err != nil {
		return fmt.Errorf("fetch feed %d: %w", f.ID, err)
	}
	defer body.Close()

	products, err := u.parser.Parse(f.ID, f.Format, body)
	if err != nil {
		return fmt.Errorf("parse feed %d: %w", f.ID, err)
	}

	// 分批写入
	for i := 0; i < len(products); i += u.batchSize {
		end := i + u.batchSize
		if end > len(products) {
			end = len(products)
		}
		if err := u.products.UpsertBatch(ctx, products[i:end]); err != nil {
			return fmt.Errorf("upsert batch feed %d offset %d: %w", f.ID, i, err)
		}
	}

	if err := u.feeds.MarkFetched(ctx, f.ID); err != nil {
		u.logger.Warn("mark fetched failed", "feed_id", f.ID, "error", err)
	}

	u.logger.Info("feed synced", "feed_id", f.ID, "products", len(products))
	return nil
}

func (u *Updater) fetchURL(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", "adortb-dpa/1.0 feed-updater")

	resp, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http get: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return resp.Body, nil
}
