# Демонстрационный сценарий

Сценарий показывает путь данных: пользователь вносит траты и лимиты в Google
Таблицу, Apps Script отправляет их в API, отчёт возвращается на лист «Отчёт».
Скриншоты сняты на рабочей таблице примера:
https://docs.google.com/spreadsheets/d/1A7Stz9UXGHXoENXi0JmV9Ij4YIN7Cpfhx2DvnYyr2Z8/edit?usp=sharing

## Что нужно

- запущенный стек: `docker compose up --build -d`, `GET /ping` отвечает `200`;
- зарегистрированный пользователь API;
- Google Таблица с подключённым Apps Script: см. [google-sheets/README.md](../google-sheets/README.md);
- для Apps Script нужен публичный HTTPS-адрес Gateway, `localhost` не подходит.

## 1. Проверка API

```bash
docker compose ps
curl http://localhost:8080/ping
# {"status":"ok"}
```

## 2. Регистрация и токен

```bash
BASE=http://localhost:8080
curl -s -X POST $BASE/api/auth/register -H "Content-Type: application/json" \
  -d '{"email":"demo@example.com","password":"secret123"}'

TOKEN=$(curl -s -X POST $BASE/api/auth/login -H "Content-Type: application/json" \
  -d '{"email":"demo@example.com","password":"secret123"}' | jq -r .token)
```

## 3. Бюджет, транзакции и лимит

```bash
curl -s -X POST $BASE/api/budgets -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"category":"Food","limit":5000,"period":"month"}'

curl -s -X POST $BASE/api/transactions -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"amount":1000,"category":"Food","description":"Lunch","date":"2026-10-10"}'

curl -s -X POST $BASE/api/transactions -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"amount":4500,"category":"Food","description":"Big purchase","date":"2026-10-11"}'
# 409 {"error":"budget exceeded"}; вторая транзакция не сохраняется
```

## 4. Отчёт и CSV

```bash
curl -s "$BASE/api/reports/summary?from=2026-10-01&to=2026-10-31" \
  -H "Authorization: Bearer $TOKEN"
```

Ответ содержит `total_amount`, `by_category` и `budgets` с полями
`limit`, `spent`, `percent`. Повторный запрос за тот же период отдаётся
из кэша Redis: в логах Ledger появляется `Cache hit`.

```bash
curl -s -o transactions.csv "$BASE/api/transactions/export.csv" \
  -H "Authorization: Bearer $TOKEN"

curl -s -X POST "$BASE/api/transactions/import" \
  -H "Authorization: Bearer $TOKEN" \
  -F "file=@transactions.csv;type=text/csv"
```

Импорт возвращает `imported`, `failed` и ошибки с номерами строк.

## 5. Google Таблица

### 5.1. Подключение

1. Загрузите шаблон в Google Drive и откройте как Google Таблицу.
2. Вставьте `Code.gs` и `appsscript.json` через **Расширения, Apps Script**.
3. В меню **Финансы** откройте «Настройки подключения»: укажите `API_BASE_URL`,
   `EMAIL`, `PASSWORD` и выполните «Войти».

![Меню «Финансы» в Google Таблице](demo/04-menu.jpg)

![Настройки подключения](demo/03-settings.jpg)

### 5.2. Отправка данных

В таблице заполнены листы «Бюджеты» и «Транзакции». Меню **Финансы** отправляет
их в API: «Отправить бюджеты» и «Отправить транзакции». Строка 4500 по категории
«Еда» получает `409` и не сохраняется.

![Лист «Бюджеты»](demo/06-budgets.jpg)

![Лист «Транзакции»](demo/05-transactions.jpg)

### 5.3. Результат

Каждая операция пишется в лист «Лог»: успешные строки, ошибки `409` и итог
отправки. На листе «Отчёт» появляются суммы по категориям и выполнение бюджетов.
На скриншотах база уже содержит тестовые данные, поэтому итог 13 450; на чистой
базе пример из шаблона даёт 3200 и выполнение 20/50/40.

![Лист «Лог»](demo/02-log.jpg)

![Лист «Отчёт»](demo/01-report.jpg)

Пункт «Импортировать CSV» отправляет лист «Транзакции» одним запросом
`POST /api/transactions/import`, ответ и ошибки также попадают в «Лог».

## 6. Автоматическая проверка

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\demo.ps1
```

Скрипт последовательно проверяет: `/ping`, регистрацию, логин, бюджет,
транзакцию, превышение лимита (409), импорт CSV, отчёт, повторный отчёт
из кэша и экспорт CSV. При успехе печатает таблицу результатов и завершается
с кодом 0.

## 7. Очистка

```bash
docker compose down -v
```
