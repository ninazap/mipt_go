# Makefile - общие команды проекта «Система аналитики личных трат».
#
# GNU Make на Windows: choco install make, либо работа из Git Bash/WSL.
# Для docker-целей нужны Docker Desktop (docker compose v2) и файл .env:
#   make up  (перед первым запуском: copy .env.example .env)

BASE_URL ?= http://localhost:8080

.DEFAULT_GOAL := help

.PHONY: help up down logs ps test test-race cover proto lint demo

help:
	@echo "Система аналитики личных трат - команды проекта"
	@echo ""
	@echo "  make up        собрать и запустить весь стек: docker compose up --build -d"
	@echo "  make down      остановить стек: docker compose down (том pgdata сохраняется)"
	@echo "  make logs      смотреть логи всех сервисов"
	@echo "  make ps        состояние контейнеров"
	@echo "  make test      go test ./... -count=1"
	@echo "  make test-race CGO_ENABLED=1 go test ./... -race -count=1 (нужен gcc/cgo)"
	@echo "  make cover     go test ./internal/... -coverprofile=cover.out -covermode=atomic"
	@echo "  make proto     buf generate (нужны buf и плагины protoc-gen-go*)"
	@echo "  make lint      go vet ./..."
	@echo "  make demo      сквозной демо-сценарий: scripts/demo.ps1"
	@echo ""
	@echo "Документация: README.md, docs/DEMO.md, docs/openapi.yaml"

up:
	docker compose up --build -d

down:
	docker compose down

logs:
	docker compose logs -f --tail=100

ps:
	docker compose ps

test:
	go test ./... -count=1

# -race требует cgo и C-компилятора (gcc). В окружении без gcc запускайте
# в Docker или CI: CGO_ENABLED=1 go test ./... -race -count=1
test-race:
	CGO_ENABLED=1 go test ./... -race -count=1

cover:
	go test ./internal/... -coverprofile=cover.out -covermode=atomic

# Требуется buf (https://buf.build) и плагины protoc-gen-go/protoc-gen-go-grpc.
proto:
	buf generate

lint:
	go vet ./...

demo:
	powershell -NoProfile -ExecutionPolicy Bypass -File scripts/demo.ps1 -BaseUrl $(BASE_URL)
