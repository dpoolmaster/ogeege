COMPOSE = docker compose --project-directory . -f docker/docker-compose.yml

.PHONY: up upd down run migrate-up migrate-down db-reset seed test lint build templ verify-restore ngrok

up:
	$(COMPOSE) up

upd:
	$(COMPOSE) up -d

down:
	$(COMPOSE) down

run:
	go run ./cmd/server

migrate-up:
	go run ./cmd/migrate up

migrate-down:
	go run ./cmd/migrate down 1

db-reset:
#	./scripts/db-reset.sh $(ARGS)
	./scripts/db-reset.sh --skip-content

seed:
	go run ./cmd/seed

test:
	go test ./...

lint:
	golangci-lint run ./...

build:
	go build ./...

templ:
	@if find . -name '*.templ' -print -quit | grep -q .; then \
		templ generate; \
	else \
		echo "Нет .templ-файлов — генерация пропущена"; \
	fi

verify-restore:
	./scripts/verify-restore.sh $(ARGS)

ngrok:
	./scripts/ngrok.sh $(ARGS)
