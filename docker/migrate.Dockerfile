# Migrate - одноразовый контейнер с goose, применяет миграции к PostgreSQL.
# Запускается через docker compose (сервис migrate, restart: "no").
# Сборка: docker build -f docker/migrate.Dockerfile -t cashapp-migrate .

FROM golang:1.26-alpine AS build
WORKDIR /src

# Та же версия goose, что используется в домашних заданиях.
# GOSUMDB отключён: сборка не должна зависеть от доступности sum.golang.org.
RUN GOSUMDB=off CGO_ENABLED=0 go install github.com/pressly/goose/v3/cmd/goose@v3.29.0

FROM alpine:3.22
RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app

COPY --from=build /go/bin/goose /usr/local/bin/goose
COPY migrations /migrations
COPY docker/migrate-entrypoint.sh /usr/local/bin/migrate-entrypoint.sh
RUN chmod +x /usr/local/bin/migrate-entrypoint.sh

USER app
ENTRYPOINT ["/usr/local/bin/migrate-entrypoint.sh"]
