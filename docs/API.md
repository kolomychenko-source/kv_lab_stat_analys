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
{ "user": { ... }, "version": "0.2.0" }
```

### Персональные настройки интерфейса — /api/me/ui-prefs
Настройки текущего пользователя (таблица `user_ui_prefs`): порядок/видимость столбцов, сортировка и фильтры таблиц
(ключи `table.<id>`), прочие переключатели (например, `monitoring.showInfoAlerts`). Требуется авторизация; каждый
пользователь видит и меняет только свои настройки.

- `GET /api/me/ui-prefs` — все настройки: `{ "<key>": <JSON-значение>, ... }`.
- `GET /api/me/ui-prefs/{key}` — одно значение (JSON как есть); 404 `not_found`, если не сохранено.
- `PUT /api/me/ui-prefs/{key}` — тело запроса — любое JSON-значение (объект, массив, строка, число, логическое); ответ `{ok:true}`.
- `DELETE /api/me/ui-prefs/{key}` — удалить (сброс к стандартным); `{ok:true}`.

Ограничения: ключ — `^[A-Za-z0-9._:-]{1,100}$` (иначе 400 `bad_key`); значение не больше 64 КБ (413 `value_too_large`);
некорректный JSON — 400 `bad_json`; пустое тело — 400 `empty_value`; не больше 500 ключей на пользователя — 400 `too_many_prefs`.
Фронтенд кэширует настройки в localStorage и сохраняет изменения с задержкой ~500 мс.

## Мониторинг

### GET /health, GET /api/health
Статус сервиса и подключения к БД.

**Ответ 200:**
```json
{ "status": "ok", "db": true, "version": "0.2.0" }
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

## Справочник анализаторов (локальный)

Редактируемый справочник анализаторов в БД приложения (таблица `equipment_catalog`, миграция 00025). Может синхронизироваться
с ЛИС по `lis_equipment_id`. Чтение — все пользователи, изменение и синхронизация — администратор (как прочие справочники).

| Метод | Права | Описание |
|---|---|---|
| GET /api/equipment | все | Список по названию. Query: `search` — подстрока названия, кода или псевдонима (без учёта регистра); `only_active` — `1` только активные, `0` (по умолчанию) — все |
| POST /api/equipment | admin | Создать запись; ответ 201 `{id}` |
| PUT /api/equipment/{id} | admin | Обновить запись; `{ok:true}` |
| DELETE /api/equipment/{id} | admin | Удалить запись; `{ok:true}`. Импортированная из ЛИС запись вернётся при следующей синхронизации |
| POST /api/equipment/sync | admin | Загрузить приборы из ЛИС (`get_lis_equipment`, все, включая неактивные) и выполнить UPSERT по `lis_equipment_id`. Ответ `{inserted, updated, skipped}` |

Элемент: `{id, lisEquipmentId, code, name, alias, model, producer, isActive, notes, createdAt, updatedAt}` (`lisEquipmentId` — `null`
у записей, созданных вручную). Тело POST/PUT: `{code, name, alias, model, producer, isActive, notes}` (принимается и `is_active`;
по умолчанию `true`); `name` обязателен; длина: `code`/`alias` ≤ 64, `name`/`model`/`producer` ≤ 255, `notes` ≤ 4000.

Синхронизация: у существующих записей обновляются только `code`, `name`, `model`, `producer`; `alias`, `notes`, `is_active` не
меняются. `skipped` — приборы ЛИС без id/названия, дубли и записи без изменений.

Ошибки: 400 `bad_json`, `bad_id`, `name_required`, `too_long`, `lis_url_not_set`; 404 `not_found`; ошибка ЛИС — 502
`{error: "lis_request_failed", details}`.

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
| `lis_equipment_method` | Метод справочника приборов (по умолчанию `get_lis_equipment`) |
| `lis_qc_method` | Метод данных контроля качества (по умолчанию `get_lis_qc_data`); блок «API ЛИС» в Настройках |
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
| `qc_max_gap_hours` | Максимальный интервал между постановками контроля, ч (по умолчанию 24; 1–720). Результаты после него не подтверждены контролем; ячейка светофора жёлтая |
| `reagent_stock_check_enabled` | Включить запрос складской системы при смене лота реагента (`true|false`, по умолчанию `false`) |
| `reagent_stock_check_url` | URL складской системы (контракт — раздел «Реагенты») |
| `reagent_stock_check_token` | Bearer-токен складской системы (секрет) |
| `reagent_stock_check_extra_params` | Дополнительные query-параметры запроса к складу (`k=v&k2=v2`), напр. `method=get_wh_product_cart_info` |
| `reagent_stock_check_lot_param` | Имя query-параметра с номером лота (по умолчанию `lot`), напр. `barcode` |
| `reagent_stock_check_field_quantity` | Путь к количеству в ответе: `arr[].field` — сумма `field` по массиву `arr` (напр. `quantity_location[].quantity`), `a.b` — число; пусто — поле `quantity` |
| `reagent_stock_check_field_available` | Путь к доступности (bool или число > 0); пусто — `available` (если путь количества не задан), иначе `quantity > 0` |
| `reagent_stock_check_method` | HTTP-метод: `GET` (по умолчанию) или `POST`; другие значения — ошибка `stock_bad_method` |
| `reagent_stock_check_params_in` | Где передавать параметры: `query` (по умолчанию), `form` (тело `application/x-www-form-urlencoded`), `json` (JSON-тело, значения — строки); при `form`/`json` метод всегда `POST` |
| `reagent_stock_check_auth_type` | Аутентификация: `bearer` (по умолчанию при заданном токене), `header` (токен в заголовке), `basic` (логин + токен как пароль), `none` |
| `reagent_stock_check_auth_header` | Имя заголовка для `auth_type=header` (по умолчанию `Authorization`), напр. `X-API-Key` |
| `reagent_stock_check_auth_login` | Логин Basic Auth (секрет; пароль — `reagent_stock_check_token`) |
| `reagent_photo_max_mb` | Максимальный размер фото упаковки, МБ (по умолчанию 5; 1–50) |

### POST /api/admin/settings/test-lis
Проверить соединение с API ЛИС.

**Ответ 200:** `{ "ok": true/false, "elapsedMs": N, "count": N, "error": "...", "qcChecked": bool, "qcOk": bool, "qcCount": N, "qcError": "..." }`

Если задан `lis_test_code`, дополнительно проверяется метод `lis_qc_method` за последние 7 дней (`qc*`). Ошибка метода КК не делает основную проверку неуспешной.

### POST /api/admin/settings/test-stock
Проверить соединение со складской системой (тело — несохранённые значения формы, накладываются на сохранённые; выполняется запрос с `lot=connection-test`).

**Ответ 200:** `{ "ok": true, "elapsedMs": N }` или `{ "ok": false, "error": "stock_url_not_set|stock_bad_url|stock_unavailable|stock_unauthorized|stock_http_error|stock_bad_response", "details": "..." }`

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
`{jobs:[{job, cron, hour?, intervalMin?, enabled, nextRunAt, running, lastRunAt, lastStatus(ok|error|""), lastMessage, durationMs}], tz, pgStat, settings:{log_retention_days, login_stats_retention_days, query_stats_retention_days, pg_stat_reset_daily, monitoring_collect_hour, qc_collect_hour, qc_collect_interval_min}}`.

Первыми идут задания загрузки данных ЛИС (поле `hour` — час ежедневного запуска, `intervalMin` — интервал внутридневного
запуска в минутах для `collect_qc`, `enabled=false` и `nextRunAt=null`, если
планировщик выключен `SCHEDULER_ENABLED=false`; ручной запуск доступен всегда):

| job | расписание | что делает |
|---|---|---|
| `collect_monitoring` | ежедневно в `monitoring_collect_hour`:00 | результаты пациентов за вчера по всем активным конфигурациям мониторинга |
| `collect_qc` | каждые `qc_collect_interval_min` мин (2 дн.) + ежедневно в `qc_collect_hour`:00 (7 дн.) | точки контроля качества (`get_lis_qc_data`, одним запросом `TestCode=ALL`, фильтрация по тестам мониторинга и их алиасам) |

Часы (0–23, часовой пояс сервера, по умолчанию 2; `qc_collect_hour` — миграция 00016) и интервал внутридневной дозагрузки КК
(`qc_collect_interval_min`, 0 — выкл. или 5–1440 мин, по умолчанию 15; миграция 00019) меняются через `PUT /api/admin/settings`
(неверное значение → 400 `bad_collect_hour` / `bad_qc_collect_interval_min`) и применяются без перезапуска. Ежедневное задание
запускается один раз в сутки на первом такте планировщика (раз в минуту) после наступления часа; внутридневная дозагрузка
`collect_qc` идёт каждые `qc_collect_interval_min` минут (окно 2 дня: вчера + сегодня). Результат пишется в журнал с модулем `monitoring`.

Задания обслуживания БД (cron в часовом поясе `APP_TIMEZONE`):

| job | расписание | что делает |
|---|---|---|
| `cleanup_logs` | `0 3 * * *` | удаляет из `system_logs`, `login_events`, `query_events` записи старше `log_retention_days` / `login_stats_retention_days` / `query_stats_retention_days` |
| `vacuum_analyze` | `0 2 * * 0` | `VACUUM (ANALYZE)` для каждой таблицы схемы public поочерёдно |
| `reindex` | `30 2 * * 0` | `REINDEX TABLE CONCURRENTLY` для каждой таблицы (вне транзакции) |
| `pg_stat_reset` | `30 3 * * *` | `SELECT pg_stat_statements_reset()`, только при `pg_stat_reset_daily=true` |

Результат заданий обслуживания пишется в журнал с модулем `db-maintenance`.

### POST /api/admin/maintenance/run
Тело `{"job": "collect_monitoring" | "collect_qc" | "cleanup_logs" | "vacuum_analyze" | "reindex" | "pg_stat_reset"}`. Запускает задание в фоне, ответ **202** `{job, status:"accepted"}`.
Ошибки: 400 `unknown_job`, 409 `job_already_running`, 503 `monitoring_unavailable` (для заданий загрузки, если мониторинг не настроен).

### GET /api/admin/db/stats
Топ-20 запросов из `pg_stat_statements` по `mean_exec_time DESC` (только текущая БД):
`{available, items:[{query, calls, mean_exec_time, total_exec_time, stddev_exec_time, rows}]}` (время — мс).
`available=false` и пустой список, если расширение не установлено или не загружено через `shared_preload_libraries`.

## Мониторинг (PBRTQC)

Patient-Based Real-Time Quality Control: ежедневный расчёт описательной статистики результатов пациентов по тесту,
контрольные карты EWMA/CUSUM по суточной медиане и тревоги. Данные берутся из ЛИС (`get_lis_test_stats_by_sex_age`,
все возрасты 0–150). Для `sex=both` мужчины и женщины считаются **раздельно**: две независимые серии `M` и `F`
(свои EWMA/CUSUM/тревоги); сводной строки `both` больше нет (старые строки `both`, если остались, только отображаются).

**Серии по анализаторам** (миграция 00012). Серия = пол × возрастная группа × прибор. Если в конфигурации прибор не указан
(«все анализаторы»), сбор строит отдельную серию для каждого прибора, по которому пришли результаты, плюс сводную строку
(`equipmentId = null`). При наличии приборов сводная строка — **справочная**: по ней считаются статистика и EWMA, но тревоги
не создаются (смешение приборов размывает сдвиг одного из них). Если прибор указан в конфигурации — серии только по нему.

**Алгоритмы** (по суточной медиане `X_t`):
- EWMA: `Z_t = λ·X_t + (1−λ)·Z_{t−1}`, первая точка `Z = X`; тревога `ewma_high`/`ewma_low` при `Z > μ₀+2σ` / `Z < μ₀−2σ`;
- CUSUM: `S⁺_t = max(0, S⁺_{t−1} + (X_t−μ₀)/σ − k)`, `S⁻_t = max(0, S⁻_{t−1} − (X_t−μ₀)/σ − k)`; тревога `cusum_pos`/`cusum_neg` при `S > h`;
  CUSUM и все тревоги, кроме `low_n`, считаются только при заданной базовой линии **своей серии** (таблица
  `monitoring_baselines`, см. `/baseline`, `/baselines`); поля конфигурации `baselineTarget`/`baselineSigma` не используются;
  CUSUM начинается заново после даты окончания периода базовой линии серии;
- тренд: 7 точек подряд выше/ниже μ₀ — `trend_up`/`trend_down`;
- `low_n` — за сутки результатов меньше `minN` (только для агрегированной серии; точка сохраняется, EWMA/CUSUM переносятся без изменений, в тренде не участвует).

Точки серии: по каждой возрастной группе конфигурации (`ageRangeIds`, пусто — все активные группы справочника)
и агрегированная строка (`ageRangeId = null`) по всем выбранным группам. Повторный сбор за дату перезаписывает точку и тревоги.

**Планировщик**: задание `collect_monitoring` ежедневно в час `monitoring_collect_hour` (по умолчанию 2, часовой пояс сервера)
собирает данные за вчера по всем активным конфигурациям; контроль качества — отдельное задание `collect_qc` (час
`qc_collect_hour`). Работает при включённом планировщике (`SCHEDULER_ENABLED`); состояние и ручной запуск — `/api/admin/maintenance`.

### Конфигурации
| Метод | Права | Описание |
|---|---|---|
| GET /api/monitoring/configs[?active=true] | все | Список конфигураций |
| GET /api/monitoring/configs/{id} | все | Одна конфигурация |
| POST /api/monitoring/configs | admin | Создать; ответ 201 — конфигурация |
| PUT /api/monitoring/configs/{id} | admin | Обновить (полная замена полей) |
| PUT /api/monitoring/configs/{id}/group | admin | Перенести в группу (дерево на `/monitoring`): `{"groupId": 3}` или `{"groupId": null}` — «без группы». Ответ — конфигурация. Нет конфигурации или группы — 404 |
| PUT /api/monitoring/configs/{id}/chart-limits | admin | Произвольные границы «мин–макс» графиков по полу, сохраняются в конфигурации (поле `chartLimits` во всех ответах с конфигурацией): `{"compare":{"M":{"min":3,"max":7},"F":{"min":null,"max":6}},"median":{"F":{"min":2.5,"max":null}}}`. `compare` — «Сравнение анализаторов», `median` — контрольная карта медианы; ключи пола только `M`/`F`; любое значение может быть `null`; записи без значений удаляются. Тело заменяет все границы целиком. Ответ — конфигурация. Ошибки: 400 `bad_chart_limits` (не M/F, не число, мин > макс), 404 — нет конфигурации |
| DELETE /api/monitoring/configs/{id} | admin | Удалить вместе со всеми данными (суточная статистика, тревоги, события, сырые значения — каскадно); `{ok:true}` |

Тело POST/PUT:
```json
{
  "name": "Глюкоза (сыворотка)", "groupId": 3,
  "testCode": "10-22F", "sex": "both", "ageRangeIds": [1, 2],
  "ewmaLambda": 0.2, "cusumK": 0.5, "cusumH": 5, "minN": 20,
  "baselineStart": "2026-10-01", "baselineEnd": "2026-10-31",
  "baselineTarget": 5.4, "baselineSigma": 0.12,
  "active": true, "equipmentId": 15,
  "qcAliases": ["10-DP"]
}
```
Обязателен `testCode`; `name` — читаемое название (до 200 символов, в интерфейсе обязательно, показывается вместо кода);
`groupId` — id группы мониторинга или `null`; `sex` — `M|F|both` (по умолчанию `both`); `ageRangeIds` — `null`/`[]` = все группы;
`equipmentId` — числовой id прибора ЛИС (необязательный фильтр; пусто — серии по всем приборам). Поля `baseline*` устаревшие:
принимаются и возвращаются для совместимости, в расчётах не используются (базовая линия хранится по сериям). Не указанные числовые параметры — значения по умолчанию.
`qcAliases` — алиасы контроля качества: коды тестов ЛИС, контрольные данные которых относятся к тесту конфигурации (например, контроль
ставится под другим кодом); до 20 кодов по 100 символов, пустые, дубли (без учёта регистра) и `testCode` удаляются. Данные контроля по алиасам собираются вместе с тестом и
объединяются в `/api/qc`, на графиках мониторинга, в светофоре дашборда и при оценке результатов. Ошибки: 400 `too_many_aliases`, `too_long`.
Ограничения: `0 < ewmaLambda ≤ 1`, `0 ≤ cusumK < 10`, `0 < cusumH < 100`, `1 ≤ minN ≤ 100000`, `baselineSigma > 0`.
Ответ — объект конфигурации: те же поля + `id, createdBy, createdAt, updatedAt`.

### Сбор и базовая линия (admin)
- `POST /api/monitoring/configs/{id}/run` — ручной сбор.
  - `{"date":"2026-12-01"}` (без `date` — вчера) — синхронно; ответ `{ok:true, date}`;
  - `{"from":"2026-11-01","to":"2026-11-30"}` — за период до 92 суток в фоне (по дням по порядку); ответ **202** `{status:"started", days}`.
- `POST /api/monitoring/configs/{id}/baseline` — `{"from":"2026-10-01","to":"2026-10-31"}` (до 92 суток): базовая линия
  считается **по каждой серии отдельно** (пол × возрастная группа × прибор + сводная) по данным ЛИС за период (один запрос
  с фильтром по возрастным группам конфигурации): μ₀ — медиана суточных медиан,
  σ — выборочное SD суточных медиан; учитываются сутки с `n ≥ minN`, их должно быть не менее 5. После сохранения цепочка
  EWMA/CUSUM/тревог этих серий пересчитывается по сохранённой суточной статистике. Создаётся одно системное событие `baseline_reset`.
  Ответ:
  ```json
  {"configId":1, "from":"2026-10-01", "to":"2026-10-31", "saved":6, "recomputed":6,
   "series":[{"sex":"M","ageRangeId":null,"equipmentId":67097919,"equipmentName":"Mindray BS800",
              "days":28,"target":5.41,"sigma":0.08,"status":"ok"}],
   "lastDataDate":"2026-12-02"}
  ```
  `status`: `ok` — сохранена; `insufficient` — меньше 5 суток с `n ≥ minN`; `zero_sigma` — σ = 0. 422, если не сохранена ни одна серия.
  `lastDataDate` — последняя дата собранной суточной статистики конфигурации (`""` — данных нет). `warning: "no_data_after_period"`
  (поле есть только при предупреждении) — после `to` собранных дней нет: CUSUM/EWMA будут накапливаться только по новым дням.
  CUSUM сохранённых серий по дату `to` включительно обнуляется (внутри базового периода CUSUM не накапливается).
- `GET /api/monitoring/configs/{id}/series` (все) — серии с данными: `[{sex, ageRangeId, equipmentId, equipmentName, firstDate,
  lastDate, points, totalN, baseline}]`; `baseline` — `null` или `{configId, sex, ageRangeId, equipmentId, equipmentName,
  baselineStart, baselineEnd, target, sigma, days, updatedAt}`.
- `GET /api/monitoring/configs/{id}/baselines` (все) — сохранённые базовые линии серий (элементы как `baseline` выше).

Параметр `equipmentId` в `/stats`, `/raw`, `/alerts`: не указан — все серии; `0` — только сводная строка; число — прибор.

### Суточная статистика
`GET /api/monitoring/stats?configId=1&from=2026-11-01&to=2026-11-30&sex=M&ageRangeId=all`
- `configId` — обязателен; `from`/`to` — `YYYY-MM-DD`; `sex` — `M|F` (не указан — оба пола; строки содержат поле `sex`);
- `ageRangeId`: не указан — все строки; `all` или `0` — только агрегированная серия; число — конкретная группа.

`equipmentId` — см. выше.

Элемент: `{id, configId, statDate, sex, ageRangeId, equipmentId, equipmentName, n, mean, median, trimmedMean, sd, iqr, p10, p25, p75, p90, valMin, valMax, ewma, cusumPos, cusumNeg, createdAt}`
(`trimmedMean` — усечённое среднее 5%/5%), по возрастанию даты.

### Группы мониторинга
| Метод | Права | Описание |
|---|---|---|
| GET /api/monitoring/groups | все | Список `{id, name, sortOrder, createdBy, createdAt}` по `sortOrder`, затем имени |
| POST /api/monitoring/groups | admin | `{"name":"Биохимия","sortOrder":10}`; ответ 201; дубликат имени — 409 |
| PUT /api/monitoring/groups/{id} | admin | Обновить |
| DELETE /api/monitoring/groups/{id} | admin | Удалить; у конфигураций группа сбрасывается (`ON DELETE SET NULL`) |
| PUT /api/monitoring/groups/order | admin | Порядок групп (перетаскивание в дереве): `{"ids":[2,1,3]}` → `sortOrder` = позиция×10; группы вне списка — после. Ответ — список групп. Дубли/некорректные id — 400 `bad_group_order`, несуществующая — 404 |

### Результаты пациентов (сырые значения)
`GET /api/monitoring/raw?configId=1&from=2026-11-01&to=2026-11-30&sex=F&ageRangeId=2`
- сохраняются при каждом сборе (повторный сбор за дату перезаписывает значения этой даты и пола);
- `sex` — `M|F` (пусто/`both` — оба); `ageRangeId` — число или не указан/`all`/`0` — все;
- не более 50 000 строк, новые даты сверху.

Элемент: `{id, configId, statDate, sex, age, ageRangeId, equipmentId, equipmentName, value, refLow, refHigh, normStatus, doneAt, sampleNo, unit, activationDate}` — референс и `normStatus`
(`normal|high|low`) берутся из ЛИС как есть. `doneAt` — дата и время выполнения результата из поля `done_date` (или `doneDate`) элемента
`values[]` ответа ЛИС; `null`, если ЛИС его не передала. Форматы: RFC 3339, `YYYY-MM-DD HH:MM[:SS]`, `YYYY-MM-DDTHH:MM[:SS]`,
`dd.MM.yyyy HH:mm[:ss]`; без часового пояса — время в часовом поясе сервиса. Используется для отметки результатов, не подтверждённых контролем (см. «Дашборд»).
`sampleNo` (колонка `sample_no`, миграция 00023) — номер пробы: первое непустое из полей `sample_barcode` (текущий KVAPI), `sampleNo`,
`sampleNumber`, `barcode`, `requestNo`, `requestNumber`, `folderNo`, `sample_no` элемента `values[]` (строка или число); `null`, если ЛИС
его не передала. `unit` — единица измерения из `values[].unit`. `activationDate` (колонка `activation_date`, миграция 00024) — дата
активации пробы из `values[].activation_date` строкой как есть (KVAPI передаёт без часового пояса, например `2026-12-04T18:55:38.853`).

### Тревоги
- `GET /api/monitoring/alerts?configId=&from=&to=&ack=false&severity=critical,warning` — список (до 5000 записей).
  Сортировка: по уровню (`critical` → `warning` → `info`), затем по дате (новые сверху), затем по id.
  Параметр `equipmentId` — см. выше.
  Элемент: `{id, configId, statDate, alertType, severity, sex, ageRangeId, equipmentId, equipmentName, value, threshold, message, acknowledged, ackBy, ackAt, createdAt}`;
  `alertType`: `cusum_pos`, `cusum_neg`, `ewma_high`, `ewma_low`, `trend_up`, `trend_down`, `low_n`.
  Контроль качества (Этап 13.3, на чтении): у тревог приборных серий при нарушении контроля того же прибора в тот же
  день — `qcStatus` (`warning|reject`) и `qcRules` (коды правил Вестгарда). Если контроль отбракован (`reject`),
  `warning` повышается до `critical`, исходный уровень — в `severityBase`; `info` не повышается, сводная строка
  (без прибора) не сопоставляется. Фильтр `severity` применяется после повышения.
  `severity` (уровень) вычисляется сервером при чтении (в БД не хранится):
  - `critical` — `cusum_pos`/`cusum_neg`; `ewma_high`/`ewma_low`, если |EWMA − μ₀| > 3σ или в тот же день
    (тот же пол и возрастная группа) сработал CUSUM в ту же сторону;
  - `warning` — остальные `ewma_*`, `trend_up`, `trend_down`;
  - `info` — `low_n` (недостаточно данных за день).
  Параметр `severity` — список уровней через запятую; неизвестный уровень → 400 `bad_severity`.
  Тревоги `info` не пишутся в журнал `system_logs` и поэтому не попадают во внешний экспорт журнала
  (`/api/v1/log-export/logs`); остальные пишутся с уровнем `warn` и полем `severity`.
- `POST /api/monitoring/alerts/{id}/ack` (admin) — подтвердить; `{ok:true}`.

### События (отображаются на графиках)
События привязываются к конфигурации (`configId`), к паре «код теста + прибор» (`testCode` + `equipmentId`) **или** к
прибору целиком (только `equipmentId`, без теста — событие относится ко всем тестам прибора; миграция 00017).
Виды (`eventType`): `calibration` — калибровка, `reagent_lot` — новый лот реагента, `calibrator_lot` — новый лот
калибратора, `control_lot` — новый лот контрольного материала, `reagent_open` — вскрыта новая упаковка реагента,
`qc` — поставлен контроль, `maintenance` — техобслуживание, `repair` — ремонт, `part_replace` — замена узла (лампа,
электрод, дозатор), `software_update` — обновление ПО, `environment` — условия среды (температура, вода, электропитание),
`baseline_reset` — пересчёт базовой линии, `other` — прочее.
Источник (`source`): `manual` — заведено вручную, `external` — из внешней системы, `system` — создано сервисом.

- `GET /api/monitoring/events?configId=&testCode=&equipmentId=&from=&to=` — список. При `configId` возвращаются события
  конфигурации и события по её тесту (с учётом прибора конфигурации, если он задан), а также события прибора целиком;
  при `testCode` — события теста и события прибора целиком.
  Элемент: `{id, configId, testCode, equipmentId, eventDate, eventAt, eventType, lot, description, source, externalSystem, externalId, createdBy, createdAt}`.
  Дополнительно (если не передан `qc=0`) возвращаются синтетические события контроля качества `source=qc` с
  отрицательными `id` (в БД не хранятся, не удаляются): `qc_violation` — день с отбраковкой контроля на приборе
  (`qcStatus`, `qcRules`, `qcLevels`, `equipmentName`), `qc_lot_change` — смена серии контрольного материала (`lot` — новая
  серия, `qcPrevLot` — прежняя, `qcLevels` — уровни; одноимённые серии различаются `#id` ЛИС).
- `POST /api/monitoring/events` — ручное заведение (все авторизованные пользователи); ответ 201 — событие.
  ```json
  { "configId": 1, "eventDate": "2026-12-01", "eventType": "reagent_lot", "lot": "LOT-2412A", "description": "Новый лот реагента" }
  ```
  или `{"testCode":"10-22F","equipmentId":15,"eventAt":"2026-12-01T09:30:00+03:00","eventType":"calibration"}`.
- `PUT /api/monitoring/events/{id}` — изменить (admin или автор; только `source=manual`, иначе 409 `event_not_manual`);
  тело как у POST; ответ — событие.
- `DELETE /api/monitoring/events/{id}` — удалить (admin или автор события); `{ok:true}`.

### Приём событий из внешних систем
`POST /api/v1/monitoring/events` — вне JWT, авторизация токеном приёма событий:
`Authorization: Bearer <токен>` или `X-Events-Token: <токен>`.

Тело — объект или массив (до 500) объектов:
```json
[
  { "testCode": "10-22F", "equipmentId": 15, "eventType": "calibration",
    "eventAt": "2026-12-01T08:15:00+03:00", "description": "Калибровка после ТО",
    "externalSystem": "lis", "externalId": "cal-778812" },
  { "testCode": "10-22F", "equipmentId": 15, "eventType": "qc", "eventDate": "2026-12-01", "lot": "QC-55" }
]
```
- обязательны `testCode`, `equipmentId` (id прибора ЛИС) и `eventType` (`calibration|reagent_lot|qc|maintenance|other`;
  синоним `recalibration` → `calibration`);
- дата: `eventDate` (`YYYY-MM-DD`) или `eventAt` (RFC 3339); если не указано — сегодня;
- повтор с той же парой `externalSystem` + `externalId` обновляет событие (идемпотентность).

Ответ `{accepted, rejected, results:[{index, id?, created, error?}]}`; 200, если принято хотя бы одно событие, иначе 400.
Ошибки: 403 `events_api_disabled` (токен не выпущен), 401 `events_token_required`, 401 `events_token_invalid`,
400 `bad_json` / `empty`, 413 `too_many_events`; в `results[].error` — `equipment_id_required`, `test_code_required`,
`bad_event_type`, `bad_date`, `config_not_found`, …

Управление токеном (admin):
| Метод | Описание |
|---|---|
| GET /api/monitoring/events-token | `{token, enabled}` (действие пишется в журнал) |
| POST /api/monitoring/events-token/rotate | Перевыпуск `{token, enabled:true}`; `{"disable":true}` — выключить приём |

### Настройки
`monitoring_collect_hour` — час ежедневного сбора (0–23, по умолчанию 2); `monitoring_events_token` — токен приёма событий
(секрет, меняется через `/api/monitoring/events-token/rotate`).

### Ошибки мониторинга
| Код | HTTP | Описание |
|---|---|---|
| `monitoring_unavailable` | 503 | Сервис мониторинга не инициализирован |
| `test_code_required`, `bad_sex`, `bad_ewma_lambda`, `bad_cusum_k`, `bad_cusum_h`, `bad_min_n`, `bad_baseline_sigma`, `bad_equipment` | 400 | Некорректные параметры конфигурации |
| `config_id_required`, `bad_date`, `bad_period`, `period_too_long`, `bad_age_range`, `bad_event_type`, `bad_severity` | 400 | Некорректные параметры запроса |
| `baseline_insufficient_data`, `baseline_zero_sigma` | 422 | Недостаточно данных для базовой линии / σ = 0 |
| `lis_url_not_set` | 400 | Не задан адрес API ЛИС |
| `lis_request_failed` | 502 | Ошибка обращения к ЛИС (`details` — текст ошибки) |

## Контроль качества (/api/qc)

Данные контроля качества из ЛИС (метод `lis_qc_method`, по умолчанию `get_lis_qc_data`). Хранятся в таблице `qc_points`
(ключ — `pointId` из ЛИС, повторная загрузка обновляет точки без дублей). Сбор: регламентным заданием `collect_qc` —
внутридневно каждые `qc_collect_interval_min` мин (по умолчанию 15 мин, окно 2 дня: вчера и сегодня) и ежедневно в час
`qc_collect_hour` (полная сверка за 7 дней); массовая загрузка выполняется одним запросом с `TestCode=ALL` и фильтрацией
по тестам мониторинга и их алиасам. При создании конфигурации — первичная загрузка за 30 дней по коду теста и его алиасам.
Каждый запрос к ЛИС пишется в статистику запросов (вид `qc_fetch`). Доступны только тесты из мониторинга.

| Метод | Права | Описание |
|---|---|---|
| GET /api/qc/tests | все | Тесты мониторинга: `[{testCode, name, configIds, groupId, points, lastMeasure}]` |
| GET /api/qc/points | все | Точки контроля в хронологическом порядке, включая исключённые (`removed=true`), с оценкой по правилам Вестгарда: `z`, `violations` (коды правил), `status` |
| GET /api/qc/summary | все | Сводка прибор × уровень: `[{equipmentId, equipmentName, levelRank, n, removedN, mean, sd, cv, targetMean, targetSd, biasPct, meanZ, lastMeasure, seriesIds, status, violations, lastViolation, lastRules}]`; исключённые точки учитываются только в `removedN` |
| GET /api/qc/rules | все | Правила Вестгарда: `{rules:[{code, enabled, level}], defaults:[...]}` |
| PUT /api/qc/rules | admin | Сохранить правила: `{"rules":[{"code":"1-3s","enabled":true,"level":"reject"}]}`; пропущенные правила берутся по умолчанию, `{"rules":[]}` — сброс к значениям по умолчанию. Пишется в аудит |
| PUT /api/qc/points/{id}/reason | все | Причина исключения точки: `{"reason":"sample_problem","comment":"..."}`; `reason` пустой — удалить причину. Пишется в аудит |
| POST /api/qc/collect | admin | Загрузка за период в фоне: `{"from":"2026-11-01","to":"2026-12-03","testCode":"10-D"}` (`testCode` необязателен — все тесты мониторинга). Ответ 202 |

Параметры `points`/`summary`: `test_code` (обязателен), `from`, `to` (yyyy-MM-dd), `equipment_id`, `level` (1..n).
Точка: `{pointId, seriesId, seriesName, seriesStart, seriesEnd, pointIndex, levelRank, qcMethod, equipmentId, equipmentName,
testCode, testId, testName, measureDate, measureDay, value, targetMean, targetSd, targetCv, zScore, deviationPct, removed,
z, violations, status, removeReason, removeComment, removeReasonAt, removeReasonBy}`. Если точек больше лимита,
возвращаются самые свежие. Причины исключения (`removeReason`): `operator_error`, `material_problem`, `sample_problem`,
`instrument_error`, `reagent_problem`, `calibration`, `repeat`, `test_entry`, `other` (для `other` комментарий
обязателен). Хранятся отдельно от точек (`qc_point_reasons`), поэтому не теряются при перезагрузке из ЛИС; причину можно
указать и для неисключённой точки — на расчёты она не влияет.

Статус точки/строки сводки: `ok`, `warning`, `reject`, `removed` (исключена оператором, не оценивается), `no_target` (нет
цели/SD). Правила (код → условие): `1-2s`, `1-3s`, `2-2s`, `R-4s`, `4-1s`, `10x`, `8x`, `2of3-2s`, `3-1s`, `7T`; уровень
`warning|reject`. По умолчанию включены 1-2s (warning), 1-3s, 2-2s, R-4s (reject), 4-1s, 10x (warning). Правила считаются
по прибору: внутри уровня в пределах серии (лота), по всем уровням подряд (сброс при смене серии) и в одной постановке
(прибор × день: R-4s и 2-2s между уровнями). Для учёта предыстории подгружаются 30 дней до `from`. Срабатывание отмечается на
точке, завершающей шаблон. Хранятся в настройке `qc_westgard_rules` (JSON, миграция 00015); общий PUT настроек её не меняет.

Ошибки: 400 `test_code_required`, `bad_date`, `bad_period`, `period_too_long`, `bad_equipment`, `bad_level`, `bad_json`, `bad_qc_rule`,
`bad_qc_rule_level`, `bad_reason`, `comment_required`, `too_long`; 404 `not_found` (точка), `test_not_monitored` — тест не входит в мониторинг; 400 `qc_not_supported`.

### Контроль качества в отчёте за период (Этап 13.4)

| Метод | Доступ | Описание |
|---|---|---|
| GET /api/reports/{id}/qc | все | Блок КК отчёта: тест, период и прибор (если задан) берутся из отчёта; `item_id` — пункт отчёта (возрастная группа), с медианами пациентов которого сравнивается контроль (по умолчанию первый); `threshold_pct` — порог значимого расхождения, % (0;100], по умолчанию 2 |

Ответ: `{testCode, monitored, from, to, equipmentId, thresholdPct, points, removedN, summary, days, lotChanges, comparison}`.
`monitored=false` — тест не входит в мониторинг, данные КК не собираются (массивы пустые). `summary` — строки как в
`GET /api/qc/summary`; `days` — итог прибор × день `{equipmentId, equipmentName, day, status, rules, levels, n}` для наложения
на дневной тренд; `lotChanges` — смены серии контрольного материала `{equipmentId, equipmentName, day, levelRank, seriesId,
seriesName, prevSeriesId, prevSeriesName}`; `comparison` — по прибору:
`{equipmentId, equipmentName, qcN, qcBiasPct, qcMeanZ, qcRelPct, qcStatus, patientN, patientMedian, patientRelPct, verdict}`.
`qcBiasPct` — среднее по уровням смещение от цели, %; `qcRelPct` — `qcBiasPct` минус среднее `qcBiasPct` по приборам с
контролем (п.п., только при ≥2 таких приборах); `patientRelPct` — отклонение медианы пациентов прибора от общей медианы
пункта, %. Вердикт: `confirmed` (оба смещения ≥ порога в одну сторону), `opposite` (в разные стороны), `patient_only`,
`qc_only`, `none`, `no_qc`, `no_patients`, `single` (меньше двух приборов с данными). Наблюдения без прибора не сопоставляются.

Ошибки: 400 `bad_id`, `bad_threshold`; 404 — отчёт не найден.

## Дашборд (Этап 14)

### GET /api/dashboard?days=7
Стартовая страница: актуальное состояние контроля качества («сейчас») и лента событий за `days` дней (`1|7|14|30`, по умолчанию 7;
иначе 400 `bad_days`). Права — все пользователи. Тесты — из активных конфигураций мониторинга (с алиасами QC); приборы — те, по
которым за период есть контроль или результаты.

Ответ: `{dashboard, alerts}`.
- `dashboard`: `{generatedAt, days, since, maxGapHours, equipment:[{id,name}], tests, lights:{red,yellow,green,grey}, rejects, lotChanges, unconfirmed}`.
- `tests[]`: `{testCode, name, qcAliases, light, cells}`; `light` теста — худший из ячеек. Ячейка (тест × прибор):
  `{equipmentId, equipmentName, light, reasons, lastQcAt, lastQcStatus, lastQcRules, lastQcLevels, hoursSinceQc, lotChangedAt, results, unconfirmed}`.
- Светофор ячейки: `red` — последняя постановка контроля отбракована (`qc_rejected`); `yellow` — последняя постановка с предупреждением
  (`qc_warning`), с последней постановки прошло больше `qc_max_gap_hours` (`qc_overdue`), после смены лота реагента контроль не ставился
  (`lot_no_qc`) или есть результаты, но контроля нет (`no_qc`); `green` — последняя постановка в норме и не просрочена; `grey` — нет ни
  контроля, ни результатов. Постановка — точки контроля прибора в пределах 2 ч от первой точки (все уровни).
- `rejects[]` — отбракованные постановки за период: `{testCode, qcTestCode, equipmentId, equipmentName, at, rules, levels, resolved}`;
  `resolved=true` — после неё была постановка без отбраковки.
- `lotChanges[]` — смены лота реагентов за период: `{id, equipmentId, equipmentName, testCode, reagentName, lotNo, prevLotNo, openedAt, needsQc, testsNoQc}`;
  `needsQc=true` — после вскрытия по тестам `testsNoQc` контроль ещё не ставился (`testCode=null` — реагент общий для прибора).
- `unconfirmed` — результаты пациентов, не подтверждённые контролем (по `doneAt`, за период):
  `{results, unconfirmed, noDoneAt, byReason:{qc_rejected, lot_no_qc, no_qc_gap}, rows}`; строка — тест × прибор:
  `{testCode, name, equipmentId, equipmentName, results, unconfirmed, noQcGap, qcRejected, lotNoQc, first, last}`.
  Причины (у результата одна, по приоритету): `qc_rejected` — выполнен после отбракованной постановки до постановки без отбраковки
  (не выполнены корректирующие действия); `lot_no_qc` — выполнен после смены лота реагента до первой постановки контроля;
  `no_qc_gap` — с последней постановки прошло больше `qc_max_gap_hours` (или контроля не было вовсе). Результаты без `doneAt`
  не оцениваются и считаются в `noDoneAt`.
- `alerts` — непросмотренные тревоги PBRTQC за период: `{counts:{critical,warning,info}, items}` (элементы как в `/api/monitoring/alerts`).

### GET /api/dashboard/unconfirmed?days=7&test=10-D&eq=67097919&reason=qc_rejected&page=1&page_size=100
Построчный список результатов пациентов, не подтверждённых контролем, — те же правила и причины, что в `dashboard.unconfirmed`
(общая функция оценки). Права — все пользователи. Сортировка — по `doneAt` по убыванию, постранично.

| Параметр | Описание |
|---|---|
| `days` | `1|7|14|30`, по умолчанию 7 (иначе 400 `bad_days`) |
| `test` / `config` | код теста конфигурации мониторинга / ID конфигурации (иначе 400 `bad_config`) |
| `eq` | ID прибора ЛИС (иначе 400 `bad_eq`) |
| `reason` | `no_qc_gap|qc_rejected|lot_no_qc` (иначе 400 `bad_reason`) |
| `page`, `page_size` | с 1; `page_size` по умолчанию 100, не более 500 (иначе 400 `bad_page`/`bad_page_size`) |

Ответ: `{items, total, page, pageSize}`; элемент:
`{doneAt, testCode, name, equipmentId, equipmentName, sampleNo, activationDate, value, unit, sex, age, reason}` — `sampleNo`,
`activationDate` и `unit` — `null`/пусто, если ЛИС их не передала (`activationDate` — строка из ЛИС без часового пояса); `reason` — машинный код (перевод — на фронтенде).

## Реагенты (Этап 14)

Учёт вскрытия (постановки на прибор) упаковок реагентов. Права — все пользователи; удаление регистрации и фото — администратор или
автор регистрации, справочник UDF — только администратор. Регистрация из мобильного приложения и внешних систем — те же эндпоинты
с JWT, `source` = `mobile|api`.

| Метод | Права | Описание |
|---|---|---|
| GET /api/reagents | все | Список: `equipment_id`, `test_code`, `lot` (подстрока), `from`, `to` (yyyy-MM-dd, по дате вскрытия), `limit`; новые сверху |
| GET /api/reagents/check | все | Предпроверка без сохранения: `equipment_id`, `test_code`, `reagent_name`, `article`, `lot`, `expiry_date` → `{previous, lotChanged, stockCheck, warnings}` |
| POST /api/reagents | все | Регистрация; ответ 201 `{lot, warnings, previous, stockCheck}` |
| GET /api/reagents/{id} | все | Регистрация с фото (`photos:[{id, lotId, mime, fileName, size, createdAt}]`) |
| DELETE /api/reagents/{id} | admin/автор | Удалить регистрацию, её фото и автособытие; `{ok:true}` |
| POST /api/reagents/{id}/photos | admin/автор | Фото упаковки: multipart, поле `file`; jpeg/png/webp, не более `reagent_photo_max_mb`. Ответ 201 — фото |
| GET /api/reagents/photos/{id} | все | Файл фото (с авторизацией) |
| DELETE /api/reagents/photos/{id} | admin/автор | Удалить фото |
| GET /api/reagents/udf-fields[?all=1] | все | Справочник UDF-атрибутов (`all=1` — с неактивными, только admin) |
| POST /api/reagents/udf-fields, PUT /api/reagents/udf-fields/{id} | admin | `{code, label, fieldType, options, required, sortOrder, active}` |
| DELETE /api/reagents/udf-fields/{id} | admin | Удалить описание атрибута (значения в регистрациях сохраняются) |

Тело POST /api/reagents:
```json
{
  "equipmentId": 67097919, "equipmentName": "Mindray BS800", "testCode": "10-D",
  "reagentName": "Глюкоза GOD-PAP", "manufacturerArticle": "105-000", "lotNo": "L3", "packageNo": "PK-0012",
  "expiryDate": "2027-06-30", "openedAt": "2026-12-07T14:03:00+03:00", "notes": "",
  "udf": {"box_temp": "2-8"}, "source": "web"
}
```
Обязательны `equipmentId`, `lotNo` и `reagentName` или `manufacturerArticle`. `testCode` пусто — реагент общий для прибора (все тесты);
`openedAt` пусто — текущее время (в будущем — ошибка); `source` — `web|mobile|api` (по умолчанию `web`). UDF: `fieldType`
`text|number|date|bool|select`; обязательный `bool` должен быть `true`; `code` — латиница, цифры, `_`.

Предыдущая регистрация того же реагента — тот же прибор и тест, совпадает артикул (если указан), иначе название. Лот отличается —
смена лота: событие `reagent_lot` на графиках мониторинга и КК (иначе `reagent_open`), учитывается в светофоре и при оценке результатов.
`warnings`: `first_registration`, `lot_changed`, `prev_lot_in_stock` (на складе остались упаковки предыдущего лота — смена может
быть необоснованной), `stock_check_error`, `expired`, `expiry_soon` (≤ 14 дней).

**Проверка склада (необязательно).** При смене лота и `reagent_stock_check_enabled=true` бэкенд выполняет
`GET {reagent_stock_check_url}?lot=<предыдущий лот>&article=<артикул>&reagentName=<название>&equipmentId=<id>` с заголовком
`Authorization: Bearer <reagent_stock_check_token>`, таймаут 5 с (метод, место параметров и аутентификация настраиваются ключами `reagent_stock_check_method/params_in/auth_type/auth_header/auth_login`). Ожидаемый ответ: `{"available": true, "quantity": 2, "packages": [{"packageNo": "PK-0010"}, {"packageNo": "PK-0011"}]}`
(`packages` необязателен и сохраняется как есть — строки или объекты).
Результат сохраняется в регистрации (`stockCheck: {status: ok|error|disabled, lot, available, quantity, packages, error, checkedAt}`);
ошибка склада регистрацию не блокирует. Контракт предварительный — согласовать с реальной складской системой.

Ошибки: 400 `equipment_required`, `lot_required`, `reagent_required`, `bad_date`, `opened_in_future`, `bad_source`, `too_long`,
`udf_required:<код>`, `udf_bad_value:<код>`, `udf_code_label_required`, `udf_bad_code`, `udf_bad_type`, `udf_options_required`,
`photo_required`, `photo_bad_type`, `bad_equipment`; 413 `photo_too_large`; 403 `forbidden`; 404 `not_found`; 409 `duplicate` (код UDF).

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
| `test_not_monitored` | 404 | Тест не входит в мониторинг (раздел КК) |
| `bad_level` | 400 | Некорректный уровень контроля |
| `qc_not_supported` | 400 | Источник данных не поддерживает контроль качества |
| `bad_qc_rule` | 400 | Неизвестный код правила Вестгарда |
| `bad_qc_rule_level` | 400 | Уровень правила не `warning`/`reject` |
| `bad_days` | 400 | Период дашборда не 1/7/14/30 |
| `too_many_aliases` | 400 | Больше 20 алиасов контроля качества |
| `bad_qc_max_gap_hours` / `bad_reagent_photo_max_mb` / `bad_qc_collect_interval_min` | 400 | Настройка вне допустимого диапазона |
| `internal_error` | 500 | Внутренняя ошибка сервера |

## Методы API ЛИС

Запросы к ЛИС выполняются только с бэкенда, ключ передаётся в заголовке `Authorization: Bearer <lis_api_key>`.

### get_lis_equipment
Справочник приборов. **URL:** `GET /api/v1/query?method=get_lis_equipment&OnlyActive=1&Search=`

**Ответ:** массив `[{id (int64), code, name, model, producer, removed (0/1), disabled (0/1)}]`; принимаются также обёртки `{"result_type":"raw_json","data":[...]}` и `[{"result":"<json-строка>"}]`, текстовый префикс перед JSON.

### get_lis_qc_data
Данные контроля качества по тесту. **URL:** `GET /api/v1/query?method=get_lis_qc_data&TestCode=10-D&DateFrom=01.11.2026&DateTo=03.12.2026`

`TestCode` обязателен. Формат дат `dd.MM.yyyy` принят по аналогии с другими методами (на реальном KVAPI не подтверждён; mock-lis принимает также `yyyy-MM-dd`).

**Ответ:** `{"result_type":"raw_json","data":[...]}` (принимаются те же обёртки, что у других методов). Элемент:
`QCPointId, QCTestSeriesId, QCTestSeriesName, SeriesStart, SeriesEnd, PointIndex, LevelRank, QCMethod, EquipmentId, EquipmentName,
TestCode, TestId, TestName, MeasureDate, MeasuredValue, TargetMean, TargetSD, TargetCV, ZScore, DeviationFromTargetPct, IsRemoved`. ID могут
приходить строками, числа — строками или числами. Расхождение `QCMethod` с числом уровней пишется в журнал предупреждением.

### get_lis_test_stats_by_sex_age
Возвращает статистику результатов пациентов по тесту, полу и возрасту.

**URL:** `GET /api/v1/query?method=get_lis_test_stats_by_sex_age&TestCode=10-22F&Sex=2&AgeFrom=18&AgeTo=49&DateFrom=01.01.2026&DateTo=07.01.2026`

**Параметры:** `TestCode`, `Sex` (1/2, обязателен; при «оба пола» сервис делает два запроса — Sex=1 и Sex=2 — и объединяет ответы), `AgeFrom`, `AgeTo`, `DateFrom`/`DateTo` (dd.MM.yyyy), `EquipmentId` (необязательно — фильтр по прибору). В `EquipmentId` передаётся числовой `id` прибора из `get_lis_equipment` (например, `EquipmentId=167781188` для «Alifax HBL»), не `code`; это тот же идентификатор, что `byEquipment[].equipmentId` в ответе.

**Ответ:** Текстовый префикс + JSON-объект с полями:
- `filterParams` — переданные фильтры (объект `{testCode, testName, sex, ageFrom, ageTo, dateFrom, dateTo}`; строка тоже принимается). Ответ может быть обёрнут: `{"result_type":"raw_json","data":{...}}`
- `count` — количество результатов
- `minValue`/`maxValue`/`avgValue`/`medianValue` — агрегаты
- `normalCount`/`lowCount`/`highCount`/`noNormCount` — количество по статусам нормы
- `byEquipment[]` — те же агрегаты по каждому анализатору: `{equipmentId (int64), equipment, count, minValue, maxValue, avgValue, medianValue, normalCount, lowCount, highCount, noNormCount}`. Прибор идентифицируется по `equipmentId`: например, «Mindray BS800» и «Mindray BS800.» — разные приборы с разными id
- `values[]` — массив результатов: `{age, sex, requestDate, done_date, value, valueRaw, unit, normLow, normHigh, normStatus, equipment}`; `done_date` — дата и время выполнения результата (необязательно, добавляется в KVAPI; форматы — см. «Результаты пациентов»); `equipment` — название анализатора (id в значениях нет, сервис берёт его из `byEquipment` по названию; если одно название встречается у нескольких id, значение группируется по названию без id). `normLow`/`normHigh` могут отсутствовать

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
