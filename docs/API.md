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
  "testId": 5,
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
| `testId` | int | id теста из справочника (`GET /api/tests`) |
| `sex` | int | 0 — оба, 1 — мужской, 2 — женский |
| `dateFrom`/`dateTo` | YYYY-MM-DD | Период |
| `ageRangeIds` | []int | Список id возрастных диапазонов |
| `outlierMethod` | string | `none` (нет), `iqr` (Тьюки), `mad` (Хэмпел) |
| `outlierK` | float | Множитель: 0 = авто (1.5 для IQR, 3.0 для MAD) |
| `minDailyN` | int | Минимум результатов в день; дни с меньшим N исключаются из дневной динамики |
| `equipment` | object | Необязательно: прибор из справочника ЛИС (`GET /api/lis/equipment`) — `{id, code, name}`. Если задан, в каждый запрос к ЛИС добавляется `EquipmentId`, а ответ дополнительно фильтруется по прибору на стороне сервиса. Без поля — все приборы |

Параметры `outlier_method`, `outlier_k`, `min_daily_n` можно передавать также в query.

**Ответ 202:** `{ "id": 42 }`

Каждый возрастной диапазон — отдельный запрос к ЛИС с одной парой `AgeFrom`/`AgeTo`; при `sex=0` на каждый диапазон выполняются два запроса (`Sex=1` и `Sex=2`). При ошибке ЛИС в журнал (модуль `lis`) пишутся параметры отчёта, HTTP-статус, URL (без ключа), время ответа, `Content-Type`, `X-Request-Id` и первые 4000 символов тела ответа.

**Ошибки:** `bad_json`, `bad_date_from`, `bad_date_to`, `bad_period`, `bad_sex`, `no_age_ranges`, `bad_outlier_k`, `bad_min_daily_n`, `bad_equipment` (id ≤ 0), `test_not_found`

В ответах `GET /api/reports` и `GET /api/reports/{id}` поле `equipment` — `{id, code, name}` выбранного прибора или `null` (все приборы).

### GET /api/reports/{id}
Получить отчёт с полными данными (items, stats, observations).

**Ответ 200:** объект `Report` (см. `frontend/src/lib/types.ts`)

Анализаторы в ответах отчётов:
- `items[].observations[]` — к полям наблюдения добавлены `equipment` (название анализатора) и `equipmentId` (id из `byEquipment`; отсутствует, если неизвестен). В старых отчётах полей нет.
- `items[].stats.byEquipment[]` — разбивка по анализаторам (после фильтра выбросов, отсортирована по убыванию N): `{key, equipmentId, equipment, label, n, median, mean, high, low, pctHigh, pctLow, biasIndex, medianDiff, medianDiffPct}`. `key` — `id:<equipmentId>`, `name:<название>` (id неизвестен) или `""` (анализатор не указан); `label` — название для показа, при совпадении названий у разных приборов — с id: `Mindray BS800 (id 67097919)`; `medianDiff` — медиана прибора минус общая медиана пункта, `medianDiffPct` — то же в % от общей медианы (null при нулевой медиане). Поле отсутствует, если у наблюдений нет данных об анализаторе (старые отчёты). Разбивка рассчитывается при выполнении отчёта; для старых отчётов появится после перезапуска (`/rerun`).

### GET /api/reports/{id}/items/{itemId}
Получить данные одного возрастного диапазона с наблюдениями.

Используется также блоком «Ручной референс по возрастным группам» на странице отчёта: наблюдения всех готовых позиций загружаются при раскрытии блока, доли в норме/выше/ниже по ЛИС и по ручным границам считаются на клиенте (выбросы исключаются по `stats.filterLow`/`filterHigh`). Ручные границы не сохраняются на сервере, новых эндпоинтов нет.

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

## Справочник приборов ЛИС

### GET /api/lis/equipment
Список анализаторов из ЛИС (метод `get_lis_equipment`, настройка `lis_equipment_method`). Требует авторизации. Ответ кэшируется на сервере на 5 минут (ключ — URL ЛИС, метод, поиск, `only_active`).

**Query:** `search` — поиск по коду/названию (передаётся в ЛИС как `Search`); `only_active` — `1` (по умолчанию) / `0` (передаётся как `OnlyActive`).

**Ответ 200:** массив `[{ "id": 167778411, "code": "54", "name": "Alifax Roller-20", "model": "", "producer": "", "removed": false, "disabled": false }]`

Ошибки: `lis_url_not_set` (400); ошибка ЛИС — 502 `{error: "lis_request_failed", details}`. Запрос пишется в журнал запросов (kind `lis_equipment`).

## Референсные интервалы (РИ-1, РИ-2)

Расчёт собственных P2,5/P97,5 по данным ЛИС и сравнение с нормами производителя (`normLow`/`normHigh` из values[]). Методика — [REFERENCE_INTERVALS_DESIGN.md](REFERENCE_INTERVALS_DESIGN.md). Расчёт идёт в фоне: данные загружаются из ЛИС помесячно по каждой возрастной группе (`get_lis_test_stats_by_sex_age`, kind `lis_stats` с `riStudyId` в params), итог фиксируется событием kind `ri_study`.

### POST /api/ri/studies
Создать исследование и запустить расчёт.

```json
{ "testCode": "64-01", "sex": 2, "periodFrom": "2025-12-01", "periodTo": "2026-11-30",
  "ageGroups": [{ "min": 18, "max": 29, "label": "18–29", "manufLow": 0.35, "manufHigh": 2.6 }, { "min": 60, "max": 120, "label": "60+" }],
  "equipment": { "id": 167778411, "code": "54", "name": "Alifax Roller-20" } }
```

- `sex` — 1 или 2 (оба пола не допускаются); период — не более 24 мес. (731 день);
- `ageGroups` — 1–10 непересекающихся групп, возраст 0–120, `min ≤ max`;
- `manufLow` / `manufHigh` — необязательные границы РИ производителя для группы (число ≥ 0; можно задать одну или обе; при обеих `manufLow < manufHigh`, иначе `bad_manuf_ref`). Если граница задана, широкое отсечение по этой стороне (×/÷ `cutFactor`) считается от неё вместо нормы ЛИС, и в результат группы добавляется `manuf`;
- `equipment` — необязательно: прибор из справочника ЛИС (`GET /api/lis/equipment`), `{id, code, name}`. Если задан, запросы к ЛИС идут с `EquipmentId`, `analyzer` исследования = название прибора. Без него расчёт ведётся отдельно по каждому анализатору (значения без анализатора — отдельная группа «не указан»);
- `analyzer` — устаревший фильтр по названию анализатора (`values[].equipment`); по-прежнему принимается, если `equipment` не задан.

**Ответ 202:** `{ "id": 1, "status": "pending" }`. Ошибки: `bad_test_code`, `bad_sex`, `bad_date_from`, `bad_date_to`, `bad_period`, `bad_age_groups`, `age_groups_overlap`, `bad_manuf_ref`, `bad_equipment` (400), `test_not_found` (404).

### GET /api/ri/studies
Список исследований (без результата), новые сверху, до 500.

**Ответ 200:** `{ "items": [{ "id", "testCode", "testName", "sex", "ageGroups", "analyzer", "equipment", "periodFrom", "periodTo", "params", "status", "error", "createdBy", "createdAt", "finishedAt" }], "total" }`. `status`: `pending` | `running` | `done` | `error` (`error: "interrupted"` — расчёт прерван перезапуском сервера).

### GET /api/ri/studies/{id}
Карточка исследования + `result` (после `done`):

- `params` — `{cutFactor: 3, bootstrap: 2000, seed: 42, minN: 40}`; `totalN`; `analyzers[]`; `warnings[]` — общие предупреждения;
- `sets[]` — по одному на анализатор: `{analyzer, nRaw, groups[], partition, tml, warnings[]}`;
- `groups[]` — `{label, min, max, unit, nRaw, nCut, n, median, mean, sd, insufficient, lis:{low, high, spread, noNormN}, nonparametric:{low, high, lowCi, highCi, ciRatio, reliable, bootstrap}, parametric:{method (boxcox|horn_pesce), lambda, shift, mean, sd, low, high, ad, adP, normal, tukeyOut}, compare:{biasLow, biasHigh, nAboveHigh, nBelowLow, pctAboveHigh, pctBelowLow, chi2, pValue, pctAboveCalcHigh, conclusion, conclusionLow}, manuf, cutLowBasis, cutHighBasis}`;
- `manuf` — сравнение с границами производителя (`null`, если в группе не заданы): `{low, high, biasLow (P2,5 − manufLow), biasHigh (P97,5 − manufHigh), nAboveHigh, nBelowLow, pctAboveHigh, pctBelowLow, chi2, pValue, conclusion, conclusionLow}`; доли — по всем значениям группы до отсечения, χ² — для доли выше `manufHigh` (H0: 2,5%); выводы: `manuf_too_low` (граница производителя занижена), `manuf_too_high` (завышена), `agrees`, `insufficient`, `no_norm` (граница не задана);
- `cutLowBasis` / `cutHighBasis` — от чего считалось широкое отсечение: `manuf` | `lis` | `none`;
- `conclusion`/`conclusionLow`: `lis_too_low` (норма ЛИС занижена), `lis_too_high` (завышена), `agrees` (норма внутри 90% ДИ), `insufficient`, `no_norm`;
- `partition` — `{kruskalWallis:{h, df, pValue}, sdr, pairs:[{a, b, adjacent, dunnZ, dunnP, cohenD, hbZ, hbZCrit, sdRatio, hbSplit, split, decision}], lahti:[{group, n, pctBelow, pctAbove, split, smallN}], decision (split|merge), reasons[]}`;
- `tml` — косвенный метод на всей выборке набора: `{n, lambda, shift, mu, sigma, healthyMean, healthyShare, windowLow, windowHigh, windowN, low, high, chi2, df, candidates, components, histogram:[{lo, hi, mid, count, model}], suitable}`;
- `warnings[]` — `{level: info|warn|alert, code, group?, params?}`; коды: `pregnancy_not_excluded`, `repeats_not_excluded`, `analyzer_missing`, `multiple_analyzers`, `analyzer_not_found`, `no_data`, `partition_skipped`, `tml_small_n`, `tml_skipped`, `tml_failed`, `tml_unsuitable_share`, `tml_low_healthy`, `lis_norm_spread`, `lis_high_share` (доля выше нормы > 50% — данные могут быть смещены), `precut`, `insufficient`, `small_n`, `ci_unreliable`, `nonnormal`.

Нечисловые значения (NaN) отдаются как `null`.

### DELETE /api/ri/studies/{id}
Удалить исследование (автор или admin). **Ответ 204**; чужое исследование — `forbidden` (403).

## Настройки (только admin)

### GET /api/admin/settings
Все настройки системы. Значения секретов не раскрываются (возвращается только флаг `isSet`).

### PUT /api/admin/settings
Обновить одну или несколько настроек. Тело — объект `{ "<ключ>": "<значение>", ... }`, например `{ "lis_timeout_sec": "60" }`

#### Ключи настроек

Журнал: `log_db_min_level`, `log_retention_days`, `login_stats_retention_days`, `query_stats_retention_days`. Обслуживание БД: `pg_stat_reset_daily` (`true|false`). Экспорт (`log_export_enabled`, `log_export_token`) меняется только через `/api/admin/log-export`.


| Ключ | Описание |
|---|---|
| `lis_api_url` | Полный URL эндпоинта API ЛИС, например `http://192.168.29.137:6060/api/v1/query` |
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

## Журнал событий (только admin)

### GET /api/admin/logs
Параметры: `level` (список кодов через запятую — точные уровни), `min_level` (debug|info|warning|error|critical — уровень и выше),
`module` (список), `q` (поиск по тексту), `from`/`to` (YYYY-MM-DD), `limit` (до 1000, по умолчанию 100), `offset`.
Ответ: `{items:[{id, ts, level, module, message, details, requestId, userId, username, path, status}], total, limit, offset}` — новые сверху.

Примечание: в `GET /api/reports/{id}` поле `items[].stats` равно `null`, пока позиция не рассчитана (статус не `done`).

### DELETE /api/admin/logs
Удаляет все записи журнала `system_logs`. Ответ: `{deleted}` — число удалённых записей.
После очистки в журнал пишется событие уровня warning (модуль `admin`): «журнал очищен пользователем <логин>».

### GET /api/admin/logs/meta
`{levels, modules, retentionDays, statsRetentionDays, minLevel, total, errors24h, dropped}`.

## Статистика (только admin)

Без `from`/`to` сводки строятся за последние 30 дней. Даты — `YYYY-MM-DD`.

| Метод | Параметры | Ответ |
|---|---|---|
| GET /api/admin/stats/logins | from, to, username, success, limit, offset | `{items:[{id, ts, username, userId, success, reason, authSource, ip, userAgent}], total, limit, offset}` |
| GET /api/admin/stats/logins/summary | from, to | `{total, success, failed, uniqueUsers, byDay[{day, success, failed}], byUser[...], failedByIp[{ip, failed}]}` |
| GET /api/admin/stats/queries | from, to, kind, user_id, test_code, success, limit, offset | `{items:[{id, ts, userId, username, kind, testCode, params, durationMs, rows, success, error}], total, limit, offset}` |
| GET /api/admin/stats/queries/summary | from, to | `{total, failed, avgDurationMs, p95DurationMs, totalRows, byKind, byDay, topTests, byUser}` (элементы `{key, label?, count, failed, avgMs, rows}`) |

Причины неудачного входа (`reason`): invalid_credentials, user_inactive, ldap_unavailable, internal_error, credentials_required.
Типы запросов (`kind`): lis_stats, lis_tests, report_build, report_rerun, compare, trend, schedule, ri_study.

## Обслуживание БД (только admin)

### GET /api/admin/maintenance
Состояние регламентных заданий и сроки хранения:
`{jobs:[{job, cron, enabled, nextRunAt, running, lastRunAt, lastStatus(ok|error|""), lastMessage, durationMs}], tz, pgStat, settings:{log_retention_days, login_stats_retention_days, query_stats_retention_days, pg_stat_reset_daily}}`.

Задания (cron в часовом поясе `APP_TIMEZONE`):

| job | расписание | что делает |
|---|---|---|
| `cleanup_logs` | `0 3 * * *` | удаляет из `system_logs`, `login_events`, `query_events` записи старше `log_retention_days` / `login_stats_retention_days` / `query_stats_retention_days` |
| `vacuum_analyze` | `0 2 * * 0` | `VACUUM (ANALYZE)` для каждой таблицы схемы public поочерёдно |
| `reindex` | `30 2 * * 0` | `REINDEX TABLE CONCURRENTLY` для каждой таблицы (вне транзакции) |
| `pg_stat_reset` | `30 3 * * *` | `SELECT pg_stat_statements_reset()`, только при `pg_stat_reset_daily=true` |

Результат каждого задания пишется в журнал с модулем `db-maintenance`.

### POST /api/admin/maintenance/run
Тело `{"job": "cleanup_logs" | "vacuum_analyze" | "reindex" | "pg_stat_reset"}`. Запускает задание в фоне, ответ **202** `{job, status:"accepted"}`.
Ошибки: 400 `unknown_job`, 409 `job_already_running`.

### GET /api/admin/db/stats
Топ-20 запросов из `pg_stat_statements` по `mean_exec_time DESC` (только текущая БД):
`{available, items:[{query, calls, mean_exec_time, total_exec_time, stddev_exec_time, rows}]}` (время — мс).
`available=false` и пустой список, если расширение не установлено или не загружено через `shared_preload_libraries`.

## Экспорт журнала для КВАНИТОРИГ

### Управление (только admin)
| Метод | Описание |
|---|---|
| GET /api/admin/log-export | `{enabled, hasToken, basePath, endpoints}` |
| PUT /api/admin/log-export | `{enabled}`; при первом включении токен выпускается автоматически |
| GET /api/admin/log-export/token | `{token}` — показать токен (действие пишется в журнал) |
| POST /api/admin/log-export/token/rotate | `{token}` — перевыпуск, старый перестаёт работать |
| POST /api/admin/log-export/test | Самопроверка: `{ok, httpStatus, elapsedMs, status, dbVersion, modules}` или `{ok:false, error, details}` |

### Публичные эндпоинты (стандарт экосистемы, как в КВЭИЛ)

В `/status` раздел `resources.database.slow_queries` — топ-5 медленных запросов из `pg_stat_statements` (те же поля, что в `/api/admin/db/stats`) или `null`, если расширение недоступно.
Авторизация: `Authorization: Bearer <токен>` или `X-Log-Export-Token: <токен>`. Токен — 64 hex-символа.
Ошибки: 403 `log_export_disabled`, 403 `log_export_token_not_set`, 401 `log_export_token_required`, 401 `log_export_token_invalid`.

- `GET /api/v1/log-export/info` — `system{code, name, instance, version, time}`, `build`, `db_version`, `log_levels` (DEBUG, INFO, WARN, ERROR, FATAL),
  `filters` (all / debug / errors = WARN+ERROR+FATAL), `limits`, `log_schema`, `subsystems`, `endpoints`.
- `GET /api/v1/log-export/status` — `system`, `status` (ok|degraded), `build`, `builds`, `db_version`, `modules` (настройки по модулям, секреты маскированы),
  `subsystems`, `resources{cpu, ram, disk, database, goroutines}`, `log_buffer_dropped`.
- `GET /api/v1/log-export/logs?days=7&filter=errors&limit=100` — параметры `days` 1..90, `limit` 1..1000, `offset`, `since_id`,
  `filter` all|debug|errors, `level`, `module`. Ответ `{system, days, filter, from, to, limit, offset, count, total, max_id, logs}`,
  элемент `{id, created_at, level, module, message, context_json, trace_id?, user_id?}`, новые сверху.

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
| `bad_age_groups` / `age_groups_overlap` | 400 | Некорректные или пересекающиеся возрастные группы исследования РИ |
| `bad_test_code` | 400 | Не указан код теста |
| `internal_error` | 500 | Внутренняя ошибка сервера |

## Методы API ЛИС

Запросы к ЛИС выполняются только с бэкенда, ключ передаётся в заголовке `Authorization: Bearer <lis_api_key>`.

### get_lis_equipment
Справочник приборов. **URL:** `GET /api/v1/query?method=get_lis_equipment&OnlyActive=1&Search=`

**Ответ:** массив `[{id (int64), code, name, model, producer, removed (0/1), disabled (0/1)}]`; принимаются также обёртки `{"result_type":"raw_json","data":[...]}` и `[{"result":"<json-строка>"}]`, текстовый префикс перед JSON.

### get_lis_test_stats_by_sex_age
Возвращает статистику результатов пациентов по тесту, полу и возрасту.

**URL:** `GET /api/v1/query?method=get_lis_test_stats_by_sex_age&TestCode=10-22F&Sex=2&AgeFrom=18&AgeTo=49&DateFrom=01.01.2026&DateTo=07.01.2026`

**Параметры:** `TestCode`, `Sex` (1/2, обязателен; при «оба пола» сервис делает два запроса — Sex=1 и Sex=2 — и объединяет ответы), `AgeFrom`, `AgeTo`, `DateFrom`/`DateTo` (dd.MM.yyyy), `EquipmentId` (необязательно — фильтр по прибору). Что передавать в `EquipmentId` — `id` или `code` прибора из `get_lis_equipment`, — задаёт настройка `lis_equipment_param` (`id` по умолчанию / `code`). **Открытый вопрос к KVAPI:** в примере запроса `EquipmentId=54` совпадает с `code` прибора «Alifax Roller-20» (id 167778411), а `byEquipment[].equipmentId` в ответе — числовой id; нужно подтвердить семантику и при необходимости переключить настройку.

**Ответ:** Текстовый префикс + JSON-объект с полями:
- `filterParams` — переданные фильтры (объект `{testCode, testName, sex, ageFrom, ageTo, dateFrom, dateTo}`; строка тоже принимается). Ответ может быть обёрнут: `{"result_type":"raw_json","data":{...}}`
- `count` — количество результатов
- `minValue`/`maxValue`/`avgValue`/`medianValue` — агрегаты
- `normalCount`/`lowCount`/`highCount`/`noNormCount` — количество по статусам нормы
- `byEquipment[]` — те же агрегаты по каждому анализатору: `{equipmentId (int64), equipment, count, minValue, maxValue, avgValue, medianValue, normalCount, lowCount, highCount, noNormCount}`. Прибор идентифицируется по `equipmentId`: например, «Mindray BS800» и «Mindray BS800.» — разные приборы с разными id
- `values[]` — массив результатов: `{age, sex, requestDate, value, valueRaw, unit, normLow, normHigh, normStatus, equipment}`; `equipment` — название анализатора (id в значениях нет, сервис берёт его из `byEquipment` по названию; если одно название встречается у нескольких id, значение группируется по названию без id). `normLow`/`normHigh` могут отсутствовать

Обратная совместимость: старый формат (поле `analyzer` вместо `equipment` в `values[]`, без `byEquipment`, `filterParams` строкой `TestCode=…&Sex=…`) по-прежнему разбирается — название анализатора берётся из `equipment`, а при его отсутствии из `analyzer`.

При «оба пола» ответы Sex=1 и Sex=2 объединяются: верхнеуровневые счётчики и `byEquipment` (по `equipmentId`) суммируются, min/max пересчитываются, avg/median пересчитываются по `values` (для прибора — по его значениям).

Пример элемента `byEquipment[]` и `values[]`:

```json
{ "equipmentId": 67097919, "equipment": "Mindray BS800", "count": 317, "minValue": 1.93, "maxValue": 8.2,
  "avgValue": 4.997, "medianValue": 4.87, "normalCount": 190, "lowCount": 0, "highCount": 127, "noNormCount": 0 }
{ "age": 15, "sex": 2, "requestDate": "2026-11-26", "value": 3.92, "valueRaw": " 3,92", "unit": "ммоль/л",
  "normHigh": 5.2, "normStatus": "normal", "equipment": "Mindray BS800" }
```

### get_lis_tests
Поиск теста по неполному коду или названию.

**URL:** `GET /api/v1/query?method=get_lis_tests&Search=10-D`

**Ответ:** Текстовый префикс (формат «тесто / Строк: N / Время: ...ms / table_json») + `[{"result":"[...]"}]` — JSON-массив строкой. Бэкенд разбирает обе формы.

**Поля теста:** `id`, `code`, `name`, `engName`, `mnemonics`, `alphaCode`, `format`, `resultTypeName`, `description`, `rank`, `unit`, `removed`
