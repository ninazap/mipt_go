# Система аналитики личных трат

Микросервисное приложение для учёта личных расходов: лимиты по категориям,
траты вручную или CSV-импортом, отчёт с выполнением бюджетов за период.
Интерфейс - HTTP API и Google Таблица, доступ защищён JWT.

## Архитектура

Gateway (`:8080`, HTTP, JWT) вызывается извне и обращается по gRPC к Ledger
(`:50051`: бюджеты, траты, отчёт, CSV) и Auth (`:50052`: регистрация, логин,
выпуск JWT). Ledger хранит данные в PostgreSQL и кэширует их в Redis; Auth
использует PostgreSQL. Контракты gRPC - в `proto/`, сгенерированный код - в
`contracts/`. Код сервисов - в `cmd/` и `internal/`, миграции Goose - в
`migrations/`, документация - в `docs/`, Apps Script и шаблон - в
`google-sheets/`, сквозной сценарий - в `scripts/demo.ps1`.

## Быстрый старт

Нужны Docker Desktop с Compose v2 и свободный порт 8080.

```powershell
Copy-Item .env.example .env          # при необходимости смените JWT_SECRET
docker compose up --build -d
curl.exe http://localhost:8080/ping  # {"status":"ok"}
```

Миграции применяет одноразовый сервис `migrate`; миграция `00004` добавляет
`user_id` и удаляет старые строки без владельца. Остановка:
`docker compose down` (данные сохраняются) или `docker compose down -v`
(с удалением данных).

## Конфигурация

Переменные окружения, шаблон - [`.env.example`](.env.example).

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `DATABASE_URL` или `DB_*` | localhost, 5432, postgres, postgres, cashapp, disable | PostgreSQL |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD` | localhost:6379, 0, пусто | Redis |
| `REDIS_TIMEOUT` | 200ms | таймаут операции Redis, повторы отключены |
| `REPORT_CACHE_TTL`, `METRICS_ADDR` | 30s, :9090 | TTL кэша, HTTP `/metrics` |
| `JWT_SECRET`, `JWT_TTL`, `BCRYPT_COST` | обязательна, 24h, 10 | JWT и пароли |
| `HTTP_ADDR`, `LEDGER_GRPC_LISTEN`, `AUTH_GRPC_LISTEN` | :8080, :50051, :50052 | адреса сервисов |
| `LEDGER_GRPC_ADDR`, `AUTH_GRPC_ADDR` | localhost:50051, localhost:50052 | адреса для Gateway |
| `CSV_MAX_BYTES`, `CSV_WORKERS` | 5242880, 4 | лимит и воркеры CSV |

## HTTP API

| Метод | Путь | Авторизация | Назначение |
|---|---|---|---|
| GET | `/ping` | нет | проверка живости Gateway |
| POST | `/api/auth/register`, `/api/auth/login` | нет | регистрация, вход и JWT |
| GET/POST | `/api/budgets` | Bearer | список / создание-обновление бюджета |
| GET/POST | `/api/transactions` | Bearer | список / добавление траты |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | Bearer | отчёт за период |
| GET | `/api/transactions/export.csv` | Bearer | экспорт CSV |
| POST | `/api/transactions/import` | Bearer | импорт CSV |

Ошибки - `{"error": "..."}`; коды `400`, `401`, `404`, `409` (бюджет или
занятый email), `413`, `500`, `503`. Контракт: [`docs/api-contract.md`](docs/api-contract.md),
OpenAPI: [`docs/openapi.yaml`](docs/openapi.yaml).

CSV-экспорт отдаёт `text/csv` с колонками `id,date,amount,category,description`.
Импорт принимает multipart-поле `file` или `text/csv`; обязательны `date`,
`amount`, `category`. Ошибочные строки не сохраняются, ответ содержит их
номера: `{"imported":4,"failed":1,"errors":[{"line":6,"message":"budget exceeded"}]}`.

## Redis, лимиты и пользователи

Бюджеты, траты и отчёты принадлежат пользователю из JWT: Gateway передаёт
`x-user-id` в gRPC-metadata, Ledger учитывает владельца в SQL и ключах кэша.
Лимит бюджета проверяется атомарно в PostgreSQL-транзакции с блокировкой
строки бюджета.

Redis кэширует отчёт (`report:summary:<uid>:<version>:<from>:<to>`) и список
бюджетов (`budgets:all:<uid>:<version>`) с TTL `REPORT_CACHE_TTL`. Версия
`cache:version:<uid>` растёт через `INCR` после траты, импорта (один раз на
файл) и изменения бюджета. Redis необязателен: при его недоступности запрос обслуживает
PostgreSQL. Счётчики hit, miss, read/write errors и ошибок инвалидации -
на `METRICS_ADDR` (`/metrics`); в compose:
`docker compose exec ledger wget -qO- http://127.0.0.1:9090/metrics`.

## Google Таблица

- Пример: https://docs.google.com/spreadsheets/d/1A7Stz9UXGHXoENXi0JmV9Ij4YIN7Cpfhx2DvnYyr2Z8/edit?usp=sharing
- Скриншоты сценария: [`docs/demo`](docs/demo).
- Apps Script, манифест и шаблон: [`google-sheets/`](google-sheets/), инструкция - [`google-sheets/README.md`](google-sheets/README.md).

Подключение: загрузить шаблон в Google Drive и открыть как Google Таблицу,
вставить `Code.gs` и `appsscript.json` через «Расширения, Apps Script», в меню
«Финансы» указать `API_BASE_URL` (публичный HTTPS Gateway), `EMAIL`, `PASSWORD`,
выполнить «Войти», затем отправку бюджетов, трат и отчёт.

## Демонстрация и тесты

Сценарий «внёс данные в таблицу и получил отчёт» - в [`docs/DEMO.md`](docs/DEMO.md),
автопроверка API - `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\demo.ps1`.

```bash
go test ./... -count=1
go test ./internal/... -coverprofile=cover.out -covermode=atomic
```

Интеграционный тест PostgreSQL включается при `DATABASE_URL`; тесты Redis с
Testcontainers (`redis:7-alpine`) требуют Docker; тесты таймаутов работают без
Docker. Профиль покрытия - [`cover.out`](cover.out).
