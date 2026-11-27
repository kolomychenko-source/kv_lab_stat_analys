# Установка и эксплуатация

## Быстрый старт

**Linux / macOS (bash):**
```bash
./setup-env.sh          # интерактивно создаёт .env (порты, БД, пароль admin, секреты)
./scripts/install.sh    # docker compose build + up
```

**Windows (Docker Desktop + WSL2):**
```bat
setup-env.bat           # запускает setup-env.ps1 (вся логика там), создаёт .env
docker compose up -d --build
```
Требования для Windows: [Docker Desktop](https://docs.docker.com/desktop/install/windows-install/) с WSL2. Windows PowerShell 5.1 (входит в Windows 10/11) или [pwsh 7+](https://aka.ms/powershell). Политику выполнения менять не нужно: `setup-env.bat` запускает скрипт с `-ExecutionPolicy Bypass`.

Интерфейс: `http://<сервер>:23100` (на Windows — `http://localhost:23100`). Учётные данные сохраняются в `SETUP_INFO.txt`.

## Сервисы docker-compose
| Сервис | Образ | Порт |
|---|---|---|
| db | postgres:16-alpine, volume `db_data` | 127.0.0.1:25433 |
| backend | Go, :8080 (только внутри сети compose) | — |
| frontend | nginx, проксирует /api на backend | 23100 |

## Обслуживание
- `./scripts/update.sh` — обновить код из git, пересобрать и перезапустить сервисы. Миграции goose применяются при старте backend.
- `./scripts/backup-db.sh` — сделать дамп в `backups/` (хранятся последние 14).
- `./scripts/restore-db.sh <файл>` — восстановить БД из дампа.
- `make logs`, `make ps`, `make restart`.

## Важно
- **SETTINGS_ENC_KEY** шифрует секреты в БД (API-ключ ЛИС, пароль LDAP). Если ключ потерять или сменить, сохранённые секреты придётся ввести заново.
- Если `.env` уже существует, `setup-env.sh` сначала делает его резервную копию.
- API ЛИС, LDAP и пороги анализа задаются в разделе **Настройки** (только администратор). Для ЛИС и LDAP есть кнопки «Проверить соединение».

## Методы API ЛИС
- `get_lis_test_stats_by_sex_age` — параметры DateFrom/DateTo (dd.MM.yyyy), AgeFrom/AgeTo, TestCode, Sex (1 — муж., 2 — жен.; если пол «оба», параметр не передаётся).
- `get_lis_tests&Search=<часть кода или названия>` — список тестов. Ответ может начинаться с текстового префикса; JSON-массив приходит упакованным в строку `[{"result":"[...]"}]`. Бэкенд разбирает оба варианта.

Ключ передаётся только в заголовке `Authorization: Bearer …`, вызовы выполняются только с бэкенда.
