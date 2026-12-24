# GNC NMS developer tasks. Run `make help` for the list.
.PHONY: help test unit integration webtest web build dev stop smoke docker

help:
	@echo "make test         unit + integration + web tests (starts local PostgreSQL, installs snmpsim)"
	@echo "make web          type-check and build the web UI into web/dist"
	@echo "make build        web UI + ./gncnms binary"
	@echo "make dev          local stack with demo data on http://127.0.0.1:8080"
	@echo "make smoke        Playwright smoke test against the dev stack"
	@echo "make stop         stop the dev stack"
	@echo "make docker       build the container image"

.dev/venv/bin/snmpsim-command-responder:
	python3 -m venv .dev/venv
	.dev/venv/bin/pip install -q snmpsim-lextudio

unit:
	bash scripts/dev-db.sh
	go vet ./...
	go test -count=1 ./...

integration: .dev/venv/bin/snmpsim-command-responder
	bash scripts/dev-db.sh
	go test -count=1 -tags integration ./internal/poller ./internal/custompoll ./internal/pollerpack ./internal/neighbors -run Snmpsim -v

test: unit integration webtest

webtest: web/node_modules
	cd web && npm test

web/node_modules: web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	@touch web/node_modules

web: web/node_modules
	cd web && npm run typecheck && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -o gncnms ./cmd/gncnms

dev:
	GNC_DEV_REBUILD=1 bash scripts/dev-stack.sh

stop:
	bash scripts/dev-stack.sh stop

smoke:
	node scripts/ui-smoke.mjs

docker:
	docker build -f deploy/Dockerfile -t gncnms:latest .
