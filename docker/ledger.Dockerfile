# Ledger - бизнес-сервис: транзакции, бюджеты, отчёты, CSV (gRPC :50051).
# Сборка: docker build -f docker/ledger.Dockerfile -t cashapp-ledger .

FROM golang:1.26-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ledger ./cmd/ledger

FROM alpine:3.22
RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app

COPY --from=build /out/ledger /usr/local/bin/ledger

USER app
EXPOSE 50051
ENTRYPOINT ["/usr/local/bin/ledger"]
