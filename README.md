# Система аналитики личных трат

Микросервисное приложение для учёта и анализа личных расходов. Пользователь
задаёт лимиты по категориям, вносит траты вручную или CSV-импортом и получает
отчёт с выполнением бюджетов за период. Интерфейс - HTTP API и Google Таблица,
доступ защищён JWT.

## Архитектура

```
  Google Таблица (Apps Script)          curl / scripts/demo.ps1
                 | HTTP + JWT                 | HTTP + JWT
                 +-------------+--------------+
                               |
                    Gateway HTTP :8080
                    JWT, DTO, HTTP/gRPC
                    /                \
              gRPC :50051        gRPC :50052
                  |                  |
              Ledger               Auth
       бюджеты, транзакции,    регистрация, логин,
       отчёты, CSV             JWT (bcrypt)
              |        |             |
         PostgreSQL   Redis     PostgreSQL
           :5432      :6379      (та же БД)
```

Gateway работает на HTTP-порту 8080 и остаётся единственным публичным
сервисом: проверяет JWT, валидирует запросы, вызывает внутренние gRPC-сервисы
и переводит gRPC-ошибки в HTTP-коды. Ledger слушает gRPC-порт 50051 и отвечает
за бюджеты, транзакции, правило лимита, отчёт и импорт-экспорт CSV; его данные
хранятся в PostgreSQL, отчёт кэшируется в Redis. Auth слушает gRPC-порт 50052
и отвечает за регистрацию, логин и выпуск JWT. Контракты gRPC описаны в
`proto/`, сгенерированный Go-код лежит в `contracts/`.

## Структура каталогов

```
cmd/                    gateway, ledger, auth - точки входа сервисов
internal/gateway/api/   маршруты, хендлеры, JWT-middleware, DTO, обработка ошибок
internal/ledger/        domain, service, repository/pg, repository/cached, cache,
                        grpcserver, app - слои Ledger
internal/auth/          domain, repository, service, grpcserver, app - слои Auth
internal/config/        чтение переменных окружения
internal/token/         выпуск и проверка JWT
internal/storage/       подключение к PostgreSQL
contracts/              сгенерированные пакеты protobuf/gRPC
proto/                  исходные .proto-контракты
migrations/             миграции Goose (budgets, expenses, users, user_id)
docker/                 Dockerfile'ы сервисов и контейнера миграций
google-sheets/          Apps Script и шаблон Google Таблицы
docs/                   контракт API, OpenAPI, сценарий демонстрации
scripts/demo.ps1        сквозной сценарий работы с API
docker-compose.yml      db, redis, migrate, ledger, auth, gateway
.env.example            шаблон переменных окружения
Makefile                up/down/test/cover/proto/lint/demo
```

## Быстрый старт: Docker Compose

Требования: Docker Desktop с Compose v2, свободный порт 8080.

```powershell
Copy-Item .env.example .env          # при необходимости смените JWT_SECRET
docker compose up --build -d         # первый запуск: сборка образов и миграции
docker compose ps                    # дождитесь healthy у gateway
curl.exe http://localhost:8080/ping  # {"status":"ok"}
```

Миграции применяются автоматически одноразовым сервисом `migrate`. Миграция
`00004_add_user_scope.sql` добавляет владельца бюджетов и трат; старые строки
без `user_id` удаляются. Логи и остановка:

```bash
docker compose logs -f migrate
docker compose logs -f gateway
docker compose down        # остановить, данные PostgreSQL сохраняются
docker compose down -v     # остановить и удалить данные БД
```

## Конфигурация

Параметры читаются из переменных окружения, шаблон - [`.env.example`](.env.example).

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `DATABASE_URL` | собирается из `DB_*` | подключение к PostgreSQL |
| `REDIS_ADDR` | localhost:6379 | адрес Redis |
| `REDIS_DB`, `REDIS_PASSWORD` | 0, пусто | параметры Redis |
| `REDIS_TIMEOUT` | 200ms | таймаут подключения и одной операции Redis; повторы отключены |
| `METRICS_ADDR` | :9090 | HTTP-адрес `/metrics` со счётчиками кэша |
| `REPORT_CACHE_TTL` | 30s | TTL кэша отчёта и списка бюджетов |
| `CSV_MAX_BYTES` | 5242880 | максимальный размер CSV |
| `CSV_WORKERS` | 4 | воркеры импорта CSV |
| `JWT_SECRET` | обязательна | секрет подписи JWT (одинаковый у Auth и Gateway) |
| `JWT_TTL` | 24h | срок жизни токена |
| `BCRYPT_COST` | 10 | стоимость хеширования пароля |
| `HTTP_ADDR` | :8080 | адрес Gateway |
| `LEDGER_GRPC_LISTEN`, `AUTH_GRPC_LISTEN` | :50051, :50052 | адреса gRPC-серверов |
| `LEDGER_GRPC_ADDR`, `AUTH_GRPC_ADDR` | localhost:50051, localhost:50052 | адреса для Gateway |
| `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASS`, `DB_NAME`, `DB_SSLMODE` | localhost, 5432, postgres, postgres, cashapp, disable | запасной способ собрать DSN |

## HTTP API

| Метод | Путь | Авторизация | Назначение |
|---|---|---|---|
| GET | `/ping` | нет | проверка живости Gateway |
| POST | `/api/auth/register` | нет | регистрация |
| POST | `/api/auth/login` | нет | вход, выпуск JWT |
| GET/POST | `/api/budgets` | Bearer | список / создание-обновление бюджета |
| GET/POST | `/api/transactions` | Bearer | список / добавление транзакции |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | Bearer | отчёт за период |
| GET | `/api/transactions/export.csv` | Bearer | экспорт транзакций в CSV |
| POST | `/api/transactions/import` | Bearer | импорт транзакций из CSV |

Ошибки возвращаются в едином формате `{"error": "..."}`. Коды: `400` -
невалидные данные, `401` - нет или неверный JWT, `404` - объект не найден,
`409` - превышен бюджет или занят email, `413` - слишком большой CSV,
`500` - внутренняя ошибка, `503` - внутренний сервис недоступен.

Контракт API: [`docs/api-contract.md`](docs/api-contract.md),
OpenAPI 3.0.3: [`docs/openapi.yaml`](docs/openapi.yaml).

### Пример: регистрация, логин и защищённый запрос

```bash
BASE=http://localhost:8080

curl -s -X POST $BASE/api/auth/register -H 'Content-Type: application/json' \
  -d '{"email":"user@example.com","password":"secret123"}'

TOKEN=$(curl -s -X POST $BASE/api/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"user@example.com","password":"secret123"}' | jq -r .token)

curl -s -X POST $BASE/api/budgets \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"category":"Food","limit":5000,"period":"month"}'

curl -s -X POST $BASE/api/transactions \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"amount":1000,"category":"Food","description":"Lunch","date":"2026-10-10"}'

curl -s "$BASE/api/reports/summary?from=2026-10-01&to=2026-10-31" \
  -H "Authorization: Bearer $TOKEN"
```

При превышении лимита `POST /api/transactions` возвращает `409
{"error":"budget exceeded"}`, транзакция не сохраняется.

## CSV: импорт и экспорт

`GET /api/transactions/export.csv` отдаёт `text/csv` с колонками
`id,date,amount,category,description` (дата `YYYY-MM-DD`).

`POST /api/transactions/import` принимает CSV в multipart-поле `file` или
телом `text/csv`. Обязательны колонки `date`, `amount`, `category`;
`description` необязательна. Строки с ошибками не сохраняются, импорт
продолжается, ответ содержит номера строк:

```json
{"imported": 4, "failed": 1, "errors": [{"line": 6, "message": "budget exceeded"}]}
```

## Redis-кэш отчёта и бюджетов

Данные Ledger принадлежат пользователю: Gateway передаёт `x-user-id` из JWT
в gRPC-metadata, Ledger кладёт его в контекст запроса. Все SQL-запросы и ключи
кэша учитывают `user_id`, поэтому пользователи не видят чужие траты, бюджеты
и отчёты.

- Список бюджетов: ключ `budgets:all:<user_id>:<version>`, TTL
  `REPORT_CACHE_TTL` (30s).
- Отчёт: ключ `report:summary:<user_id>:<version>:<from>:<to>`, TTL
  `REPORT_CACHE_TTL`. Версия хранится в `cache:version:<user_id>` и
  увеличивается атомарным `INCR` после новой траты, успешного импорта CSV и
  изменения бюджета. Следующий отчёт и список бюджетов считаются заново и
  пишутся под новым ключом; старые ключи доистекают по TTL. `SCAN`/`KEYS` и
  удаление ключей не используются, поэтому гонка cache-aside не оставляет
  старый список бюджетов.
- Инвалидация выполняется после успешной записи в PostgreSQL. Если `INCR`
  не прошёл, ошибка учитывается и логируется, а старые ключи живут не дольше TTL.
- Redis - оптимизация: у go-redis по умолчанию DialTimeout 5s, Read/WriteTimeout
  3s и 3 повтора. Здесь таймаут подключения и каждой операции 200 мс
  (`REDIS_TIMEOUT`), `MaxRetries` отключён, `ContextTimeoutEnabled` включён.
  Если Redis недоступен или завис, запрос не падает: отчёт считается
  в PostgreSQL, а ошибка кэша логируется и учитывается в метриках.
- Проверка бюджета атомарна: `Add` в PostgreSQL блокирует строку бюджета
  через `SELECT ... FOR UPDATE`, считает сумму и вставляет трату в одной
  транзакции. Параллельные запросы и импорт не могут вместе превысить лимит.
- Счётчики кэша отдаются на `http://<ledger>:9090/metrics`
  (`METRICS_ADDR`): `ledger_cache_hits_total`, `ledger_cache_misses_total`,
  `ledger_cache_read_errors_total`, `ledger_cache_write_errors_total`,
  `ledger_cache_invalidation_errors_total`. В compose:
  `docker compose exec ledger wget -qO- http://127.0.0.1:9090/metrics`.

В логах Ledger:

```
Cache miss: report:summary:3:2:2026-10-01:2026-10-31
Cache set: report:summary:3:2:2026-10-01:2026-10-31 (TTL: 30s)
Cache hit: report:summary:3:2:2026-10-01:2026-10-31
Cache invalidation error: cache:version:3: ...
```

## Google Таблица

- Пример таблицы: https://docs.google.com/spreadsheets/d/1A7Stz9UXGHXoENXi0JmV9Ij4YIN7Cpfhx2DvnYyr2Z8/edit?usp=sharing
- Скриншоты сценария: [`docs/demo`](docs/demo) - подключение, отправка данных, лог и отчёт.
- Apps Script: [`google-sheets/Code.gs`](google-sheets/Code.gs) - меню
  «Финансы», вход, отправка бюджетов и транзакций, импорт CSV, отчёт.
- Манифест: [`google-sheets/appsscript.json`](google-sheets/appsscript.json).
- Шаблон таблицы: [`google-sheets/MIPT_Finance_Template.xlsx`](google-sheets/MIPT_Finance_Template.xlsx) -
  листы «Инструкция», «Транзакции», «Бюджеты», «Настройки», «Отчёт», «Лог».
- Инструкция по подключению: [`google-sheets/README.md`](google-sheets/README.md).

Порядок подключения: загрузить шаблон в Google Drive и открыть как Google
Таблицу, затем **Расширения, Apps Script, Code.gs** (и манифест), в меню
**«Финансы»** указать `API_BASE_URL`, `EMAIL`, `PASSWORD`, выполнить «Войти»,
затем «Отправить бюджеты», «Отправить транзакции», «Обновить отчёт».
`API_BASE_URL` должен быть публичным HTTPS-адресом Gateway.

## Демонстрация

Пошаговый сценарий «внёс данные в таблицу и получил отчёт» -
в [`docs/DEMO.md`](docs/DEMO.md). Автоматическая проверка HTTP-сценария:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\demo.ps1
```

## Тесты

```bash
go test ./... -count=1
go test ./internal/... -coverprofile=cover.out -covermode=atomic
```

Юнит-тесты не требуют базы данных. Интеграционный тест
`internal/ledger/app/app_integration_test.go` запускается при заданном
`DATABASE_URL` и проверяет PostgreSQL, изоляцию пользователей и атомарность
лимита при параллельных тратах. Тесты кэша с настоящим Redis находятся в
`internal/ledger/repository/cached/redis_integration_test.go` и используют
Testcontainers (`redis:7-alpine`); без запущенного Docker они пропускаются.
Тесты недоступного и зависшего Redis не требуют Docker и проверяют таймауты.
Профиль покрытия - [`cover.out`](cover.out).
