SHELL := /bin/bash
GO_BIN := $(shell command -v go 2>/dev/null)
SOPS_BIN := $(shell command -v sops 2>/dev/null)
GO_CACHE_DIR ?= $(HOME)/.cache/oneroute-go
SOPS_ENV_FILE ?= .env.dev.enc
SOPS_PLAIN_FILE ?= .env.dev

ifeq ($(GO_BIN),)
define run_go
	mkdir -p "$(GO_CACHE_DIR)/mod" "$(GO_CACHE_DIR)/build" && \
	docker run --rm --network host \
		-u "$$(id -u):$$(id -g)" \
		-e HOME=/tmp -e GOMODCACHE=/cache/mod -e GOCACHE=/cache/build \
		-v "$(CURDIR):/app" \
		-v "$(GO_CACHE_DIR)/mod:/cache/mod" \
		-v "$(GO_CACHE_DIR)/build:/cache/build" \
		-w /app golang:1.23 go $(1)
endef
define run_go_env
	set -euo pipefail; \
	run_docker_go() { \
		mkdir -p "$(GO_CACHE_DIR)/mod" "$(GO_CACHE_DIR)/build"; \
		docker run --rm --network host "$$@" \
			-u "$$(id -u):$$(id -g)" \
			-e HOME=/tmp -e GOMODCACHE=/cache/mod -e GOCACHE=/cache/build \
			-v "$(CURDIR):/app" \
			-v "$(GO_CACHE_DIR)/mod:/cache/mod" \
			-v "$(GO_CACHE_DIR)/build:/cache/build" \
			-w /app golang:1.23 go $(1); \
	}; \
	if [ -f "$(SOPS_ENV_FILE)" ]; then \
		command -v sops >/dev/null 2>&1 || { echo "Error: sops no esta instalado. Consulta contexto_OR/02_DOCKER_BD_Y_ENTORNO.md" >&2; exit 1; }; \
		sops -d --input-type dotenv --output-type dotenv "$(SOPS_ENV_FILE)" >/dev/null; \
		run_docker_go --env-file <(sops -d --input-type dotenv --output-type dotenv "$(SOPS_ENV_FILE)"); \
	elif [ -f ".env" ]; then \
		run_docker_go --env-file .env; \
	else \
		echo "Error: falta $(SOPS_ENV_FILE) (SOPS + age) o .env en backend/." >&2; \
		exit 1; \
	fi
endef
else
define run_go
	$(GO_BIN) $(1)
endef
define run_go_env
	set -euo pipefail; \
	if [ -f "$(SOPS_ENV_FILE)" ]; then \
		command -v sops >/dev/null 2>&1 || { echo "Error: sops no esta instalado. Consulta contexto_OR/02_DOCKER_BD_Y_ENTORNO.md" >&2; exit 1; }; \
		sops_dir=$$(mktemp -d); \
		trap 'rm -f "$$sops_dir/dev.env"; rmdir "$$sops_dir"' EXIT; \
		ln -s "$$(realpath "$(SOPS_ENV_FILE)")" "$$sops_dir/dev.env"; \
		sops exec-env "$$sops_dir/dev.env" '$(GO_BIN) $(1)'; \
	elif [ -f ".env" ]; then \
		set -a && source .env && set +a && $(GO_BIN) $(1); \
	else \
		echo "Error: falta $(SOPS_ENV_FILE) (SOPS + age) o .env en backend/." >&2; \
		exit 1; \
	fi
endef
endif

.PHONY: build test test-integration tidy docker-up docker-down sops-encrypt sops-edit sops-updatekeys run-dev test-neon migrate-up migrate-status

build:
	$(call run_go,build ./...)

test:
	$(call run_go,test -v -race ./...)

test-integration:
	@$(call run_go_env,test -tags=integration -v -race ./...)

tidy:
	$(call run_go,mod tidy)

docker-up:
	docker compose up -d

docker-down:
	docker compose down

run-dev:
	@$(call run_go_env,run ./cmd/api)

test-neon:
	@$(call run_go_env,test -tags=neon_integration -v -count=1 ./internal/shared/storage/...)

migrate-up:
	@set -euo pipefail; \
	if [ -f "$(SOPS_ENV_FILE)" ]; then \
		command -v sops >/dev/null 2>&1 || { echo "Error: sops no esta instalado." >&2; exit 1; }; \
		sops_dir=$$(mktemp -d); \
		trap 'rm -f "$$sops_dir/dev.env"; rmdir "$$sops_dir"' EXIT; \
		ln -s "$$(realpath "$(SOPS_ENV_FILE)")" "$$sops_dir/dev.env"; \
		if [ -z "$(GO_BIN)" ]; then \
			mkdir -p "$(GO_CACHE_DIR)/mod" "$(GO_CACHE_DIR)/build"; \
			sops exec-env "$$sops_dir/dev.env" 'docker run --rm --network host -u "$$(id -u):$$(id -g)" -e HOME=/tmp -e GOMODCACHE=/cache/mod -e GOCACHE=/cache/build -e DATABASE_URL_DIRECT -v "$(CURDIR):/app" -v "$(GO_CACHE_DIR)/mod:/cache/mod" -v "$(GO_CACHE_DIR)/build:/cache/build" -w /app golang:1.23 sh -c '\''go run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir /app/migrations postgres "$$DATABASE_URL_DIRECT" up'\'''; \
		else \
			sops exec-env "$$sops_dir/dev.env" '$(GO_BIN) run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir ./migrations postgres "$$DATABASE_URL_DIRECT" up'; \
		fi; \
	elif [ -f ".env" ]; then \
		set -a && source .env && set +a; \
		if [ -z "$(GO_BIN)" ]; then \
			$(call run_go,run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir /app/migrations postgres "$$DATABASE_URL_DIRECT" up); \
		else \
			$(GO_BIN) run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir ./migrations postgres "$$DATABASE_URL_DIRECT" up; \
		fi; \
	else \
		echo "Error: falta $(SOPS_ENV_FILE) o .env en backend/." >&2; \
		exit 1; \
	fi

migrate-status:
	@set -euo pipefail; \
	if [ -f "$(SOPS_ENV_FILE)" ]; then \
		command -v sops >/dev/null 2>&1 || { echo "Error: sops no esta instalado." >&2; exit 1; }; \
		sops_dir=$$(mktemp -d); \
		trap 'rm -f "$$sops_dir/dev.env"; rmdir "$$sops_dir"' EXIT; \
		ln -s "$$(realpath "$(SOPS_ENV_FILE)")" "$$sops_dir/dev.env"; \
		if [ -z "$(GO_BIN)" ]; then \
			mkdir -p "$(GO_CACHE_DIR)/mod" "$(GO_CACHE_DIR)/build"; \
			sops exec-env "$$sops_dir/dev.env" 'docker run --rm --network host -u "$$(id -u):$$(id -g)" -e HOME=/tmp -e GOMODCACHE=/cache/mod -e GOCACHE=/cache/build -e DATABASE_URL_DIRECT -v "$(CURDIR):/app" -v "$(GO_CACHE_DIR)/mod:/cache/mod" -v "$(GO_CACHE_DIR)/build:/cache/build" -w /app golang:1.23 sh -c '\''go run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir /app/migrations postgres "$$DATABASE_URL_DIRECT" status'\'''; \
		else \
			sops exec-env "$$sops_dir/dev.env" '$(GO_BIN) run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir ./migrations postgres "$$DATABASE_URL_DIRECT" status'; \
		fi; \
	elif [ -f ".env" ]; then \
		set -a && source .env && set +a; \
		if [ -z "$(GO_BIN)" ]; then \
			$(call run_go,run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir /app/migrations postgres "$$DATABASE_URL_DIRECT" status); \
		else \
			$(GO_BIN) run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir ./migrations postgres "$$DATABASE_URL_DIRECT" status; \
		fi; \
	else \
		echo "Error: falta $(SOPS_ENV_FILE) o .env en backend/." >&2; \
		exit 1; \
	fi

sops-encrypt:
	@set -euo pipefail; \
	test -n "$(SOPS_BIN)" || { echo "Error: sops no esta instalado." >&2; exit 1; }; \
	test -f "$(SOPS_PLAIN_FILE)" || { echo "Error: falta $(SOPS_PLAIN_FILE) para cifrar." >&2; exit 1; }; \
	tmp="$(SOPS_ENV_FILE).tmp"; \
	trap 'rm -f "$$tmp"' EXIT; \
	sops -e --input-type dotenv --output-type dotenv "$(SOPS_PLAIN_FILE)" > "$$tmp" && mv "$$tmp" "$(SOPS_ENV_FILE)"; \
	echo "Archivo $(SOPS_ENV_FILE) generado. Elimina el archivo plano con: rm -f $(SOPS_PLAIN_FILE)"

sops-edit:
	@set -euo pipefail; \
	test -n "$(SOPS_BIN)" || { echo "Error: sops no esta instalado." >&2; exit 1; }; \
	test -f "$(SOPS_ENV_FILE)" || { echo "Error: falta $(SOPS_ENV_FILE)." >&2; exit 1; }; \
	sops --input-type dotenv --output-type dotenv "$(SOPS_ENV_FILE)"

sops-updatekeys:
	@set -euo pipefail; \
	test -n "$(SOPS_BIN)" || { echo "Error: sops no esta instalado." >&2; exit 1; }; \
	test -f "$(SOPS_ENV_FILE)" || { echo "Error: falta $(SOPS_ENV_FILE)." >&2; exit 1; }; \
	sops updatekeys --input-type dotenv "$(SOPS_ENV_FILE)"
