#!/usr/bin/env bash
# Интерактивная генерация файла .env для kv_lab_stat_analys
# (статистика результатов ЛИС, выявление отклонений аналитической системы).
set -euo pipefail

cd "$(dirname "$0")"
ENV_FILE=".env"
INFO_FILE="SETUP_INFO.txt"
VERSION="$(cat VERSION 2>/dev/null || echo 0.2.0)"

echo "=================================================="
echo "  kv_lab_stat_analys v${VERSION} — настройка окружения"
echo "=================================================="

if ! command -v openssl >/dev/null 2>&1; then
  echo "ОШИБКА: требуется openssl для генерации секретов." >&2
  exit 1
fi

if [ -f "$ENV_FILE" ]; then
  echo ""
  echo "ВНИМАНИЕ: файл .env уже существует."
  echo "  Если БД уже инициализирована, новый DB_PASSWORD не подойдёт к существующему тому,"
  echo "  а новый SETTINGS_ENC_KEY сделает нечитаемыми сохранённые в Настройках API-ключ и пароль LDAP."
  read -rp ".env уже существует. Перезаписать? [y/N]: " ans
  [[ "${ans:-N}" =~ ^[Yy]$ ]] || { echo "Отменено."; exit 0; }
  cp "$ENV_FILE" "${ENV_FILE}.bak.$(date +%Y%m%d%H%M%S)"
  echo "  Резервная копия старого .env сохранена."
fi

# Возвращает 0, если порт СВОБОДЕН, и 1, если ЗАНЯТ.
port_is_free() {
  local port="$1"
  if command -v ss >/dev/null 2>&1; then
    if ss -tlnH 2>/dev/null | awk '{print $4}' | grep -qE "[:.]${port}\$"; then return 1; fi
    return 0
  fi
  if command -v lsof >/dev/null 2>&1; then
    if lsof -iTCP:"${port}" -sTCP:LISTEN >/dev/null 2>&1; then return 1; fi
    return 0
  fi
  if command -v nc >/dev/null 2>&1; then
    if nc -z 127.0.0.1 "${port}" >/dev/null 2>&1; then return 1; fi
    return 0
  fi
  return 0
}

# $1 — пояснение, $2 — значение по умолчанию, $3 — имя переменной.
ask_port() {
  local prompt="$1" def="$2" __varname="$3" value
  while true; do
    echo ""
    echo "  ${prompt}"
    read -rp "  Порт [${def}]: " value
    value=${value:-$def}
    if ! [[ "$value" =~ ^[0-9]+$ ]] || [ "$value" -lt 1 ] || [ "$value" -gt 65535 ]; then
      echo "  ⚠ Некорректный номер порта, попробуйте снова."
      continue
    fi
    if port_is_free "$value"; then
      echo "  ✓ Порт ${value} свободен."
    else
      echo "  ⚠ ВНИМАНИЕ: порт ${value} уже занят на этом хосте!"
      read -rp "  Всё равно использовать порт ${value}? [y/N]: " ok
      [[ "${ok:-N}" =~ ^[Yy]$ ]] || continue
    fi
    printf -v "$__varname" '%s' "$value"
    break
  done
}

gen_password() { openssl rand -base64 48 | tr -dc 'A-Za-z0-9' | head -c "${1:-24}"; }

# 1. PostgreSQL
echo ""
read -rp "Имя БД [kv_lab_stat]: " DB_NAME
DB_NAME=${DB_NAME:-kv_lab_stat}
read -rp "Пользователь БД [kv_lab_stat]: " DB_USER
DB_USER=${DB_USER:-kv_lab_stat}
DB_PASSWORD="$(gen_password 24)"

# 2. Порты
echo ""
echo "── Порты на хосте ─────────────────────────────────"
ask_port "Веб-интерфейс (nginx, через него же /api)" "23100" FRONTEND_PORT
ask_port "PostgreSQL (публикуется только на 127.0.0.1 — для резервного копирования/отладки)" "25433" DB_EXTERNAL_PORT

# 3. Часовой пояс
echo ""
read -rp "Часовой пояс [Europe/Moscow]: " APP_TIMEZONE
APP_TIMEZONE=${APP_TIMEZONE:-Europe/Moscow}

# 4. Пароль администратора
echo ""
read -rsp "Пароль локального пользователя admin (Enter — сгенерировать): " ADMIN_PASSWORD
echo ""
GENERATED_ADMIN="нет"
if [ -z "${ADMIN_PASSWORD}" ]; then
  ADMIN_PASSWORD="$(gen_password 16)"
  GENERATED_ADMIN="да"
fi

JWT_SECRET="$(openssl rand -hex 32)"
SETTINGS_ENC_KEY="$(openssl rand -hex 32)"

umask 077
cat > "$ENV_FILE" <<ENVEOF
# Сгенерировано setup-env.sh $(date '+%Y-%m-%d %H:%M:%S')
COMPOSE_PROJECT_NAME=kv_lab_stat_analys
APP_VERSION=${VERSION}
APP_TIMEZONE=${APP_TIMEZONE}

FRONTEND_PORT=${FRONTEND_PORT}
DB_EXTERNAL_PORT=${DB_EXTERNAL_PORT}

DB_NAME=${DB_NAME}
DB_USER=${DB_USER}
DB_PASSWORD=${DB_PASSWORD}

JWT_SECRET=${JWT_SECRET}
JWT_TTL_HOURS=12
SETTINGS_ENC_KEY=${SETTINGS_ENC_KEY}

ADMIN_INITIAL_PASSWORD=${ADMIN_PASSWORD}

SCHEDULER_ENABLED=true
ENVEOF

cat > "$INFO_FILE" <<INFOEOF
kv_lab_stat_analys v${VERSION} — данные установки ($(date '+%Y-%m-%d %H:%M:%S'))
ХРАНИТЕ ЭТОТ ФАЙЛ В БЕЗОПАСНОМ МЕСТЕ И УДАЛИТЕ С СЕРВЕРА ПОСЛЕ СОХРАНЕНИЯ.

Веб-интерфейс:      http://<IP-сервера>:${FRONTEND_PORT}
Логин:              admin
Пароль:             ${ADMIN_PASSWORD} (сгенерирован: ${GENERATED_ADMIN})

PostgreSQL:         127.0.0.1:${DB_EXTERNAL_PORT}
  БД:               ${DB_NAME}
  Пользователь:     ${DB_USER}
  Пароль:           ${DB_PASSWORD}

API-ключ ЛИС и параметры LDAP задаются после входа: Администрирование → Настройки
(у каждого раздела есть кнопка «Проверить соединение»).
INFOEOF
chmod 600 "$ENV_FILE" "$INFO_FILE"

echo ""
echo "=================================================="
echo "  ✓ Файл .env создан, учётные данные записаны в ${INFO_FILE}"
echo "    (храните его в безопасном месте)."
echo ""
echo "  Запуск:   docker compose up -d --build"
echo "  Адрес:    http://<IP-сервера>:${FRONTEND_PORT}  (логин admin)"
echo "=================================================="
