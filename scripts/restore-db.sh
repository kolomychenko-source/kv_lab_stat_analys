#!/usr/bin/env bash
# Восстановление PostgreSQL из файла резервной копии (.sql.gz или .sql).
set -euo pipefail
cd "$(dirname "$0")/.."
[ $# -eq 1 ] || { echo "Использование: $0 backups/<файл>.sql.gz" >&2; exit 1; }
FILE="$1"
[ -f "$FILE" ] || { echo "ОШИБКА: файл $FILE не найден" >&2; exit 1; }
set -a; . ./.env; set +a

read -rp "Текущие данные БД ${DB_NAME} будут заменены. Продолжить? [y/N]: " ans
[[ "${ans:-N}" =~ ^[Yy]$ ]] || { echo "Отменено."; exit 0; }

docker compose stop backend
if [[ "$FILE" == *.gz ]]; then
  gunzip -c "$FILE" | docker compose exec -T db psql -v ON_ERROR_STOP=1 -U "$DB_USER" -d "$DB_NAME"
else
  docker compose exec -T db psql -v ON_ERROR_STOP=1 -U "$DB_USER" -d "$DB_NAME" < "$FILE"
fi
docker compose start backend
echo "✓ БД восстановлена из $FILE"
