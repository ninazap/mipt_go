# API-контракт «Система аналитики личных трат»

HTTP API и gRPC-контракты Gateway, Ledger и Auth. Go-коды генерируются из
`proto/` в пакеты `contracts/*pb`.

## Сервисы

| Сервис | Транспорт | Порт | Назначение |
|---|---|---|---|
| Gateway | HTTP | 8080 (публичный) | JWT, валидация, HTTP/gRPC |
| Ledger | gRPC | 50051 | транзакции, бюджеты, отчёты, CSV |
| Auth | gRPC | 50052 | регистрация, логин, выпуск JWT |
| PostgreSQL | TCP | 5432 | данные |
| Redis | TCP | 6379 | кэш отчёта и бюджетов |

Бюджеты, транзакции и отчёт принадлежат пользователю из JWT. Gateway передаёт
`user_id` в Ledger через gRPC-metadata `x-user-id`; без него Ledger отвечает
`Unauthenticated`, а чужие данные недоступны.

## Конфигурация (переменные окружения)

Секреты и параметры не хранятся в коде. Список переменных с значениями
по умолчанию:

| Переменная | По умолчанию | Где используется |
|---|---|---|
| `DATABASE_URL` | собирается из `DB_*` | Ledger, Auth |
| `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASS`, `DB_NAME`, `DB_SSLMODE` | localhost, 5432, postgres, postgres, cashapp, disable | запасной вариант DSN |
| `REDIS_ADDR` | localhost:6379 | Ledger (кэш) |
| `REDIS_DB` | 0 | Ledger |
| `REDIS_PASSWORD` | пусто | Ledger |
| `REDIS_TIMEOUT` | 200ms | Ledger, таймаут подключения и одной операции Redis; повторы отключены |
| `METRICS_ADDR` | :9090 | Ledger, HTTP `/metrics` со счётчиками кэша |
| `REPORT_CACHE_TTL` | 30s | Ledger, TTL кэша отчёта и списка бюджетов |
| `CSV_MAX_BYTES` | 5242880 | Ledger, лимит импортируемого CSV |
| `CSV_WORKERS` | 4 | Ledger, размер worker-pool импорта |
| `JWT_SECRET` | обязательна | Auth (выпуск), Gateway (проверка) |
| `JWT_TTL` | 24h | Auth, Gateway |
| `BCRYPT_COST` | 10 | Auth |
| `HTTP_ADDR` | :8080 | Gateway |
| `LEDGER_GRPC_LISTEN` | :50051 | Ledger |
| `AUTH_GRPC_LISTEN` | :50052 | Auth |
| `LEDGER_GRPC_ADDR` | localhost:50051 | Gateway |
| `AUTH_GRPC_ADDR` | localhost:50052 | Gateway |

## Единый формат ошибок

Все ошибки HTTP API - JSON-объект:

```json
{"error": "transaction amount must be greater than zero"}
```

| Код HTTP | Когда |
|---|---|
| 400 Bad Request | невалидный JSON, ошибка валидации домена (gRPC `InvalidArgument`) |
| 401 Unauthorized | нет/просрочен/неверный JWT, неверные email/пароль |
| 404 Not Found | запрошенный объект не найден |
| 409 Conflict | превышен бюджет (`FailedPrecondition`), email уже занят (`AlreadyExists`) |
| 413 Payload Too Large | CSV больше `CSV_MAX_BYTES` |
| 500 Internal Server Error | прочие ошибки |
| 503 Service Unavailable | Ledger/Auth недоступен (`Unavailable`) |

## Публичные HTTP-эндпоинты

### `GET /ping`

Проверка живости Gateway (Docker healthcheck). Ответ `200`:

```json
{"status": "ok"}
```

### `POST /api/auth/register`

Регистрация. Тело:

```json
{"email": "user@example.com", "password": "secret123"}
```

- `201 Created`: `{"user_id": 1, "email": "user@example.com"}`
- `400`: `{"error": "email is invalid"}` / `{"error": "password must be at least 8 characters"}`
- `409`: `{"error": "email already registered"}`

### `POST /api/auth/login`

Вход. Тело - как у регистрации.

- `200 OK`: `{"token": "<jwt>", "expires_at": "2026-12-11T18:00:00Z"}`
- `401`: `{"error": "invalid email or password"}`

JWT: HS256, claims `user_id`, `email`, `iss=mipt-go-auth`, `sub`, `iat`, `exp`.
Gateway проверяет подпись и срок локально (`JWT_SECRET` общий через env).

## Защищённые эндпоинты

Заголовок: `Authorization: Bearer <token>`. Без него - `401 {"error": "unauthorized"}`.

### `POST /api/budgets`

```json
{"category": "Food", "limit": 5000, "period": "month"}
```

- `201 Created`: `{"category": "Food", "limit": 5000, "period": "month"}`
- `400`: `{"error": "budget limit must be positive"}` / `{"error": "budget category cannot be empty"}`

Бюджет категории обновляется (upsert), `period` по умолчанию `month`.

### `GET /api/budgets`

`200 OK`: `[{"category": "Food", "limit": 5000, "period": "month"}]`

### `POST /api/transactions`

```json
{"amount": 1000, "category": "Food", "description": "Lunch", "date": "2026-10-10"}
```

- `201 Created`: `{"id": 1, "amount": 1000, "category": "Food", "description": "Lunch", "date": "2026-10-10"}`
- `400`: `{"error": "transaction amount must be greater than zero"}` / `{"error": "transaction category cannot be empty"}`
- `409`: `{"error": "budget exceeded"}` - транзакция не сохраняется

### `GET /api/transactions`

`200 OK`: массив транзакций, поля как у POST (дата - RFC3339).

### `GET /api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD`

Оба параметра обязательны (`400`, если нет).

`200 OK`:

```json
{
  "total_amount": 1000,
  "by_category": {"Food": 1000},
  "from": "2026-10-01",
  "to": "2026-10-30",
  "budgets": [
    {"category": "Food", "limit": 5000, "spent": 1000, "percent": 20}
  ]
}
```

`percent` - процент выполнения бюджета, `spent/limit*100` (0, если лимит 0).
Отчёт кэшируется в Redis по ключу `report:summary:<user_id>:<version>:<from>:<to>`
с TTL `REPORT_CACHE_TTL`. Версия данных пользователя увеличивается после новой
траты, импорта и изменения бюджета (`INCR cache:version:<user_id>`), поэтому
следующий запрос сразу видит новые данные при успешной инвалидации. Если Redis
не ответил на `INCR`, ошибка учитывается в метриках, а старые ключи живут не
дольше TTL. Повторный запрос без изменений обслуживается из кэша (cache hit).

### `GET /api/transactions/export.csv`

`200 OK`, `Content-Type: text/csv; charset=utf-8`,
`Content-Disposition: attachment; filename="transactions.csv"`.
Заголовок: `id,date,amount,category,description`, дата `YYYY-MM-DD`.

### `POST /api/transactions/import`

Загрузка CSV: `multipart/form-data` с полем `file` **или** тело `text/csv`.
Формат: первая строка - заголовок, колонки в любом порядке:
`date,amount,category,description` (регистр заголовка не важен).
Дата `YYYY-MM-DD`, сумма с точкой, сумма > 0, категория непустая.

`200 OK`:

```json
{"imported": 5, "failed": 1, "errors": [{"line": 4, "message": "budget exceeded"}]}
```

- `400`: пустой файл или нет обязательного заголовка.
- `413`: размер файла больше `CSV_MAX_BYTES`.
- Строки с ошибками не сохраняются; импорт продолжается (отчёт об ошибках).

## gRPC-контракты и mapping ошибок

`LedgerService` и `AuthService` - см. `proto/ledger/v1/ledger.proto`,
`proto/auth/v1/auth.proto`. Ledger отвечает gRPC-кодами:

| Доменная ошибка | gRPC код | HTTP |
|---|---|---|
| валидация (`ValidationError`) | `InvalidArgument` | 400 (текст правила) |
| превышение бюджета | `FailedPrecondition` | 409 `budget exceeded` |
| бюджет не найден | `NotFound` | 404 |
| внутренняя ошибка | `Internal` | 500 `internal server error` |

Gateway переводит gRPC-код обратно в HTTP: `InvalidArgument` - 400,
`FailedPrecondition`/`AlreadyExists` - 409, `NotFound` - 404,
`Unauthenticated` - 401, `Unavailable` - 503, `DeadlineExceeded` - 504, иначе 500.
Валидация выполняется и в Gateway (быстрый 400), окончательно - в домене Ledger/Auth.
