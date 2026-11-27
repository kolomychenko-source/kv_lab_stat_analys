.PHONY: setup up down restart logs ps build test backup update

setup:
	./setup-env.sh

up:
	docker compose up -d --build

down:
	docker compose down

restart:
	docker compose restart

logs:
	docker compose logs -f --tail=200

ps:
	docker compose ps

build:
	docker compose build

test:
	cd backend && go vet ./... && go test ./...
	cd frontend && npm ci && npm run build

backup:
	./scripts/backup-db.sh

update:
	./scripts/update.sh
