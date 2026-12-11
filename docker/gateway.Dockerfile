# Gateway - HTTP-точка входа проекта (публичный порт 8080).
# Сборка: docker build -f docker/gateway.Dockerfile -t cashapp-gateway .
# Контекст сборки - корень репозитория (нужны go.mod, go.sum, cmd, internal, contracts).

FROM golang:1.26-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gateway ./cmd/gateway

FROM alpine:3.22
RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app

COPY --from=build /out/gateway /usr/local/bin/gateway

USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/gateway"]
