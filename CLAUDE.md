# adortb-dpa

> adortb 平台动态产品广告（DPA）服务，同步商品 Feed，基于用户浏览/加购/购买行为 retargeting，实时渲染个性化商品广告。

## 快速理解

- **本项目做什么**：管理商品 Feed 同步（每 5 分钟），收集用户像素事件，在竞拍时根据用户行为评分实时渲染个性化商品广告（Single/Carousel）
- **架构位置**：电商广告主的商品 retargeting 服务，与 adortb-adx 竞拍联动
- **核心入口**：
  - 服务启动：`cmd/dpa/main.go`（端口 8106）
  - 广告匹配：`internal/auction/dpa_matcher.go:DPAMatcher.Match`
  - Retargeting：`internal/audience/retargeting.go:RetargetingEngine.GetProducts`

## 目录结构

```
adortb-dpa/
├── cmd/dpa/main.go             # 主程序：组件初始化，后台 Feed 更新协程
└── internal/
    ├── api/handler.go          # HTTP 路由（feeds/products/pixel/match/templates）
    ├── catalog/
    │   ├── product.go          # Product 模型 + ProductStore（批量 Upsert）
    │   ├── feed.go             # Feed 模型（URL/格式/同步状态）
    │   └── updater.go          # Updater（每 5 分钟抓取 Feed URL 并解析）
    ├── audience/
    │   ├── retargeting.go      # RetargetingEngine（viewers/cart_abandoners/recent_purchasers）
    │   └── lookback.go         # LookbackWindow（天数/新鲜度权重）
    ├── auction/
    │   └── dpa_matcher.go      # DPAMatcher：bid → retargeting → catalog → render
    ├── template/
    │   ├── renderer.go         # 渲染器（RenderSingle/RenderCarousel）
    │   └── preview.go          # 模板预览
    ├── pixel/
    │   ├── event_collector.go  # 事件收集器（view/add_to_cart/purchase）
    │   └── user_products.go    # 用户商品行为存储
    └── metrics/metrics.go      # Prometheus 指标
```

## 核心概念

### 受众类型与评分

`internal/audience/retargeting.go:RetargetingEngine.GetProducts`

| 受众类型 | SQL 逻辑 | 评分权重 |
|---------|---------|---------|
| `viewers` | view 事件，排除 purchase | 基础分 |
| `cart_abandoners` | add_to_cart，排除 purchase | 基础分 × 1.5 |
| `recent_purchasers` | purchase 事件（交叉销售） | 基础分 |

评分 = `LookbackWindow.WeightForAge(事件距今时长)`：事件越新鲜分越高。

### DPA 匹配管线

```
DPAMatcher.Match(ctx, MatchRequest)
    1. campaigns.Get(campaignID)    加载活动配置（FeedID/TemplateID/AudienceType/LookbackDays）
    2. retargeter.GetProducts()     查用户 retargeting 商品（SQL + 时间衰减评分）
    3. MergeAndRank()               去重 + 按分数排序取 top N
    4. products.GetByIDs()          从 catalog 加载商品详情（title/price/image_url）
    5. templates.Get()              加载模板
    6. renderer.RenderSingle()      单商品 Banner
    7. renderer.RenderCarousel()    多商品 Carousel（3+ 商品）
```

### 商品批量 Upsert（`catalog/product.go:ProductStore.UpsertBatch`）

使用事务 + PreparedStatement 批量执行，`ON CONFLICT (feed_id, product_id) DO UPDATE` 保证幂等性。

### Feed 自动同步

`catalog/updater.go:Updater.RunOnce` 每 5 分钟在后台 goroutine 执行，抓取注册的 Feed URL，解析 CSV/JSON 格式，批量 Upsert 商品数据。

## 开发指南

### Go 版本

```bash
export PATH="$HOME/.goenv/versions/1.25.3/bin:$PATH"
```

### 本地运行

```bash
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/adortb_dpa?sslmode=disable"
export LISTEN_ADDR=":8106"
go run cmd/dpa/main.go

# 上报用户行为
curl -X POST http://localhost:8106/v1/pixel/event \
  -d '{"user_id":"u-123","product_id":"sku-456","event_type":"view","feed_id":1}'

# DPA 匹配（返回广告 HTML）
curl -X POST http://localhost:8106/v1/match \
  -d '{"user_id":"u-123","campaign_id":1,"max_products":3}'
```

### 测试

```bash
go test ./... -cover -race
go test ./internal/audience/... -v    # retargeting 测试
go test ./internal/catalog/... -v     # feed 解析测试
```

## 依赖关系

- **上游**：广告主（注册 Feed），adortb-adx（调用 /v1/match 获取渲染结果），用户行为追踪系统（pixel events）
- **下游**：PostgreSQL（商品/活动/事件数据）
- **依赖的库**：`lib/pq`，`prometheus`

## 深入阅读

- 用户商品评分时间衰减：`internal/audience/lookback.go:LookbackWindow.WeightForAge`
- 多受众类型合并：`internal/audience/retargeting.go:MergeAndRank`
- 商品 IN 查询构建（动态 placeholder）：`internal/catalog/product.go:ProductStore.GetByIDs`
- 后台 Feed 更新协程：`cmd/dpa/main.go:runFeedUpdater`
