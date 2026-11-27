#!/usr/bin/env bash
# Первичная установка kv_lab_stat_analys: проверка Docker, генерация .env, запуск.
set -euo pipefail
cd "$(dirname "$0")/.."

command -v docker >/dev/null 2>&1 || { echo "ОШИБКА: Docker не установлен." >&2; exit 1; }
docker compose version >/dev/null 2>&1 || { echo "ОШИБКА: нужен плагин docker compose v2." >&2; exit 1; }

if [ ! -f .env ]; then
  ./setup-env.sh
else
  echo "Файл .env найден — используем существующие настройки."
fi

docker compose up -d --build
echo ""
echo "Ожидание готовности бэкенда..."
PORT="$(grep -E '^FRONTEND_PORT=' .env | cut -d= -f2)"
for i in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:${PORT:-23100}/health" >/dev/null 2>&1; then
    echo "✓ Сервис запущен: http://<IP-сервера>:${PORT:-23100}"
    exit 0
  fi
  sleep 2
done
echo "⚠ Сервис не ответил за 120 с. Смотрите логи: docker compose logs backend" >&2
exit 1
