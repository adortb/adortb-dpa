package pixel

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// EventType pixel 事件类型
type EventType string

const (
	EventViewContent  EventType = "view"
	EventAddToCart    EventType = "add_to_cart"
	EventPurchase     EventType = "purchase"
	EventRemoveCart   EventType = "remove"
)

// Event pixel 上报事件
type Event struct {
	UserID       string    `json:"user_id"`
	ProductID    string    `json:"product_id"`
	EventType    EventType `json:"event"`
	EventTime    time.Time `json:"event_time"`
	Value        float64   `json:"value,omitempty"`
	AdvertiserID int64     `json:"advertiser_id,omitempty"`
}

// Validate 验证事件字段
func (e *Event) Validate() error {
	if e.UserID == "" {
		return fmt.Errorf("user_id required")
	}
	if e.ProductID == "" {
		return fmt.Errorf("product_id required")
	}
	switch e.EventType {
	case EventViewContent, EventAddToCart, EventPurchase, EventRemoveCart:
	default:
		return fmt.Errorf("invalid event type: %s", e.EventType)
	}
	if e.EventTime.IsZero() {
		e.EventTime = time.Now().UTC()
	}
	return nil
}

// Collector 接收并批量写入 pixel 事件，通过内存缓冲降低数据库写压力
type Collector struct {
	db     *sql.DB
	logger *slog.Logger

	mu      sync.Mutex
	buf     []Event
	bufSize int

	flushInterval time.Duration
	stopCh        chan struct{}
}

// CollectorConfig 配置
type CollectorConfig struct {
	BufferSize    int
	FlushInterval time.Duration
}

// NewCollector 创建 Collector
func NewCollector(db *sql.DB, cfg CollectorConfig) *Collector {
	if cfg.BufferSize == 0 {
		cfg.BufferSize = 200
	}
	if cfg.FlushInterval == 0 {
		cfg.FlushInterval = 2 * time.Second
	}
	c := &Collector{
		db:            db,
		logger:        slog.Default(),
		buf:           make([]Event, 0, cfg.BufferSize),
		bufSize:       cfg.BufferSize,
		flushInterval: cfg.FlushInterval,
		stopCh:        make(chan struct{}),
	}
	go c.loop()
	return c
}

// Track 接收一条 pixel 事件（线程安全）
func (c *Collector) Track(e Event) error {
	if err := e.Validate(); err != nil {
		return err
	}

	c.mu.Lock()
	c.buf = append(c.buf, e)
	shouldFlush := len(c.buf) >= c.bufSize
	var toFlush []Event
	if shouldFlush {
		toFlush = c.buf
		c.buf = make([]Event, 0, c.bufSize)
	}
	c.mu.Unlock()

	if shouldFlush {
		return c.flush(context.Background(), toFlush)
	}
	return nil
}

// Stop 停止后台协程并冲刷剩余缓冲
func (c *Collector) Stop(ctx context.Context) error {
	close(c.stopCh)
	c.mu.Lock()
	remaining := c.buf
	c.buf = nil
	c.mu.Unlock()
	if len(remaining) > 0 {
		return c.flush(ctx, remaining)
	}
	return nil
}

func (c *Collector) loop() {
	ticker := time.NewTicker(c.flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			c.mu.Lock()
			if len(c.buf) == 0 {
				c.mu.Unlock()
				continue
			}
			toFlush := c.buf
			c.buf = make([]Event, 0, c.bufSize)
			c.mu.Unlock()
			if err := c.flush(context.Background(), toFlush); err != nil {
				c.logger.Error("flush events failed", "error", err)
			}
		case <-c.stopCh:
			return
		}
	}
}

func (c *Collector) flush(ctx context.Context, events []Event) error {
	if len(events) == 0 {
		return nil
	}

	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO user_product_events (user_id, product_id, event_type, event_time, value, advertiser_id)
		VALUES ($1, $2, $3, $4, $5, $6)
	`)
	if err != nil {
		return fmt.Errorf("prepare: %w", err)
	}
	defer stmt.Close()

	for _, e := range events {
		var advID interface{}
		if e.AdvertiserID != 0 {
			advID = e.AdvertiserID
		}
		if _, err := stmt.ExecContext(ctx,
			e.UserID, e.ProductID, e.EventType, e.EventTime, e.Value, advID,
		); err != nil {
			return fmt.Errorf("insert event: %w", err)
		}
	}
	return tx.Commit()
}
