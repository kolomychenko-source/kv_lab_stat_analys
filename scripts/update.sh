#!/usr/bin/env bash
# Обновление kv_lab_stat_analys: резервная копия БД, получение изменений, пересборка.
set -euo pipefail
cd "$(dirname "$0")/.."

[ -f .env ] || { echo "ОШИБКА: нет .env. Сначала выполните ./setup-env.sh" >&2; exit 1; }

echo "1/3 Резервная копия БД..."
./scripts/backup-db.sh || { echo "⚠ Резервная копия не создана — обновление прервано." >&2; exit 1; }

if [ -d .git ]; then
  echo "2/3 Получение изменений из репозитория..."
  git pull --ff-only
else
  echo "2/3 Каталог не является репозиторием — шаг получения изменений пропущен."
fi

NEW_VERSION="$(cat VERSION 2>/dev/null || echo dev)"
if grep -q '^APP_VERSION=' .env; then
  sed -i "s/^APP_VERSION=.*/APP_VERSION=${NEW_VERSION}/" .env
else
  echo "APP_VERSION=${NEW_VERSION}" >> .env
fi

echo "3/3 Пересборка и перезапуск (миграции БД применяются при старте бэкенда)..."
docker compose up -d --build
docker compose ps
echo "✓ Обновлено до версии ${NEW_VERSION}"
