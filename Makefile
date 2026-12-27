.DEFAULT_GOAL := help
-include .env
export ALICE_TOKEN BOB_TOKEN HTTP_ADDR
DB_PORT ?= 15439
override DATABASE_URL := postgres://orders:$(POSTGRES_PASSWORD)@127.0.0.1:$(DB_PORT)/orders?sslmode=disable
export DATABASE_URL

.PHONY: help init compose-up compose-down dev demo-db migrate-up run demo deps format vet test build integration check coverage stress
help:
	@echo 'make dev  启动开发环境    make demo  体验下单和取消'
	@echo 'make check  格式检查、静态检查、竞态测试和构建    make integration  数据库集成测试'
init:
	@sh scripts/init.sh
compose-up: init
	docker compose up -d --wait db
compose-down:
	docker compose down
# 首次 init 后重新读取 .env。dev 仅连接当前 Compose 的本机数据库。
dev: compose-up
	$(MAKE) demo-db
	$(MAKE) run
demo-db:
	go run ./cmd/app demo
migrate-up:
	go run ./cmd/app migrate
run:
	go run ./cmd/app
demo:
	@go run ./cmd/demo
deps:
	go mod tidy && go mod verify
format:
	gofmt -w cmd internal migrations integration-test
vet:
	go vet ./...
test:
	go test -race -covermode=atomic -cover ./...
build:
	go build -trimpath -o bin/order-service ./cmd/app
check: vet test build
	@test -z "$$(gofmt -l cmd internal migrations integration-test)" || (echo "请先执行 make format"; exit 1)
integration: compose-up
	$(MAKE) coverage
coverage:
	@test -n "$(POSTGRES_PASSWORD)" || (echo "请先运行 make integration"; exit 1)
	@TEST_DATABASE_URL="$$DATABASE_URL" go test -race -count=1 -covermode=atomic -coverpkg=./internal/...,./migrations -coverprofile=coverage.out ./integration-test
stress: compose-up
	$(MAKE) repeat-concurrency

.PHONY: repeat-concurrency
repeat-concurrency:
	@TEST_DATABASE_URL="$$DATABASE_URL" go test -race -count=10 -run 'TestConcurrent|TestConfirmRacesCancel' ./integration-test
