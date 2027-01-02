.DEFAULT_GOAL := help
-include .env
-include $(wildcard .env.mq .env.cache .env.staff .env.guide)
export GUIDE_PASSWORD
REDIS_PORT ?= 16389
export REDIS_PASSWORD REDIS_PORT
MQ_PORT ?= 15679
export MQ_PORT MQ_PASSWORD
export ALICE_TOKEN BOB_TOKEN HTTP_ADDR MERCHANT_TOKEN SUPPORT_TOKEN
DB_PORT ?= 15439
override DATABASE_URL := postgres://orders:$(POSTGRES_PASSWORD)@127.0.0.1:$(DB_PORT)/orders?sslmode=disable
export DATABASE_URL

.PHONY: help init compose-up compose-down dev demo-db migrate-up run demo deps format vet test build integration check coverage stress
help:
	@echo 'make shop-vault-init / shop-vault-backup / shop-vault-list / shop-vault-fetch  加密备份，默认仅本机，VAULT=s3 指定远端'
	@echo 'make shop-backup  导出私有备份    make shop-verify  在独立数据库验证恢复'
	@echo 'make shop  后台启动 React、Go、Qwen 与监控    make shop-status  检查本机服务'
	@echo 'make observe-ai  后台商店接入本机 Qwen、Prometheus、Grafana 和 Jaeger'
	@echo 'make trace-check  在 make observe 启动的后台商店演练行锁和审批重放'
	@echo "make queue-bench  测量不同队列长度下的名额归还和补票开销"
	@echo "make go-lab  核心示例与并发测试    make go-bench  对比内存分配"
	@echo 'make observe  启动隔离监控环境    make observe-down  停止实验'
	@echo 'make soak  三阶段持续压测    make profile  采集 CPU 样本'
	@echo 'make dev-flash  运行秒杀 API、Redis 和 RabbitMQ 消费者    make flash-test  验证断点补偿'
	@echo 'make isolation-test  验证 128 人抢购、600 请求过载与普通订单隔离'
	@echo 'make load-test  执行 5 轮隔离并发测试，WAVE_SIZE 指定并发数（2 到 512）'
	@echo 'make agent-test  真实 Qwen 工具选择、恢复与人工审批测试'
	@echo 'make dev-guide  启动向量检索与订单 API    make guide-test  对比三种检索方式'
	@echo 'make dev-ai   启动本机模型和 API，首次需要下载模型镜像与权重'
	@echo 'make integration-all  联合验证 PostgreSQL、Redis 和 RabbitMQ'
	@echo 'make dev-cache  使用 Redis 启动 API    make cache-test  缓存一致性测试'
	@echo 'make worker  处理订单消息    make mq-test  真实队列测试'
	@echo 'make dev  启动开发环境    make demo  体验下单和取消'
	@echo 'make check  格式检查、静态检查、竞态测试和构建    make integration  数据库集成测试'
.env.staff:
	@umask 077; set -eC; shop=$$(openssl rand -hex 32); agent=$$(openssl rand -hex 32); printf 'MERCHANT_TOKEN=%s\nSUPPORT_TOKEN=%s\n' "$$shop" "$$agent" > .env.staff
init: .env.staff
	@sh scripts/init.sh
compose-up: init
	docker compose up -d --wait db
compose-down:
	docker compose --profile mq --profile cache --profile ai down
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
	go build -trimpath -o bin/order-worker ./cmd/worker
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

.PHONY: mq-up worker mq-test start-broker start-worker test-broker
.env.mq:
	@umask 077; set -eC; secret=$$(openssl rand -hex 24); echo "MQ_PASSWORD=$$secret" > .env.mq

mq-up: init .env.mq
	$(MAKE) start-broker
start-broker:
	@test -n "$$MQ_PASSWORD"
	docker compose up -d --wait db rabbit
worker: mq-up
	$(MAKE) migrate-up
	$(MAKE) start-worker
start-worker:
	@AMQP_URL="amqp://orders:$$MQ_PASSWORD@127.0.0.1:$$MQ_PORT/" go run ./cmd/worker
mq-test: mq-up
	$(MAKE) test-broker
test-broker:
	@TEST_AMQP_URL="amqp://orders:$$MQ_PASSWORD@127.0.0.1:$$MQ_PORT/" TEST_DATABASE_URL="$$DATABASE_URL" go test -race -count=1 -run '^TestRabbit' ./integration-test

.PHONY: cache-up start-cache dev-cache start-cached-app cache-test test-cache
.env.cache:
	@umask 077; set -eC; secret=$$(openssl rand -hex 24); echo "REDIS_PASSWORD=$$secret" > .env.cache
cache-up: init .env.cache
	$(MAKE) start-cache
start-cache:
	@test -n "$$REDIS_PASSWORD"
	docker compose up -d --wait db cache
dev-cache: cache-up
	$(MAKE) demo-db
	$(MAKE) start-cached-app
start-cached-app:
	@REDIS_ADDR="127.0.0.1:$$REDIS_PORT" go run ./cmd/app
cache-test: cache-up
	$(MAKE) test-cache
test-cache:
	@TEST_REDIS_ADDR="127.0.0.1:$$REDIS_PORT" TEST_DATABASE_URL="$$DATABASE_URL" go test -race -count=1 -run '^TestRedis' ./integration-test

# 同一轮 Go 测试生成完整的集成测试覆盖率。递归 make 重新加载首次生成的凭证。
.PHONY: integration-all test-all-services
integration-all: init .env.mq .env.cache
	$(MAKE) test-all-services
test-all-services:
	@test -n "$$MQ_PASSWORD" && test -n "$$REDIS_PASSWORD"
	docker compose up -d --wait db rabbit cache
	@TEST_AMQP_URL="amqp://orders:$$MQ_PASSWORD@127.0.0.1:$$MQ_PORT/" TEST_REDIS_ADDR="127.0.0.1:$$REDIS_PORT" $(MAKE) coverage

# 本机模型用于资料排序和只读工具选择，普通开发和 CI 无需下载模型。
.PHONY: model-up dev-ai model-test
model-up: init
	docker compose up -d --wait model
	@docker compose exec -T model ollama show qwen2.5:0.5b >/dev/null 2>&1 || docker compose exec -T model ollama pull qwen2.5:0.5b
dev-ai: model-up
	SHOP_LOCAL_MODEL=1 $(MAKE) dev
model-test: model-up
	TEST_LOCAL_MODEL=1 go test -count=1 -v ./internal/infrastructure/ollama -run TestLocalModel

# 向量库只存公开手册的索引，用独立账号和数据卷隔离交易数据。
.PHONY: guide-up guide-index guide-test dev-guide
.env.guide:
	@umask 077; set -eC; secret=$$(openssl rand -hex 24); echo "GUIDE_PASSWORD=$$secret" > .env.guide
guide-up: init .env.guide
	$(MAKE) guide-index
guide-index:
	@test -n "$$GUIDE_PASSWORD"
	docker compose up -d --wait knowledge model
	@docker compose exec -T model ollama show qwen3-embedding:0.6b >/dev/null 2>&1 || docker compose exec -T model ollama pull qwen3-embedding:0.6b
	go run ./cmd/guide
dev-guide: guide-up
	SHOP_GUIDE=1 $(MAKE) dev
guide-test: guide-up
	$(MAKE) evaluate-guide
.PHONY: evaluate-guide
evaluate-guide:
	TEST_GUIDE=1 go test -count=1 -v ./internal/usecase/assistant -run TestLocalRetrieval

.PHONY: agent-test check-agent
agent-test: model-up compose-up
	$(MAKE) check-agent
check-agent:
	@mkdir -p bin
	@EXPORT_AGENT_SAMPLE=1 TEST_DATABASE_URL="$$DATABASE_URL" TEST_AGENT_MODEL=1 go test -count=1 -v ./integration-test -run '^TestAgentModel$$'

# 固定轮数、独立 schema，不在主订单库制造测试订单。
measure-waves: export WAVE_SIZE ?= 128
.PHONY: load-test measure-waves
load-test: compose-up
	$(MAKE) measure-waves
measure-waves:
	@TEST_DATABASE_URL="$$DATABASE_URL" go test -count=5 -v -run '^TestContention$$' ./integration-test

.PHONY: isolation-test measure-isolation
isolation-test: compose-up
	$(MAKE) measure-isolation
measure-isolation:
	@MEASURE_ISOLATION=1 TEST_DATABASE_URL="$$DATABASE_URL" go test -count=5 -v -run '^Test(HotSKUIsolation|CheckoutOverload)$$' ./integration-test

.PHONY: dev-flash flash-test run-flash check-flash
dev-flash: init .env.mq .env.cache
	docker compose up -d --wait db rabbit cache
	$(MAKE) demo-db
	$(MAKE) run-flash
run-flash:
	@SHOP_FLASH=1 REDIS_ADDR="127.0.0.1:$$REDIS_PORT" AMQP_URL="amqp://orders:$$MQ_PASSWORD@127.0.0.1:$$MQ_PORT/" go run ./cmd/app
flash-test: init .env.mq .env.cache
	docker compose up -d --wait db rabbit cache
	$(MAKE) check-flash
check-flash:
	@TEST_AMQP_URL="amqp://orders:$$MQ_PASSWORD@127.0.0.1:$$MQ_PORT/" TEST_REDIS_ADDR="127.0.0.1:$$REDIS_PORT" TEST_DATABASE_URL="$$DATABASE_URL" go test -count=1 -race -v -run '^TestFlash' ./integration-test

# 只压测测试代码启动的环回服务，阶段之间不保留未完成请求。
.PHONY: soak profile run-soak
run-soak: export SOAK_SECONDS ?= 8
soak: compose-up
	$(MAKE) run-soak
profile: compose-up
	$(MAKE) run-soak PROFILING=1
	go tool pprof -top -nodecount=12 bin/soak.test bin/soak.cpu
run-soak:
	@mkdir -p bin
	@TEST_DATABASE_URL="$$DATABASE_URL" go test -v -count=1 -run '^TestSustainedCheckout$$' $(if $(PROFILING),-o bin/soak.test -cpuprofile="$(CURDIR)/bin/soak.cpu") ./integration-test

# 独立监控栈，主机只绑定回环地址。凭证和二进制均不入库。
.PHONY: observe observe-ai start-observe observe-down shop shop-assets shop-status shop-web-stop
OBSERVE_ARGS = --env-file .env --env-file .env.staff --env-file .env.mq --env-file .env.cache --env-file .env.monitor -f deployments/monitor/compose.yaml
.env.monitor:
	@umask 077; set -eC; secret=$$(openssl rand -hex 32); echo "GRAFANA_PASSWORD=$$secret" > .env.monitor
# 先构建前端，再启动容器。产物独立于 npm run dev，避免开发构建清空已运行商店的资源。
SHOP_FILES = -f deployments/monitor/ai.yaml -f deployments/monitor/web.yaml
shop-assets:
	@test -d web/node_modules/esbuild || (cd web && npm ci)
	cd web && node build.mjs --shop
	cp web/serve.mjs web/session.mjs bin/shop-web/
shop: shop-assets model-up .env.mq .env.cache .env.monitor
	$(MAKE) start-observe LAB_AI=1 LAB_WEB=1
	$(MAKE) shop-status
.PHONY: shop-backup shop-verify shop-restore shop-restart-test
shop-restart-test:
	@GIN_MODE=release TEST_SHOP_RESTART=1 go test -race -count=1 -v -run '^TestShopPersistence$$' ./integration-test
.PHONY: shop-vault-init shop-vault-backup shop-vault-list shop-vault-fetch shop-vault-test
shop-vault-init shop-vault-backup shop-vault-list shop-vault-fetch:
	@python3 -B scripts/shop_vault.py $(@:shop-vault-%=%)
shop-vault-test:
	@python3 -B scripts/test_shop_vault.py
shop-backup:
	@python3 scripts/shop_db.py backup
shop-restore:
	@python3 scripts/shop_db.py recover
shop-verify:
	@python3 scripts/shop_db.py verify
shop-status:
	@python3 scripts/shop_db.py status
	@python3 -B scripts/shop_vault.py status
	@node web/shop-status.mjs
shop-web-stop:
	docker compose $(OBSERVE_ARGS) $(SHOP_FILES) stop shopweb
observe: init .env.mq .env.cache .env.monitor
	$(MAKE) start-observe
observe-ai: model-up .env.mq .env.cache .env.monitor
	$(MAKE) start-observe LAB_AI=1
start-observe:
	@case "$$HTTP_ADDR" in 127.0.0.1:*) ;; *) echo "HTTP_ADDR 必须绑定本机"; exit 1;; esac
	CGO_ENABLED=0 GOOS=linux go build -trimpath -o bin/metrics-api ./cmd/app
	# 文件挂载的路径不变，Compose 默认无法发现二进制被替换。内容变化时只更新相应服务。
	@SHOP_API_BUILD="$$(cksum < bin/metrics-api)" SHOP_WEB_BUILD="$$(if [ -n "$(LAB_WEB)" ]; then cat bin/shop-web/*.mjs bin/shop-web/dist-local/index.html | cksum; fi)" \
		python3 scripts/shop_db.py up $(OBSERVE_ARGS) $(if $(LAB_WEB),$(SHOP_FILES),$(if $(LAB_AI),-f deployments/monitor/ai.yaml))
	@echo 'Grafana http://127.0.0.1:13000/d/shiwu-orders   Prometheus http://127.0.0.1:19090   Jaeger http://127.0.0.1:16686'
observe-down:
	@python3 scripts/shop_db.py down $(OBSERVE_ARGS) $(SHOP_FILES)

.PHONY: compare run-compare
compare: compose-up
	$(MAKE) run-compare
run-compare: export SOAK_SECONDS ?= 5
run-compare:
	@TEST_DATABASE_URL="$$DATABASE_URL" python3 scripts/compare-checkout.py

.PHONY: observe-check
observe-check:
	python3 scripts/check-monitor.py

# 不要求数据库。先对照输出，再看真实的请求合并、排队取消与输入所有权测试。
.PHONY: go-lab go-bench
go-lab:
	go test -count=1 -race -v ./internal/golab ./internal/usecase/inflight ./internal/usecase/checkout
go-bench:
	go test -run '^$$' -bench 'Benchmark(Snapshot|Place)' -benchmem -count=3 ./internal/golab ./internal/usecase/checkout

# 仅采集进程内测试。调度样本留在 bin 目录，不向 HTTP 开放调试入口。
.PHONY: go-trace
go-trace:
	@mkdir -p bin
	go test -count=50 -run '^TestSharedBasket$$' -trace="$(CURDIR)/bin/checkout.trace" ./internal/usecase/checkout
	go tool trace -pprof=sched bin/checkout.trace > bin/scheduler.pprof
	go tool pprof -top -nodecount=8 bin/scheduler.pprof

.PHONY: queue-bench
queue-bench:
	go test -run '^$$' -bench '^BenchmarkAdmissionRelease$$' -count=5 -benchtime=350ms -benchmem ./internal/usecase/checkout

# 对独立监控环境演练一笔模拟下单、Agent 审批和重复提交。
.PHONY: trace-check
trace-check:
	python3 scripts/check-traces.py
