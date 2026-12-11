# Auth - регистрация, логин и выпуск JWT (gRPC :50052).
# Сборка: docker build -f docker/auth.Dockerfile -t cashapp-auth .

FROM golang:1.26-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/auth ./cmd/auth

FROM alpine:3.22
RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app

COPY --from=build /out/auth /usr/local/bin/auth

USER app
EXPOSE 50052
ENTRYPOINT ["/usr/local/bin/auth"]
