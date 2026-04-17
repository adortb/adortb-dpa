-- DPA 动态产品广告数据库迁移

CREATE TABLE IF NOT EXISTS product_feeds (
    id BIGSERIAL PRIMARY KEY,
    advertiser_id BIGINT NOT NULL,
    name VARCHAR(255) NOT NULL,
    source_url TEXT,
    format VARCHAR(20),
    fetch_interval_min INT DEFAULT 60,
    last_fetched_at TIMESTAMPTZ,
    status VARCHAR(20) DEFAULT 'active',
    created_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_product_feeds_advertiser_id ON product_feeds(advertiser_id);
CREATE INDEX IF NOT EXISTS idx_product_feeds_status ON product_feeds(status);

CREATE TABLE IF NOT EXISTS products_dpa (
    id BIGSERIAL PRIMARY KEY,
    feed_id BIGINT REFERENCES product_feeds(id) ON DELETE CASCADE,
    product_id VARCHAR(128) NOT NULL,
    title VARCHAR(512),
    description TEXT,
    image_url TEXT,
    link TEXT,
    price DECIMAL(12,2),
    sale_price DECIMAL(12,2),
    currency VARCHAR(10),
    brand VARCHAR(255),
    category VARCHAR(255),
    availability VARCHAR(30),
    attributes JSONB,
    status VARCHAR(20) DEFAULT 'active',
    updated_at TIMESTAMPTZ DEFAULT NOW(),
    CONSTRAINT uq_products_dpa_feed_product UNIQUE (feed_id, product_id)
);

CREATE INDEX IF NOT EXISTS idx_products_dpa_feed_id ON products_dpa(feed_id);
CREATE INDEX IF NOT EXISTS idx_products_dpa_status ON products_dpa(status);
CREATE INDEX IF NOT EXISTS idx_products_dpa_product_id ON products_dpa(product_id);

CREATE TABLE IF NOT EXISTS user_product_events (
    id BIGSERIAL PRIMARY KEY,
    user_id VARCHAR(128) NOT NULL,
    product_id VARCHAR(128) NOT NULL,
    event_type VARCHAR(30) NOT NULL,
    event_time TIMESTAMPTZ NOT NULL,
    value DECIMAL(12,2),
    advertiser_id BIGINT
);

CREATE INDEX IF NOT EXISTS idx_user_product_events_user_time ON user_product_events(user_id, event_time DESC);
CREATE INDEX IF NOT EXISTS idx_user_product_events_event_type ON user_product_events(event_type);

CREATE TABLE IF NOT EXISTS dpa_templates (
    id BIGSERIAL PRIMARY KEY,
    advertiser_id BIGINT NOT NULL,
    name VARCHAR(255),
    ad_type VARCHAR(20),
    html_template TEXT,
    native_template JSONB,
    created_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_dpa_templates_advertiser_id ON dpa_templates(advertiser_id);

CREATE TABLE IF NOT EXISTS dpa_campaigns (
    id BIGSERIAL PRIMARY KEY,
    advertiser_id BIGINT NOT NULL,
    name VARCHAR(255),
    feed_id BIGINT REFERENCES product_feeds(id),
    template_id BIGINT REFERENCES dpa_templates(id),
    audience_type VARCHAR(30),
    lookback_days INT DEFAULT 30,
    recency_weight DECIMAL(3,2) DEFAULT 1.0,
    status VARCHAR(20) DEFAULT 'active',
    created_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_dpa_campaigns_advertiser_id ON dpa_campaigns(advertiser_id);
CREATE INDEX IF NOT EXISTS idx_dpa_campaigns_status ON dpa_campaigns(status);
