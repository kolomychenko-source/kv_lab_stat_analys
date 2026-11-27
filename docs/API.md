# REST API — kv_lab_stat_analys

## Общие правила

- Базовый путь: `/api`
- Аутентификация: `Authorization: Bearer <JWT-токен>` (все маршруты, кроме `/health` и `/api/auth/login`)
- Формат: JSON (`Content-Type: application/json`)
- Ошибки возвращаются в виде `{"error":"<код>"}` (машинные коды)
- Роли: `user` — чтение и создание отчётов; `admin` — дополнительно управление справочниками, настройками, пользователями

## Аутентификация

### POST /api/auth/login
Вход в систему. Поддерживаются локальные учётные записи и LDAP.

**Тело запроса:**
```json
{ "username": "string", "password": "string" }
```
**Ответ 200:**
```json
{ "token": "<JWT>", "user": { "id": 1, "username": "...", "role": "admin", ... } }
```
**Ошибки:** `credentials_required`, `invalid_credentials`, `user_inactive`

### GET /api/auth/me
Информация о текущем пользователе и версии сервиса.

**Ответ 200:**
```json
{ "user": { ... }, "version": "0.1.0" }
```

## Мониторинг

### GET /health, GET /api/health
Статус сервиса и подключения к БД.

**Ответ 200:**
```json
{ "status": "ok", "db": true, "version": "0.1.0" }
```
Если БД недоступна: HTTP 503, `"status": "degraded"`.

## Справочники

### GET /api/tests
Список тестов из внутреннего справочника.

**Ответ 200:** `[{ "id", "code", "name", "unit", "description", "isActive", "createdAt" }]`

### GET /api/lis/tests?search=<строка>
Поиск теста в ЛИС по неполному коду или названию. Запрос проксируется через бэкенд с методом, указанным в настройке `lis_tests_method` (по умолчанию `get_lis_tests`).

**Ответ 200:** `[{ "lisId", "code", "name", "unit", "removed", "inCatalog" }]`

### GET /api/age-ranges
Список возрастных диапазонов.

**Ответ 200:** `[{ "id", "code", "name", "ageFrom", "ageTo", "sortOrder", "isActive" }]`

#### Управление тестами (только admin)

| Метод | Путь | Описание |
|---|---|---|
| POST | /api/tests | Создать тест |
| PUT | /api/tests/{id} | Обновить тест |
| DELETE | /api/tests/{id} | Удалить тест |
| POST | /api/tests/import | Импортировать из JSON-массива |
| POST | /api/tests/import-lis | Импортировать из ЛИС по результатам поиска |

#### Управление возрастными диапазонами (только admin)

| Метод | Путь | Описание |
|---|---|---|
| POST | /api/age-ranges | Создать диапазон |
| PUT | /api/age-ranges/{id} | Обновить диапазон |
| DELETE | /api/age-ranges/{id} | Удалить диапазон |

## Отчёты

### GET /api/reports
Список отчётов с фильтрацией.

**Query-параметры:** `test_code`, `sex` (0/1/2), `status`, `limit` (по умолчанию 50, макс. 500), `offset`

**Ответ 200:** `{ "items": [...], "total": N }`

### POST /api/reports
Создать и запустить отчёт (выполнение асинхронное, HTTP 202).

**Тело запроса:**
```json
{
  "testCode": "10-22F",
  "sex": 2,
  "dateFrom": "2026-01-01",
  "dateTo": "2026-01-07",
  "ageRangeIds": [1, 2, 3],
  "outlierMethod": "none",
  "outlierK": 0,
  "minDailyN": 0
}
```

| Поле | Тип | Описание |
|---|---|---|
| `testCode` | string | Код теста из справочника |
| `sex` | int | 0 — оба, 1 — мужской, 2 — женский |
| `dateFrom`/`dateTo` | YYYY-MM-DD | Период |
| `ageRangeIds` | []int | Список id возрастных диапазонов |
| `outlierMethod` | string | `none` (нет), `iqr` (Тьюки), `mad` (Хэмпел) |
| `outlierK` | float | Множитель: 0 = авто (1.5 для IQR, 3.0 для MAD) |
| `minDailyN` | int | Минимум результатов в день; дни с меньшим N исключаются из дневной динамики |

Параметры `outlier_method`, `outlier_k`, `min_daily_n` можно передавать также в query.

**Ответ 202:** `{ "id": 42 }`
**Ошибки:** `bad_json`, `bad_date_from`, `bad_date_to`, `bad_period`, `bad_sex`, `no_age_ranges`, `bad_outlier_k`, `bad_min_daily_n`, `test_not_found`

### GET /api/reports/{id}
Получить отчёт с полными данными (items, stats, observations).

**Ответ 200:** объект `Report` (см. `frontend/src/lib/types.ts`)

### GET /api/reports/{id}/items/{itemId}
Получить данные одного возрастного диапазона с наблюдениями.

### POST /api/reports/{id}/rerun
Перезапустить отчёт с теми же параметрами (включая сохранённые опции анализа).

**Ответ 202:** `{ "id": N }`

### DELETE /api/reports/{id}
Удалить отчёт (только admin).

## Анализ

### GET /api/reports/compare
Сравнение двух отчётов.

**Query-параметры:** `report_a` (id), `report_b` (id)

**Ответ 200:** объект `CompareResult` — общее сравнение и по каждому возрастному диапазону, флаги (оценка Ходжеса–Лемана, тест Манна–Уитни, Δ медианы в %, Δ bias index).

### GET /api/reports/trend
Тренд по серии отчётов (EWMA, CUSUM, правила Вестгарда).

**Query-параметры:**

| Параметр | Описание |
|---|---|
| `test_code` | Код теста |
| `sex` | 0/1/2 |
| `age_range_code` | Код возрастного диапазона (опционально) |
| `limit` | Количество последних отчётов (по умолчанию 26) |
| `outlier_method` | Фильтр выбросов (`none`/`iqr`/`mad`) |
| `outlier_k` | Множитель для фильтра |
| `min_daily_n` | Мин. N в день |

**Ответ 200:** объект `TrendResult` — точки ряда с z, EWMA, UCL/LCL, CUSUM+/−, нарушения правил, флаги.

## Расписания

### GET /api/schedules
Список расписаний регулярных отчётов.

**Ответ 200:** `[{ "id", "name", "testCode", "sex", "periodType", "cronExpr", "isActive", "nextRunAt", "lastRunAt", "lastStatus", "lastReportId" }]`

#### Управление расписаниями (только admin)

| Метод | Путь | Описание |
|---|---|---|
| POST | /api/schedules | Создать расписание |
| PUT | /api/schedules/{id} | Обновить расписание |
| DELETE | /api/schedules/{id} | Удалить расписание |
| POST | /api/schedules/{id}/run | Запустить немедленно |

**Поля расписания:** `name`, `testId`, `sex`, `ageRangeIds`, `periodType` (`prev_week`/`prev_month`/`last_7_days`/`last_14_days`/`last_30_days`), `cronExpr` (5 полей), `isActive`

## Настройки (только admin)

### GET /api/admin/settings
Все настройки системы. Значения секретов не раскрываются (возвращается только флаг `isSet`).

### PUT /api/admin/settings
Обновить одну или несколько настроек. Тело: `[{ "key": "...", "value": "..." }]`

#### Ключи настроек

| Ключ | Описание |
|---|---|
| `lis_api_url` | URL API ЛИС |
| `lis_api_key` | Ключ API ЛИС (секрет) |
| `lis_api_method` | Метод получения статистики (по умолчанию `get_lis_test_stats_by_sex_age`) |
| `lis_tests_method` | Метод поиска тестов (по умолчанию `get_lis_tests`) |
| `lis_timeout_sec` | Таймаут запроса к ЛИС в секундах |
| `ldap_enabled` | Включить аутентификацию через LDAP |
| `ldap_host`, `ldap_port`, `ldap_use_tls` | Параметры подключения к LDAP |
| `ldap_base_dn`, `ldap_bind_dn`, `ldap_bind_password` | Привязка LDAP |
| `ldap_user_filter` | Фильтр поиска пользователя (по умолчанию `(sAMAccountName=%s)`) |
| `ldap_auto_create` | Автосоздавать пользователей из LDAP |
| `analysis_min_n` | Минимальный N для расчёта статистики (по умолчанию 30) |
| `analysis_bias_index_threshold` | Порог bias index в п.п. (по умолчанию 10) |
| `analysis_shift_threshold_pct` | Порог сдвига медианы в % (по умолчанию 10) |
| `analysis_p_value` | Порог p-value для статзначимости (по умолчанию 0.01) |
| `analysis_ewma_lambda` | Коэффициент EWMA λ (по умолчанию 0.2) |
| `analysis_baseline_points` | Число точек базовой линии тренда (по умолчанию 4) |

### POST /api/admin/settings/test-lis
Проверить соединение с API ЛИС.

**Ответ 200:** `{ "ok": true/false, "elapsedMs": N, "count": N, "error": "..." }`

### POST /api/admin/settings/test-ldap
Проверить соединение с LDAP.

**Ответ 200:** `{ "ok": true/false, "details": "...", "error": "..." }`

## Пользователи (только admin)

| Метод | Путь | Описание |
|---|---|---|
| GET | /api/admin/users | Список пользователей |
| POST | /api/admin/users | Создать локального пользователя |
| PUT | /api/admin/users/{id} | Обновить пользователя (роль, пароль, активность) |
| DELETE | /api/admin/users/{id} | Удалить пользователя |

## Коды ошибок

| Код | HTTP | Описание |
|---|---|---|
| `unauthorized` | 401 | Нет или невалидный токен |
| `invalid_credentials` | 401 | Неверный логин или пароль |
| `user_inactive` | 403 | Пользователь деактивирован |
| `forbidden` | 403 | Недостаточно прав (требуется admin) |
| `not_found` | 404 | Объект не найден |
| `duplicate` | 409 | Нарушение уникальности (например, код теста уже есть) |
| `in_use` | 409 | Объект используется (нарушение FK) |
| `bad_json` | 400 | Некорректный JSON в теле запроса |
| `bad_outlier_k` | 400 | Некорректный множитель фильтра выбросов |
| `bad_min_daily_n` | 400 | Некорректный minDailyN |
| `internal_error` | 500 | Внутренняя ошибка сервера |

## Методы API ЛИС

Запросы к ЛИС выполняются только с бэкенда, ключ передаётся в заголовке `Authorization: Bearer <lis_api_key>`.

### get_lis_test_stats_by_sex_age
Возвращает статистику результатов пациентов по тесту, полу и возрасту.

**URL:** `GET /api/v1/query?method=get_lis_test_stats_by_sex_age&TestCode=10-22F&Sex=2&AgeFrom=18&AgeTo=49&DateFrom=01.01.2026&DateTo=07.01.2026`

**Параметры:** `TestCode`, `Sex` (1/2; не передаётся при Sex=0), `AgeFrom`, `AgeTo`, `DateFrom`/`DateTo` (dd.MM.yyyy)

**Ответ:** Текстовый префикс + JSON-объект с полями:
- `filterParams` — переданные фильтры
- `count` — количество результатов
- `min`/`max`/`avg`/`medianValue` — агрегаты
- `normal`/`low`/`high`/`noNormCount` — количество по статусам нормы
- `values[]` — массив результатов: `{age, sex, requestDate, value, valueRaw, unit, normLow, normHigh, normStatus}`

### get_lis_tests
Поиск теста по неполному коду или названию.

**URL:** `GET /api/v1/query?method=get_lis_tests&Search=10-D`

**Ответ:** Текстовый префикс (формат «тесто / Строк: N / Время: ...ms / table_json») + `[{"result":"[...]"}]` — JSON-массив строкой. Бэкенд разбирает обе формы.

**Поля теста:** `id`, `code`, `name`, `engName`, `mnemonics`, `alphaCode`, `format`, `resultTypeName`, `description`, `rank`, `unit`, `removed`
