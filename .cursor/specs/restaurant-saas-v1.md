# Спецификация: Restaurant SaaS v1 (spec-driven development)

| Поле | Значение |
|---|---|
| **Статус** | Draft / design-only — без реализации кода |
| **Проект** | bdrill |
| **Источники** | Architecture plan `restaurant_saas_architecture_bf87ac53.plan.md`; уточнения по Kafka и визуальные flows из `restaurant_saas_architecture_42d8a7ce.plan.md` |
| **Язык** | Русский + English technical terms |
| **Стиль API** | Go HTTP handlers, JSON `snake_case` (как существующий shop-api) |

---

## 1. Overview

Платформа доставки еды для **worldwide restaurant chain**: клиент заказывает через единый **API gateway**, бренд/franchise определяется по `Host`, пользователь — по **GVT** (JWT).

**Регионы:** Europe (`eu`), LatAm (`latam`), Asia (`asia`). У каждого региона своё пространство shard’ов БД и (опционально) отдельный Kafka-кластер / prefixed topics.

**Цели v1 (design):**

- Сохранить **gateway** и **auth-service**.
- Заменить домен shop (products/purchases) на **restaurant / order / delivery** + supporting services.
- ID сущностей **шардируются по ресторану** (region + restaurant embedded в ID).
- Межсервисные события — **Apache Kafka**, partition key = `restaurant_id`.

---

## 2. Services

### 2.1 Keep (текущий репозиторий)

| Service | Назначение |
|---|---|
| **gateway** | Единая точка входа: tenant из `Host`, проверка GVT, маршрутизация по path prefix, заголовки `X-Tenant-ID`, `X-User-ID`, `Authorization` |
| **auth-service** | Регистрация / логин / `GET /me`, выдача и проверка GVT (`iss=bdrill-auth`) |

Маршруты gateway (sketch):

- `/auth/*` → auth-service  
- `/restaurants/*` → restaurant-service  
- `/menus/*` → menu-service  
- `/orders/*` → order-service  
- `/delivery/*` → delivery-service  
- `/payments/*` → payments-service  

Все non-auth маршруты: Bearer GVT + известный Host → tenant (brand/franchise).

### 2.2 Core (заменяют shop-api)

| Service | Назначение |
|---|---|
| **restaurant-service** | Локации, часы работы, кухни (cuisines), принадлежность к региону; рестораны в Europe / LatAm / Asia |
| **order-service** | Жизненный цикл заказа (FSM), позиции, fulfillment delivery/pickup |
| **delivery-service** | Курьеры, зоны, ETA, tracking |

### 2.3 Supporting services (обоснование в одну строку)

| Service | Почему нужен |
|---|---|
| **menu-service** (catalog) | Меню часто меняется и локализуется; не раздувать restaurant core (локации/часы). |
| **pricing-service** | Налоги, surge, delivery fee, FX/промо зависят от региона; не смешивать с записью order. |
| **payments-service** | Изоляция PCI/провайдеров (Stripe/Adyen per region); authorize/capture/refund вне order FSM. |
| **notification-service** | Push/SMS/email по событиям order+delivery без связки продюсеров с каналами. |
| **inventory-service** | 86 / лимиты стока на ресторан; проверка availability до confirm. |
| **geo-service** | Geocode, distance, ETA, проверка зоны — общее для поиска ресторанов и delivery. |

---

## 3. ID / sharding scheme

**Цель:** заказы и доставки одного ресторана попадают в один DB shard и в одну Kafka partition.

### 3.1 Bit layout (`uint64`, предпочтительно для PK)

```
63     60 59    50 49              20 19                0
[ region ][ shard ][ restaurant_local ][ entity_counter ]
  4 bits    10 bit      30 bits              20 bits
```

| Поле | Bits | Значения |
|---|---|---|
| `region` | 4 | `1=eu`, `2=latam`, `3=asia` (`0` reserved) |
| `shard` | 10 | 0–1023 **внутри региона** (отдельное пространство на регион) |
| `restaurant_local` | 30 | порядковый номер ресторана в регионе |
| `entity_counter` | 20 | monotonic counter на ресторан (~1M до rotate) |

**Производные ID:**

- `restaurant_id` = region|shard|restaurant_local|**counter=0**
- `order_id` / `delivery_id` / `menu_item_id` = тот же region|shard|restaurant_local + counter ≠ 0

**Извлечение shard:**

```text
region    = id >> 60
shard_id  = (id >> 20) & 0x3FF
→ DSN food_{region}_s{shard}
```

Hash для шардирования **не используется** — locality из битов ID.

### 3.2 Строковый вид (логи / ops)

```text
{region}_{restaurant_local}_{entity_type}_{counter}
eu_1842_rst_0
eu_1842_ord_918233
eu_1842_dlv_918233
```

### 3.3 JSON wire format

ID в API — **decimal string** `uint64` (избежать потери точности в JS):

```json
{ "restaurant_id": "1268213655063093248", "order_id": "..." }
```

Сервисы обязаны проверять, что `order_id` / `delivery_id` разделяют prefix region|shard|restaurant_local с `restaurant_id`.

### 3.4 Multi-region

- Region в старших битах ID.  
- Shard spaces **изолированы по регионам** (EU shard 5 ≠ Asia shard 5).  
- `X-Tenant-ID` (Host) = brand; **geo-cell** задаёт `restaurant_id`.  
- Gateway может выставлять `X-Shard-Key: {region}:{shard}` после парсинга path/body ID.

---

## 4. Kafka event bus

**Выбор:** Apache Kafka (не NATS). Причины: key-based partitioning, ordering внутри partition, replay, consumer groups.

**Partition key** для всех domain-топиков: `restaurant_id` (decimal string).

### 4.1 Topics

| Topic | Producer | Consumers | Partition key | Пример полей payload |
|---|---|---|---|---|
| `orders.events` | order-service | delivery-service, notification-service, payments-service, inventory-service, order-service | `restaurant_id` | `event_id`, `event_type`, `occurred_at`, `tenant_id`, `region`, `restaurant_id`, `order_id`, `user_id`, `status`, `item_ids[]`, `total`, `currency` |
| `delivery.events` | delivery-service | order-service, notification-service, payments-service | `restaurant_id` | `event_id`, `event_type`, `occurred_at`, `tenant_id`, `region`, `restaurant_id`, `order_id`, `delivery_id`, `courier_id`, `status`, `eta_seconds` |
| `payments.events` | payments-service | order-service, notification-service | `restaurant_id` | `event_id`, `event_type`, `occurred_at`, `tenant_id`, `restaurant_id`, `order_id`, `payment_id`, `amount`, `currency` |
| `inventory.events` | inventory-service | order-service (, notifications optional) | `restaurant_id` | `event_id`, `event_type`, `occurred_at`, `restaurant_id`, `order_id`, `menu_item_id`, `quantity` |

Опционально per-region: `{region}.orders.events` (например `eu.orders.events`) при отдельных кластерах.

### 4.2 Envelope (JSON snake_case)

```json
{
  "event_id": "01J...",
  "event_type": "OrderCreated",
  "occurred_at": "2026-12-18T21:00:00Z",
  "tenant_id": "brand-acme",
  "region": "eu",
  "restaurant_id": "1268213655063093248",
  "order_id": "...",
  "delivery_id": null,
  "payload": {}
}
```

### 4.3 Consumer groups

| Group id | Service | Topics | Роль |
|---|---|---|---|
| `order-service` | order | `payments.events`, `delivery.events` | FSM по оплате; mirror статусов delivery |
| `delivery-service` | delivery | `orders.events` | На `ready` — создать/назначить delivery |
| `notification-service` | notifications | `orders.events`, `delivery.events`, `payments.events` | Push/SMS/email, без владения FSM |
| `payments-service` | payments | `orders.events`, `delivery.events` | Capture на delivered; void/refund на cancel/fail |
| `inventory-service` | inventory | `orders.events` | Release hold на cancel; finalize на confirm |

### 4.4 Gateway и Kafka

**gateway не публикует и не потребляет Kafka** — только sync HTTP к upstream-сервисам. Handoff order → delivery предпочтительно через `orders.events` (`ready` / `OrderCreated` по политике FSM); HTTP `POST /deliveries` — для ops/replay.

---

## 5. API surface per service

Стиль: Go `net/http` ServeMux, JSON `snake_case`, ошибки `{ "error": "..." }`.

### 5.1 auth-service (существующий)

| Method | Path | Request / notes | Response |
|---|---|---|---|
| `POST` | `/register` | `email`, `password` | `201` `token`, `token_type`, `user` |
| `POST` | `/login` | `email`, `password` | `200` `token`, `token_type`, `user` |
| `GET` | `/me` | `Authorization: Bearer` | `user` |
| `GET` | `/healthz` | — | `status` |

Через gateway: `/auth/register`, `/auth/login`, `/auth/me`.

### 5.2 restaurant-service

| Method | Path | Request / query | Response (sketch) |
|---|---|---|---|
| `GET` | `/restaurants` | `region`, `city`, `cuisine`, `lat`, `lng`, `radius_m` | `[{ restaurant_id, name, region, cuisines, geo, ... }]` |
| `GET` | `/restaurants/{restaurant_id}` | — | restaurant object |
| `POST` | `/restaurants` (ops) | `name`, `region`, `country_code`, `timezone`, `cuisines[]`, `address`, `geo` | `201` restaurant |
| `PATCH` | `/restaurants/{restaurant_id}/hours` | `weekday`, `open_local`, `close_local` | hours |
| `GET` | `/restaurants/{restaurant_id}/status` | — | `is_open`, `accepting_orders` |

### 5.3 order-service

| Method | Path | Request | Response |
|---|---|---|---|
| `POST` | `/orders` | `restaurant_id`, `items[{ menu_item_id, quantity, modifiers[] }]`, `fulfillment` (`delivery`\|`pickup`), `dropoff` | `201` order (`order_id`, `status=placed`, …) |
| `GET` | `/orders/{order_id}` | — | order |
| `GET` | `/orders` | `restaurant_id`, `user_id`, `status` | list |
| `POST` | `/orders/{order_id}/confirm` | — | order |
| `POST` | `/orders/{order_id}/prepare` | — | order |
| `POST` | `/orders/{order_id}/ready` | — | order (+ Kafka event) |
| `POST` | `/orders/{order_id}/cancel` | — | order |
| `POST` | `/orders/{order_id}/assign_delivery` | ops/legacy HTTP handoff | delivery stub / accepted |

### 5.4 delivery-service

| Method | Path | Request | Response |
|---|---|---|---|
| `POST` | `/deliveries` | `order_id`, `restaurant_id`, `pickup`, `dropoff` | `201` delivery |
| `GET` | `/deliveries/{delivery_id}` | — | delivery |
| `POST` | `/deliveries/{delivery_id}/assign` | `courier_id` optional (auto) | delivery |
| `PATCH` | `/deliveries/{delivery_id}/status` | `status`: `picked_up`\|`en_route`\|`delivered`\|`failed` | delivery |
| `GET` | `/deliveries/{delivery_id}/tracking` | — | `lat`, `lng`, `eta_seconds` |
| `GET`/`PUT` | `/zones` | `restaurant_id`, polygon + fee rules | zones |

### 5.5 Supporting (sketch)

- **menu:** `GET/PUT /restaurants/{restaurant_id}/menus`, `GET /menu_items/{menu_item_id}`  
- **pricing:** `POST /quotes` → `subtotal`, `tax`, `delivery_fee`, `total`, `currency`  
- **payments:** `POST /payments/intents`, `POST /payments/{id}/capture`, `POST /payments/webhooks/{provider}`  
- **notifications:** internal `POST /notifications/send` (`topic`, `user_id`, `payload`)  
- **inventory:** `GET /restaurants/{restaurant_id}/availability`, `POST /reservations`  
- **geo:** `POST /geo/distance`, `POST /geo/eta`, `POST /geo/contains`

---

## 6. Order lifecycle state machine

```text
placed → confirmed → preparing → ready → out_for_delivery → delivered
                                                            ↘ cancelled (из early states)
```

| State | Кто переводит | Типичный триггер |
|---|---|---|
| `placed` | order-service | `POST /orders` после quote + reserve |
| `confirmed` | order-service | payment `authorized` (Kafka) или явный confirm |
| `preparing` | order-service / kitchen ops | `POST .../prepare` |
| `ready` | order-service | `POST .../ready` → Kafka → delivery |
| `out_for_delivery` | order mirror | consume `delivery.events` |
| `delivered` | order mirror | consume delivery delivered + payment capture |
| `cancelled` | order-service | cancel до pickup; inventory release; payment void |

**Инварианты:**

- Order владеет order-FSM; delivery владеет courier-FSM.  
- Все ID одного заказа делят `region|shard|restaurant_local`.  
- Cancel до pickup курьера: order cancelled + inventory release + payment void; после pickup — fail/return path у delivery.

---

## 7. Data flow (HTTP sync + Kafka async)

### 7.1 «Buy pizza» (упрощённый happy path)

```mermaid
sequenceDiagram
  participant Client
  participant Gateway
  participant Auth
  participant Order as OrderService
  participant Restaurant as RestaurantService
  participant Pricing as PricingService
  participant OrderDB as OrderDB
  participant Kafka
  participant Delivery as DeliveryService
  participant Notify as Notifications

  Client->>Gateway: POST /orders Bearer GVT
  Gateway->>Auth: HTTP validate / JWT verify
  Auth-->>Gateway: user_id ok
  Gateway->>Order: HTTP POST /orders headers
  Order->>Restaurant: HTTP menu lookup
  Restaurant-->>Order: menu_item
  Order->>Pricing: HTTP POST /quotes
  Pricing-->>Order: totals
  Order->>OrderDB: write placed
  Order->>Kafka: orders.events OrderCreated key=restaurant_id
  Kafka-->>Delivery: consume group=delivery-service
  Delivery->>Delivery: assign courier
  Delivery->>Kafka: delivery.events DeliveryAssigned key=restaurant_id
  Kafka-->>Notify: consume group=notification-service
  Notify-->>Client: push
```

### 7.2 Полный place → prepare → deliver (design)

1. Client → Gateway (`Host` + GVT).  
2. Sync: restaurant open? → menu → inventory reserve → pricing quote → payment intent → `POST /orders` (`placed`).  
3. Async: `orders.events` → notifications; `payments.events` `authorized` → order `confirmed`.  
4. Kitchen: `preparing` → `ready`; produce `orders.events`.  
5. Delivery consumes `ready` → create delivery → geo/zone/ETA → assign → `delivery.events` → order mirrors `out_for_delivery`.  
6. Delivered → order `delivered` → payments capture → notifications.

Gateway **не** пишет в Kafka.

---

## 8. What stays vs what gets replaced

| Остаётся | Заменяется / удаляется | Эволюционирует |
|---|---|---|
| `cmd/gateway`, `internal/gateway`, `Dockerfile.gateway` | `cmd/api` shop-api, `internal/httpapi`, `internal/store`, `internal/models` (products/purchases) | Gateway: много upstream URL вместо одного `SHOP_API_URL` |
| `cmd/auth`, `internal/authservice`, `internal/gvt` | Shop `POST /purchases`, `GET /products`, credit-balance shop users | Auth = identity; customer profile food — позже |
| K8s gateway/auth, Argo app-of-apps pattern | `api-deployment.yaml` как единственное приложение | Deployments на каждый domain service; CI matrix образов |
| Postgres + goose, GHCR multi-arch CI | Единая схема `users/products/purchases` как SoR | Per-region sharded DB; `migrations/auth` сохранить; shop migrations вывести |
| Tenant Host map (`saas-config`) | Tenant = «один shop» | Tenant = brand; `restaurant_id` несёт region/shard |

**Non-goals этой спецификации:** реализация кода, DDL сверх ID rules, HPA/Ingress production setup.

---

## 9. Open questions / TBD

1. **Menu ownership:** ~~меню в restaurant-service vs обязательный отдельный menu-service в MVP?~~ **RESOLVED (2026-12-18):** отдельный **menu-service**; restaurant-service держит только стабильные данные (location, hours, region, cuisine); menu, prices и stop-list — в menu-service со своим cache (частые изменения + независимое read scaling; Uber Eats Menu API, DoorDash catalog, microservices.io).  

2. **Payment timing:** ~~authorize at `placed` или только перед `confirmed`?~~ **RESOLVED (2026-12-18):** authorize (hold / pre-auth) at `placed`; capture при restaurant `confirmed`; void hold при cancel / reject / timeout (Uber Eats, DoorDash, system-design saga guidance).  

3. **Kafka / deployment topology:** ~~один global cluster с region в ключе vs отдельные кластеры / `{region}.*.events`?~~ **RESOLVED (2026-12-18):** один **global cluster** (single Kubernetes cluster) на все регионы (Europe / LatAm / Asia); логическая изоляция через data sharding по `restaurant_id` (+ region в ID), Kafka partitions и DB shards дают per-region locality без отдельных физ. кластеров.  

4. **Idempotency:** ~~ключи для `POST /orders` и Kafka `event_id` (ULID?) — единый стандарт?~~ **RESOLVED (2026-12-18):** Stripe-style — клиент шлёт header `Idempotency-Key` (ULID) на `POST /orders`; ключ в Redis TTL 24h; retry с тем же ключом → исходный response без дубля order; тот же ключ → Kafka `event_id` в `OrderCreated` для dedup consumers.  

5. **Courier model:** ~~in-house fleet vs 3PL per region; влияет ли на delivery ID scheme?~~ **RESOLVED (2026-12-18):** старт с **in-house** fleet (свои курьеры, свой routing app, контролируемый SLA) в 2–3 dense cities; **3PL** (Stuart, Uber Direct, Wolt Drive, Glovo On-Demand, Stava, DeliGoo) — позже per region при низкой плотности заказов; **delivery ID scheme без изменений** (`restaurant_id` sharding) — courier assignment атрибут delivery entity, не часть ID.  

6. **Tenant vs restaurant:** ~~один Host = один brand с многими `restaurant_id`, или white-label per franchise Host?~~ **RESOLVED (2026-12-18):** **один Host = один brand**, many `restaurant_id` (single-tenant brand model); restaurant IDs shard within the shared host — не white-label per franchise Host.  

7. **Cutover namespace:** ~~сразу `food` или временно оставить K8s namespace `shop`?~~ **RESOLVED (2026-12-18):** сразу namespace **`food`**; временно `shop` не оставляем.  

8. **Counter overflow:** ~~политика rotate `entity_counter` (20 bit) и совместимость со старыми ID.~~ **RESOLVED (2026-12-18):** отказываемся от fixed 20-bit sequential counter; **Stripe-style** prefixed ULID IDs per entity (`ord_`, `rst_`, `del_`); `restaurant_id` + region остаются embedded для sharding; длина растёт со временем — без rotate/overflow; старые ID валидны indefinitely.  

9. **Gateway JWT:** ~~только локальная проверка GVT (как сейчас) или обязательный round-trip `GET /me` на каждый запрос?~~ **RESOLVED (2026-12-18):** только **локальная** GVT signature validation в gateway; без round-trip к auth на каждый запрос; без revocation list пока; существующий GVT mechanism as-is.  

10. **Outbox:** ~~transactional outbox в order-service для at-least-once в Kafka — обязателен в v1?~~ **RESOLVED (2026-12-18):** **да** — transactional outbox обязателен в order-service v1; Kafka **at-least-once** (offset после consumer ack; duplicates на retry); dedup через `Idempotency-Key` / `event_id` (ULID, TBD #4); outbox table + order row в одной DB transaction → relay publish — без dual-write.

---

*Конец спецификации restaurant-saas-v1. Реализация — только после явного approve / execute.*
