# bdrill — учебный monorepo: Go Shop API + GitOps

Минимальный пример полного цикла **CI/CD**: Go HTTP API → PostgreSQL → Docker → GitHub Actions (GHCR) → Kubernetes манифесты → **Argo CD auto-sync**.

## Архитектура

```
Клиент (HTTP/JSON)
        │
        ▼
   shop-api (Go)  ──►  PostgreSQL
        │                 ▲
        │                 │ goose migrations
   Deployment/Service   StatefulSet
        │
   Argo CD Application (auto-sync из Git main)
        ▲
        │
 GitHub Actions: test → build image → push ghcr.io → commit нового image tag
```

| Компонент | Назначение |
|-----------|------------|
| `cmd/api` | Точка входа HTTP-сервера |
| `internal/httpapi` | Роуты и handlers |
| `internal/store` | Работа с Postgres (pgx) |
| `migrations/` | SQL-миграции goose |
| `deploy/k8s/` | Namespace `shop`, API, Postgres, Secret/ConfigMap |
| `deploy/argocd/` | Application (+ опционально app-of-apps) |
| `.github/workflows/ci-cd.yml` | CI + push образа + GitOps-коммит |

### HTTP API

| Метод | Путь | Описание |
|-------|------|----------|
| `GET` | `/healthz` | Healthcheck |
| `POST` | `/users` | Создать пользователя (`name`, `email`, `balance`) |
| `GET` | `/users/{id}` | Пользователь и текущий баланс |
| `GET` | `/users/{id}/purchases` | История покупок + сумма потраченного |
| `POST` | `/purchases` | Оформить покупку (`user_id`, `product_id`) — дебет баланса |
| `GET` | `/products` | Список товаров (seed в миграции) |

Покупка выполняется в транзакции: блокировка пользователя → проверка баланса → списание → запись в `purchases`.

### Схема БД

- **users** — `id`, `name`, `email`, `balance` (кредит), `created_at`
- **products** — `id`, `name`, `price`, `created_at`
- **purchases** — `id`, `user_id`, `product_id`, `amount` (дебет), `created_at`

## Локальный запуск

### Вариант A: Docker Compose (рекомендуется)

```bash
docker compose up --build
```

Сервис: http://localhost:8080  
Postgres: `localhost:5432` (user/pass/db: `shop` / `shop` / `shop`)

Миграции накатываются сервисом `migrate` (goose) перед стартом API.

Проверка:

```bash
curl -s http://localhost:8080/healthz
curl -s http://localhost:8080/products | jq
curl -s -X POST http://localhost:8080/users \
  -H 'Content-Type: application/json' \
  -d '{"name":"Alice","email":"alice@example.com","balance":"100.00"}' | jq
curl -s -X POST http://localhost:8080/purchases \
  -H 'Content-Type: application/json' \
  -d '{"user_id":1,"product_id":1}' | jq
curl -s http://localhost:8080/users/1/purchases | jq
```

Остановка:

```bash
docker compose down -v
```

### Вариант B: локально (Go + Postgres)

```bash
# 1. Поднять только БД
docker compose up -d postgres

# 2. Миграции (нужен goose: go install github.com/pressly/goose/v3/cmd/goose@latest)
export DATABASE_URL='postgres://postgres:1234@localhost:5432/shop?sslmode=disable'
make migrate-up

# 3. API
cp .env.example .env
make run
```

Тесты:

```bash
make test
```

## Как устроен CI/CD

Пайплайн описан в [`.github/workflows/ci-cd.yml`](.github/workflows/ci-cd.yml):

1. **CI (на каждый PR и push)**  
   `go vet` → `go test` → `go build`

2. **Docker (только push в `main`)**  
   Multi-stage `Dockerfile` → образ `ghcr.io/<owner>/bdrill:<sha>` (+ тег `main`) → push в GitHub Container Registry

3. **CD / GitOps**  
   Job обновляет `image:` в `deploy/k8s/api-deployment.yaml` и делает commit в `main`.  
   **Argo CD** с `syncPolicy.automated` видит изменение в Git и выкатывает новый Pod.

```
push to main
   → CI green
   → docker push ghcr.io/.../bdrill:abc1234
   → git commit "bump image"
   → Argo CD sync
   → PreSync Job (goose migrate)
   → Deployment rollout
```

Пакет GHCR по умолчанию private; для pull из кластера настройте `imagePullSecrets` или сделайте пакет public.

## Argo CD auto-deploy

1. Установите [Argo CD](https://argo-cd.readthedocs.io/) в кластер.
2. При необходимости поправьте `repoURL` в `deploy/argocd/application.yaml`.
3. Примените Application:

```bash
kubectl apply -f deploy/argocd/application.yaml
```

Либо корневой app-of-apps:

```bash
kubectl apply -f deploy/argocd/app-of-apps.yaml
```

В манифесте включено:

- `automated.prune: true` — удалять ресурсы, исчезнувшие из Git  
- `automated.selfHeal: true` — откатывать ручные правки в кластере  
- PreSync Job `shop-migrate` — миграции до обновления API

После push в `main` (и коммита нового image tag из Actions) деплой идёт **без ручного `kubectl apply`**.

Ручная синхронизация (если нужно):

```bash
argocd app sync shop
# или
kubectl -n argocd get application shop
```

## Структура репозитория

```
.
├── cmd/api/                 # main
├── internal/
│   ├── config/
│   ├── httpapi/
│   ├── models/
│   └── store/
├── migrations/              # goose SQL
├── deploy/
│   ├── k8s/                 # Kubernetes manifests + kustomization
│   └── argocd/              # Argo CD Application
├── .github/workflows/       # CI/CD
├── Dockerfile               # multi-stage
├── docker-compose.yml       # локальная разработка
├── Makefile
└── README.md
```

## Примечания для обучения

- Secret с паролем БД лежит в Git **только как учебный пример**. В проде — Sealed Secrets / External Secrets / Vault.
- Job миграций ставит goose при каждом PreSync — для демо ок, в проде лучше свой образ с бинарём goose.
- Образ в манифесте изначально `ghcr.io/vavas/bdrill:main`; после первого успешного CD-джоба тег станет коротким SHA.
