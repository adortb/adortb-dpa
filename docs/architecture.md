# adortb-dpa 内部架构

## 内部架构图

```
┌──────────────────────────────────────────────────────────────┐
│                     adortb-dpa 内部架构                       │
│                                                              │
│  ┌──────────────────────────────────────────────────────┐   │
│  │  internal/api/handler.go  Handler                    │   │
│  │  /v1/feeds  /v1/products  /v1/pixel  /v1/match       │   │
│  │  /v1/templates  /v1/campaigns                        │   │
│  └───────┬─────────────────────────┬────────────────────┘   │
│          │                         │                        │
│    Feed/Product                Pixel/Match                  │
│          │                         │                        │
│          ▼                         ▼                        │
│  ┌──────────────────┐   ┌──────────────────────────────┐   │
│  │  catalog/        │   │  auction/dpa_matcher.go       │   │
│  │  FeedStore       │   │  DPAMatcher.Match()           │   │
│  │  ProductStore    │   │   ├── campaigns.Get()         │   │
│  │  Updater(5min)   │   │   ├── retargeter.GetProducts()│   │
│  └────────┬─────────┘   │   ├── MergeAndRank()          │   │
│           │              │   ├── products.GetByIDs()    │   │
│           │              │   ├── templates.Get()        │   │
│           │              │   └── renderer.Render*()     │   │
│           │              └──────────────────────────────┘   │
│           │                                                  │
│           ▼                         ▼                        │
│  ┌──────────────────────────────────────────────────────┐   │
│  │  audience/retargeting.go                             │   │
│  │  RetargetingEngine.GetProducts()                     │   │
│  │  viewers / cart_abandoners / recent_purchasers       │   │
│  │  LookbackWindow.WeightForAge()  时间衰减评分         │   │
│  └──────────────────────────────────────────────────────┘   │
│                                                              │
│  ┌──────────────────────────────────────────────────────┐   │
│  │  pixel/event_collector.go  EventCollector            │   │
│  │  view / add_to_cart / purchase → user_product_events │   │
│  └──────────────────────────────────────────────────────┘   │
│                                                              │
│           PostgreSQL                                         │
│  feeds / products_dpa / dpa_campaigns / user_product_events │
└──────────────────────────────────────────────────────────────┘
```

## 数据流

### DPA 匹配数据流

```
POST /v1/match {user_id, campaign_id, max_products}
    │
    ▼
DPAMatcher.Match()
    │
    ├─[1]─► CampaignStore.Get(campaignID)
    │        → Campaign{FeedID, TemplateID, AudienceType, LookbackDays, RecencyWeight}
    │
    ├─[2]─► RetargetingEngine.GetProducts(userID, audienceType, window, max*2)
    │        SQL: SELECT product_id, MAX(event_time)
    │             FROM user_product_events
    │             WHERE user_id=$1 AND event_time > window.Since()
    │                   AND event_type = 'view'|'add_to_cart'|'purchase'
    │             GROUP BY product_id ORDER BY last_event DESC
    │        WeightForAge(now - last_event) → float64 score
    │
    ├─[3]─► MergeAndRank(scored, maxProducts)
    │        去重（保留最高分）→ 按 score 降序 → 截取 top N
    │
    ├─[4]─► ProductStore.GetByIDs(feedID, productIDs)
    │        SELECT ... FROM products_dpa
    │        WHERE feed_id=$1 AND product_id IN ($2,...) AND status='active'
    │
    ├─[5]─► TemplateStore.Get(templateID)
    │
    └─[6]─► Renderer.RenderSingle(tmpl, product[0])     单商品
              Renderer.RenderCarousel(tmpl, products)    多商品
              → MatchResult{AdMarkup, ProductsUsed, RenderTimeMs}
```

### Feed 同步数据流

```
Background goroutine (every 5min)
    │
    ▼
Updater.RunOnce(ctx)
    │
    ▼
FeedStore.ListActive() → []Feed{URL, Format}
    │
    ▼
for each feed:
    HTTP GET feed.URL → CSV/JSON content
    ParseCSV/ParseJSON → []Product
    │
    ▼
ProductStore.UpsertBatch(products)
    BEGIN TRANSACTION
    for each product:
        INSERT ... ON CONFLICT (feed_id, product_id) DO UPDATE SET ...
    COMMIT
```

## 时序图

```
advertiser       Handler     DPAMatcher  RetargetingEngine   ProductStore
    │               │             │              │                │
    │─POST /v1/match►             │              │                │
    │               │──Match()───►│              │                │
    │               │             │──GetProducts──►               │
    │               │             │◄─ScoredProduct│               │
    │               │             │  MergeAndRank │               │
    │               │             │──GetByIDs────────────────────►│
    │               │             │◄─[]Product────────────────────│
    │               │             │  RenderCarousel               │
    │               │◄─MatchResult│              │                │
    │◄──200 ad_markup│             │              │                │
```

## 状态机

### Product 生命周期

```
Feed 同步 → active ──────────────── discontinued
               │                         │
               │ GetByIDs(status='active')│
               ▼                         │
           参与 DPA 匹配                 │
               │                         │
               └── 渲染广告 ─────────────┘
```

### AudienceType 评分权重

```
view          → score = WeightForAge(age)
add_to_cart   → score = WeightForAge(age) × 1.5   （加购意向更强）
purchase      → score = WeightForAge(age)          （交叉销售场景）

WeightForAge(age):
    age < 1 day   → 1.0
    age < 3 days  → 0.8
    age < 7 days  → 0.6
    age < 14 days → 0.4
    age < 30 days → 0.2
    else          → 0.1
```

### 渲染模式选择

```
len(products) == 1 || template.AdType == "banner_single"
    → Renderer.RenderSingle(template, products[0])
    → HTML: 单商品 banner（image + title + price + CTA）

len(products) > 1 && template.AdType != "banner_single"
    → Renderer.RenderCarousel(template, products)
    → HTML: 商品轮播（3~5 个商品卡片）
```
