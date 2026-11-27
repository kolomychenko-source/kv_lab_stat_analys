#!/usr/bin/env bash
# Резервная копия PostgreSQL в каталог backups/ (хранятся последние KEEP копий, по умолчанию 14).
set -euo pipefail
cd "$(dirname "$0")/.."
set -a; . ./.env; set +a

KEEP="${KEEP:-14}"
mkdir -p backups
FILE="backups/${DB_NAME}_$(date +%Y%m%d_%H%M%S).sql.gz"
docker compose exec -T db pg_dump -U "$DB_USER" -d "$DB_NAME" --no-owner --clean --if-exists | gzip > "$FILE"
echo "✓ Резервная копия: $FILE"
ls -1t backups/*.sql.gz 2>/dev/null | tail -n +"$((KEEP + 1))" | xargs -r rm -f
