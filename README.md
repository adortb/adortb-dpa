# adortb-dpa

> adortb 平台的动态产品广告（DPA）服务，基于用户浏览/加购/购买行为进行 retargeting，自动同步商品 Feed，实时渲染个性化商品广告。

## 架构定位

```
┌─────────────────────────────────────────────────────────────────┐
│                      adortb 平台整体架构                         │
│                                                                  │
│  电商/零售广告主                                                 │
│       │ 上传商品 Feed（URL）                                    │
│       ▼                                                         │
│  ★ adortb-dpa (DPA Service)                                    │
│       │                                                         │
│  ┌────┼─────────────────────────────────────────────┐           │
│  │    ▼                                             │           │
│  │  [Pixel Collector]   用户行为事件收集              │           │
│  │       ↓                                          │           │
│  │  [RetargetingEngine] 受众分类 + 商品评分           │           │
│  │       ↓                                          │           │
│  │  [Catalog]           Feed 同步 + 商品管理          │           │
│  │       ↓                                          │           │
│  │  [DPAMatcher]        bid request → 渲染广告        │           │
│  │       ↓                                          │           │
│  │  [TemplateRenderer]  Single/Carousel 广告渲染      │           │
│  └─────────────────────────────────────────────────┘           │
│                                                                  │
│       PostgreSQL（商品/活动/事件数据）                           │
└─────────────────────────────────────────────────────────────────┘
```

DPA 服务是平台中**商品 retargeting 广告**的核心，周期性同步商品 Feed，根据用户行为打分，在竞拍时实时渲染个性化商品广告。

## 目录结构

```
adortb-dpa/
├── go.mod                          # Go 1.25.3，依赖 lib/pq、prometheus
├── cmd/dpa/
│   └── main.go                     # 主程序：组件初始化、后台 Feed 更新（端口 8106）
├── migrations/                     # PostgreSQL 迁移 SQL
└── internal/
    ├── api/
    │   └── handler.go              # HTTP 路由：feeds/products/pixel/match/templates
    ├── catalog/
    │   ├── product.go              # Product 模型 + ProductStore（批量 Upsert）
    │   ├── feed.go                 # Feed 模型（URL/格式/同步状态）
    │   └── updater.go              # 周期性 Feed 抓取与解析（每 5 分钟）
    ├── audience/
    │   ├── retargeting.go          # RetargetingEngine（viewers/cart_abandoners/recent_purchasers）
    │   └── lookback.go             # 回看窗口（LookbackWindow/WeightForAge）
    ├── auction/
    │   └── dpa_matcher.go          # DPAMatcher：bid → retargeting → catalog → render
    ├── template/
    │   ├── renderer.go             # 广告渲染器（Single Banner / Carousel）
    │   └── preview.go              # 模板预览接口
    ├── pixel/
    │   ├── event_collector.go      # 像素事件收集（view/add_to_cart/purchase）
    │   └── user_products.go        # 用户商品行为存储
    ├── client/
    │   └── client.go               # Go 客户端
    └── metrics/
        └── metrics.go              # Prometheus 指标
```

## 快速开始

### 环境要求

- Go 1.25.3
- PostgreSQL

```bash
export PATH="$HOME/.goenv/versions/1.25.3/bin:$PATH"
```

### 运行服务

```bash
cd adortb-dpa

export DATABASE_URL="postgres://postgres:postgres@localhost:5432/adortb_dpa?sslmode=disable"
export LISTEN_ADDR=":8106"

go run cmd/dpa/main.go
```

### 运行测试

```bash
go test ./... -cover -race
```

## HTTP API

### 商品 Feed

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/v1/feeds` | 注册商品 Feed（URL + 格式） |
| GET | `/v1/feeds` | 列出所有 Feed |
| POST | `/v1/feeds/{id}/sync` | 触发立即同步 |

### 商品查询

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/v1/feeds/{feed_id}/products` | 分页查询商品（limit/offset） |

### 像素事件

#### POST /v1/pixel/event — 上报用户行为

```json
{
  "user_id": "u-123",
  "product_id": "sku-456",
  "event_type": "add_to_cart",
  "feed_id": 1
}
```

事件类型：`view` / `add_to_cart` / `purchase`

### DPA 匹配（广告渲染）

#### POST /v1/match — 执行 retargeting 匹配

```json
{
  "user_id": "u-123",
  "campaign_id": 42,
  "max_products": 3
}
```

**响应**：

```json
{
  "ad_markup": "<div class='carousel'>...</div>",
  "products_used": ["sku-456", "sku-789"],
  "render_time_ms": 12
}
```

## 配置说明

| 环境变量 | 默认值 | 说明 |
|---------|--------|------|
| `DATABASE_URL` | `postgres://...` | PostgreSQL 连接串 |
| `LISTEN_ADDR` | `:8106` | 监听地址 |

## 核心概念

### Retargeting 受众类型

| 类型 | 说明 | 评分权重 |
|------|------|---------|
| `viewers` | 浏览过但未购买 | 基础分 |
| `cart_abandoners` | 加购未购买 | 基础分 × 1.5 |
| `recent_purchasers` | 最近购买（交叉销售） | 基础分 |

评分公式：根据 `LookbackWindow.WeightForAge(age)` 对事件新鲜度加权，近期行为得分更高。

### DPA 匹配流程

```
bid request → 加载活动配置 → 查询用户 retargeting 商品
    → 按分数排序取 top N → 从 catalog 加载商品详情
    → 加载模板 → RenderSingle / RenderCarousel → 返回 ad_markup
```

### Feed 同步

`catalog.Updater` 每 5 分钟运行一次，抓取商品 Feed URL，解析 CSV/JSON 格式，批量 Upsert 到 `products_dpa` 表（ON CONFLICT 幂等）。

## 相关项目

| 项目 | 说明 |
|------|------|
| [adortb-adx](https://github.com/adortb/adortb-adx) | 广告竞价引擎 |
| [adortb-dco](https://github.com/adortb/adortb-dco) | 动态创意优化（非商品场景） |
| [adortb-infra](https://github.com/adortb/adortb-infra) | 基础设施 |
