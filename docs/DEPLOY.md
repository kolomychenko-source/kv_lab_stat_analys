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

## Версионирование
Используется [SemVer](https://semver.org/lang/ru/) `MAJOR.MINOR.PATCH`:
- **MAJOR** — несовместимые изменения API или схемы БД (требуют ручных действий при обновлении);
- **MINOR** — новый функционал, в том числе с новыми миграциями goose;
- **PATCH** — исправления без нового функционала.

Версия повышается при каждом выпуске на стенд или прод. Порядок:
1. Изменить версию в `VERSION`, `frontend/package.json` (поле `version`), `.env.example` (`APP_VERSION`) и в `.env` стенда (`APP_VERSION`).
2. Добавить раздел в `CHANGELOG.md` и обновить строку версии в `ROADMAP.md`.
3. Закоммитить и поставить git-тег `vX.Y.Z`: `git tag -a vX.Y.Z -m "vX.Y.Z" && git push origin main --tags`.

Текущая версия отдаётся в `GET /api/health` (поле `version`) и показывается внизу бокового меню.

## Важно
- **SETTINGS_ENC_KEY** шифрует секреты в БД (API-ключ ЛИС, пароль LDAP). Если ключ потерять или сменить, сохранённые секреты придётся ввести заново.
- Если `.env` уже существует, `setup-env.sh` сначала делает его резервную копию.
- API ЛИС, LDAP и пороги анализа задаются в разделе **Настройки** (только администратор). Адрес API ЛИС вводится как полный URL эндпоинта, например `http://192.168.29.137:6060/api/v1/query` — если указан только хост (без пути), путь `/api/v1/query` подставляется автоматически. Для ЛИС и LDAP есть кнопки «Проверить соединение».

## Методы API ЛИС
- `get_lis_test_stats_by_sex_age` — параметры DateFrom/DateTo (dd.MM.yyyy), AgeFrom/AgeTo, TestCode, Sex (1 — муж., 2 — жен.; параметр обязателен — при выборе «оба пола» сервис делает два запроса, Sex=1 и Sex=2, и объединяет результаты).
- `get_lis_tests&Search=<часть кода или названия>` — список тестов. Ответ может начинаться с текстового префикса; JSON-массив приходит упакованным в строку `[{"result":"[...]"}]`. Бэкенд разбирает оба варианта.

Ключ передаётся только в заголовке `Authorization: Bearer …`, вызовы выполняются только с бэкенда.

## Запуск с тестовым API ЛИС (mock)

```bash
docker compose -f docker-compose.yml -f docker-compose.mock.yml -p kv_lab_stat_analys up -d --build
```

Затем: «Администрирование → Настройки → API ЛИС» → адрес `http://mock-lis:8080/api/v1/query` (полный URL эндпоинта, не просто `http://mock-lis:8080`), API-ключ — любой непустой
(или значение `MOCK_LIS_API_KEY` из `.env`, если задано) → «Проверить соединение». Порт mock-lis наружу не публикуется.
Тесты mock: 64-01, 10-D, 11-ALT, 12-HGB, 13-TSH, 14-CREA, 15-CHOL. Данные детерминированные; в ISO-неделях с номером,
кратным 4, значения смещены вверх на 5–15 % — сдвиг виден в «Сравнении» и «Динамике». Формат ответа — как у реальной ЛИС
(`filterParams, count, minValue, maxValue, avgValue, medianValue, normalCount, lowCount, highCount, noNormCount, values[...]`).

## Мониторинг КВАНИТОРИГ

1. «Администрирование → Настройки → Мониторинг (КВАНИТОРИГ)» → включить экспорт (токен выпускается автоматически).
2. Скопировать базовый URL `http://<хост>:<FRONTEND_PORT>/api/v1/log-export` и токен, указать их в КВАНИТОРИГ.
3. Проверка:

```bash
# Описание системы, подсистем и структуры логов
curl -H "Authorization: Bearer <token>" http://<хост>:23100/api/v1/log-export/info
# Состояние системы (версии, модули, нагрузка, ресурсы)
curl -H "Authorization: Bearer <token>" http://<хост>:23100/api/v1/log-export/status
# Логи за последние 7 дней (только ошибки и предупреждения)
curl -H "Authorization: Bearer <token>" "http://<хост>:23100/api/v1/log-export/logs?days=7&filter=errors&limit=100"
```

Необязательные переменные backend: `APP_COMMIT`, `APP_BUILT_AT` (попадают в `build` ответов info/status).
Срок хранения журнала и статистики, минимальный уровень записи в БД — раздел «Журнал событий» в Настройках.
