# Структура проекта kv_lab_stat_analys

```
kv_lab_stat_analys/
├── backend/                        # Go-сервис (REST API + анализ)
│   ├── cmd/server/main.go          # Точка входа: конфиг, БД, планировщик, HTTP
│   ├── Dockerfile                  # Multi-stage: golang:1.24-alpine → alpine:3.20
│   ├── go.mod / go.sum
│   ├── migrations/
│   │   ├── embed.go                # Встраивает миграции в бинарник (go:embed)
│   │   ├── 00001_init.sql          # Начальная схема БД (все таблицы, индексы, данные)
│   │   └── 00002_report_analysis_opts.sql  # Колонка analysis_opts в reports (фильтр выбросов)
│   └── internal/
│       ├── auth/
│       │   ├── auth.go             # JWT (HS256), хэш паролей (bcrypt), GetUser/Login
│       │   └── ldap.go             # LDAP-аутентификация, автосоздание пользователей
│       ├── config/
│       │   └── config.go           # Конфиг из переменных окружения (DATABASE_URL, PORT, ...)
│       ├── db/
│       │   └── db.go               # pgxpool, применение миграций goose при старте
│       ├── httpapi/
│       │   ├── server.go           # Маршруты chi, middleware (auth, admin), хелперы
│       │   ├── reports.go          # Создание/получение/сравнение/тренд/перезапуск отчётов
│       │   ├── catalog.go          # CRUD тестов и возрастных диапазонов
│       │   ├── listests.go         # Поиск тестов в ЛИС (GET /api/lis/tests)
│       │   └── admin.go            # Настройки, тест-соединения ЛИС/LDAP, пользователи
│       ├── lis/
│       │   ├── client.go           # HTTP-клиент ЛИС: BuildURL, Fetch, Parse, Ping
│       │   ├── client_test.go      # Тесты клиента
│       │   ├── tests.go            # Поиск тестов (get_lis_tests), разбор упакованного ответа
│       │   └── tests_test.go       # Тесты разбора ответа get_lis_tests
│       ├── report/
│       │   ├── service.go          # Create/Run/Get/List/Delete + агрегация по возрасту
│       │   └── period.go           # Расчёт дат для prev_week, prev_month, last_N_days
│       ├── maintenance/
│       │   └── maintenance.go      # Регламентные задания: очистка, VACUUM ANALYZE, REINDEX, pg_stat_statements
│       ├── scheduler/
│       │   ├── scheduler.go        # Cron (robfig/cron v3), тикер 1 мин, запуск отчётов
│       │   └── daily.go            # Ежедневные задания загрузки ЛИС: collect_monitoring, collect_qc (час из настроек)
│       ├── secret/
│       │   └── secret.go           # AES-GCM шифрование секретов (API-ключ ЛИС, пароль LDAP)
│       ├── settings/
│       │   └── settings.go         # Чтение/запись system_settings, кэш, Params для анализа
│       └── stats/
│           ├── descriptive.go      # Describe: описательная статистика, bias index, фильтр выбросов
│           ├── compare.go          # Compare: Δ медианы, Манн–Уитни, Ходжес–Леман, возрастные группы
│           ├── trend.go            # AnalyzeTrend: EWMA, CUSUM, правила Вестгарда, тренд 7T
│           ├── hypothesis.go       # MannWhitney, HodgesLehmann, KruskalWallis, ChiSquareSF
│           └── stats_test.go       # 19 тестов (descriptive, compare, trend, hypothesis, фильтры)
│
├── frontend/                       # React + TypeScript + Tailwind
│   ├── Dockerfile                  # node:20-alpine (сборка) → nginx:1.27-alpine
│   ├── nginx.conf                  # /api/ и /health → backend:8080, SPA fallback
│   ├── index.html
│   ├── package.json / package-lock.json
│   ├── vite.config.ts
│   ├── tailwind.config.js
│   ├── tsconfig.json
│   └── src/
│       ├── main.tsx                # Точка входа React
│       ├── App.tsx                 # Маршруты (react-router v6)
│       ├── index.css               # Tailwind + кастомные классы (card, btn, input, tag-*)
│       ├── i18n/
│       │   ├── index.ts            # Функция t(key, params?)
│       │   └── ru.json             # Все строки UI на русском (367+ ключей)
│       ├── lib/
│       │   ├── api.ts              # axios-клиент, JWT из localStorage
│       │   ├── types.ts            # TypeScript-интерфейсы (Report, Summary, TrendResult, ...)
│       │   ├── format.ts           # fmt, fmtDate, fmtDateTime, fmtP, fmtSigned, sexLabel
│       │   ├── hooks.ts            # useTests, useAgeRanges (React Query)
│       │   └── store.ts            # Zustand: текущий пользователь, токен
│       ├── components/
│       │   ├── DataTable.tsx       # Таблица: фиксированный заголовок, фильтры/сортировка/столбцы (настройки в профиле)
│       │   ├── Flags.tsx           # Отображение флагов анализа (цвет по уровню)
│       │   ├── Layout.tsx          # Боковая навигация, заголовок
│       │   ├── Modal.tsx           # Модальные окна (85vh при наличии вкладок)
│       │   ├── PasswordInput.tsx   # Поле пароля с кнопкой «показать»
│       │   ├── Pickers.tsx         # SexSelect, DateRangePicker, TestPicker
│       │   ├── ChartControls.tsx   # Контролы масштаба оси Y (авто / min-max)
│       │   └── ui.tsx              # PageHeader, Kpi, Field, ErrorBox, StatusTag, Spinner
│       └── pages/
│           ├── Login.tsx           # Страница входа
│           ├── Reports.tsx         # Список отчётов + форма создания (с фильтром выбросов)
│           ├── ReportDetail.tsx    # Детали отчёта: KPI, диаграмма рассеяния, дневная динамика
│           ├── Compare.tsx         # Сравнение двух отчётов
│           ├── Trend.tsx           # Тренд: EWMA/CUSUM графики с Brush, масштаб оси Y
│           ├── Schedules.tsx       # Регулярные отчёты по расписанию
│           ├── Tests.tsx           # Справочник тестов + поиск в ЛИС
│           ├── AgeRanges.tsx       # Справочник возрастных диапазонов
│           └── admin/
│               ├── Settings.tsx    # Настройки ЛИС/LDAP/анализа + кнопки проверки соединения
│               └── Users.tsx       # Управление пользователями
│
├── scripts/
│   ├── install.sh                  # docker compose build + up
│   ├── update.sh                   # git pull + пересборка + перезапуск
│   ├── backup-db.sh                # pg_dump в backups/ (хранятся 14 последних)
│   └── restore-db.sh               # Восстановление из дампа
│
├── docs/
│   ├── API.md                      # REST API: маршруты, параметры, коды ошибок, методы ЛИС
│   ├── ANALYSIS_BEST_PRACTICES.md  # PBRTQC: методики, пороги, интерпретация
│   ├── DEPLOY.md                   # Установка, обслуживание, переменные окружения
│   └── PROJECT_STRUCTURE.md        # Этот файл
│
├── docker-compose.yml              # db (postgres:16) + backend + frontend
├── setup-env.sh                    # Интерактивная генерация .env (Linux/macOS)
├── setup-env.bat                   # Windows: запуск setup-env.ps1
├── setup-env.ps1                   # Windows: интерактивная генерация .env (PowerShell 5.1/7+)
├── Makefile                        # Цели: setup, up, down, restart, logs, ps, build, test, backup, update
├── .env.example                    # Шаблон переменных окружения
├── .gitignore                      # node_modules, dist, .env, SETUP_INFO.txt, backups/
├── .gitattributes                  # LF для sh/sql/go
├── .dockerignore
├── VERSION                         # Текущая версия (0.2.0, история — CHANGELOG.md)
├── README.md                       # Возможности, стек, быстрый старт, документация
└── ROADMAP.md                      # Дорожная карта (✅ только проверенное кодом)
```

## Схема БД

| Таблица | Назначение |
|---|---|
| `system_settings` | Настройки ключ/значение; секреты зашифрованы AES-GCM |
| `users` | Пользователи (local / ldap), роли admin/user |
| `tests_catalog` | Справочник тестов (code, name, unit, lis_id) |
| `age_ranges` | Возрастные диапазоны (code, ageFrom, ageTo) |
| `schedules` | Регулярные отчёты (cron, period_type, test, sex) |
| `reports` | Отчёт за период (тест, пол, даты, статус, flags, age_groups, analysis_opts) |
| `report_items` | Результат по одному возрастному диапазону (stats JSONB, observations JSONB) |

## Маршруты API (краткая карта)

```
GET  /health, /api/health                   # Статус сервиса
POST /api/auth/login                        # Вход
GET  /api/auth/me                           # Текущий пользователь

GET  /api/tests                             # Список тестов
GET  /api/age-ranges                        # Список возрастных диапазонов
GET  /api/lis/tests?search=                 # Поиск тестов в ЛИС

GET  /api/reports                           # Список отчётов
POST /api/reports                           # Создать отчёт
GET  /api/reports/compare?report_a=&report_b=  # Сравнение двух отчётов
GET  /api/reports/trend?test_code=&sex=...  # Тренд по серии отчётов
GET  /api/reports/{id}                      # Детали отчёта
GET  /api/reports/{id}/items/{itemId}       # Данные возрастного диапазона
POST /api/reports/{id}/rerun                # Перезапустить отчёт

GET  /api/schedules                         # Список расписаний

# Только admin:
POST/PUT/DELETE /api/tests[/{id}]
POST /api/tests/import, /api/tests/import-lis
POST/PUT/DELETE /api/age-ranges[/{id}]
DELETE /api/reports/{id}
POST/PUT/DELETE /api/schedules[/{id}]
POST /api/schedules/{id}/run
GET/PUT /api/admin/settings
POST /api/admin/settings/test-lis
POST /api/admin/settings/test-ldap
GET/POST/PUT/DELETE /api/admin/users[/{id}]
```

## Журнал, статистика, мониторинг, mock-ЛИС

```
backend/
  migrations/00003_logs_and_stats.sql   таблицы system_logs, login_events, query_events + индексы по полям фильтров
  internal/applog/                      асинхронная запись журнала в БД и stdout, очистка по сроку хранения
  internal/sysinfo/                     метрики CPU, RAM, диска, PostgreSQL для /status
  internal/httpapi/middleware.go        request id, журнал HTTP-ошибок, восстановление после panic
  internal/httpapi/logs.go              /api/admin/logs, /api/admin/logs/meta
  internal/httpapi/stats.go             /api/admin/stats/logins[/summary], /api/admin/stats/queries[/summary]
  internal/httpapi/logexport.go         /api/v1/log-export/{info,status,logs} и /api/admin/log-export/*
frontend/src/
  pages/admin/Logs.tsx                  страница «Журнал»
  pages/admin/Statistics.tsx            страница «Статистика» (вкладки «Входы» и «Запросы»)
  pages/admin/MonitoringSection.tsx     раздел «Мониторинг (КВАНИТОРИГ)» в Настройках
  pages/admin/fmt.ts                    форматирование и перевод машинных кодов
  pages/admin/Maintenance.tsx           страница «Обслуживание БД» (регламентные задания, pg_stat_statements, сроки хранения)
  components/ui.tsx                     Field, ActionField, CheckField, Pager — единая сетка форм
mock-lis/                               тестовый API ЛИС (Go, только stdlib), Dockerfile на scratch
docker-compose.mock.yml                 override: сервис mock-lis без публикации портов
```

## Уровни тревог, персональные настройки, универсальные таблицы

```
backend/
  migrations/00010_user_ui_prefs.sql             таблица user_ui_prefs (user_id, key, value JSONB) — настройки интерфейса пользователя
  migrations/00011_monitoring_alerts_type_idx.sql индекс monitoring_alerts (config_id, alert_type, stat_date) для фильтра уровня
  internal/monitoring/severity.go                уровни тревог critical/warning/info: вычисление в Go и в SQL, разбор параметра severity
  internal/monitoring/severity_test.go           тесты уровней
  internal/httpapi/uiprefs.go                    /api/me/ui-prefs[/{key}] — чтение/запись/удаление настроек текущего пользователя
  internal/httpapi/uiprefs_test.go               тесты проверки ключа и значения
frontend/src/
  lib/prefs.ts                     useUiPref, useUiPrefsAll, useTablePrefs — настройки в профиле (react-query + localStorage, сохранение с задержкой)
  components/DataTable.tsx         таблица в стиле Excel: фильтры в заголовках (значения/условия/текст/даты), сортировка, настройка столбцов, пагинация
  components/Tabs.tsx              общие вкладки (мониторинг, статистика)
  components/Weekends.tsx          подсветка выходных (сб–вс) на графиках по датам
  pages/Monitoring.tsx             вкладки «Контроль / События / Результаты пациентов» (?tab=), пояснения для врача, уровни тревог
```

## Серии по анализаторам

```
backend/
  migrations/00012_monitoring_equipment_series.sql  equipment_id в статистике/тревогах/сырых значениях, таблица monitoring_baselines
  migrations/00013_monitoring_chart_limits.sql  monitoring_configs.chart_limits (jsonb) — границы «мин–макс» графиков по полу
  internal/monitoring/baseline.go                   базовая линия на серию (пол × возраст × прибор), пересчёт цепочки по сохранённой статистике
  internal/monitoring/limits.go                     границы «мин–макс» графиков по полу: проверка и сохранение (chart_limits)
  internal/monitoring/series_test.go                тесты разбиения по приборам и расчёта базовых линий
frontend/src/
  pages/Monitoring.tsx             выбор анализатора, раздел «Сравнение анализаторов»
  pages/Monitoring.tsx             панель фильтров справа (сворачиваемая, sticky), фильтр дат в таблицах по дням и результатов пациентов
  pages/MonitoringTree.tsx         дерево «группы → тесты»: перетаскивание теста в группу, порядок групп, правка групп
  pages/MonitoringConfig.tsx       базовые линии серий, сгруппированные по анализаторам; результат пересчёта
  pages/MonitoringBaselineModal.tsx  расчёт базовой линии со страницы карты: период по умолчанию, предупреждение «нет данных после периода»
  pages/MonitoringChartLimits.tsx  панель границ «мин–макс» (М/Ж) для графиков сравнения анализаторов и карты медианы, линии на графике
```

## Контроль качества (Этап 13)

```
backend/
  migrations/00014_qc_points.sql     таблица qc_points (точки КК из ЛИС), настройка lis_qc_method, вид запроса qc_fetch
  internal/lis/qc.go                 метод get_lis_qc_data: FetchQC, разбор ответа (строки/числа), QCPoint
  internal/monitoring/qc.go          сбор КК (ежедневно 7 дней, первичный 30 дней), проверка QCMethod, сводка прибор × уровень
  internal/monitoring/qc_store.go    UPSERT/выборка qc_points, список тестов КК (только тесты мониторинга)
  internal/httpapi/qc.go             /api/qc: tests, points, summary, rules (PUT — admin), collect (admin)
  migrations/00015_qc_westgard_rules.sql  настройка qc_westgard_rules (правила Вестгарда, JSON)
  internal/monitoring/westgard.go    правила Вестгарда: набор по умолчанию, нормализация, оценка точек, сводка со статусом
  frontend/src/pages/QualityControl.tsx   раздел «Контроль качества»: сводка, Леви-Дженнингс, нарушения
  frontend/src/pages/admin/QcRulesSection.tsx  Настройки → «Контроль качества»: правила Вестгарда
  migrations/00016_qc_collect_hour.sql  настройка qc_collect_hour (час задания collect_qc)
  internal/monitoring/qc_link.go     Этап 13.3: итог КК по прибору × дню, смены серии, повышение тревог, события qc_*
  internal/scheduler/daily.go        регламентные задания collect_monitoring / collect_qc, статус для «Обслуживание БД»
  internal/monitoring/qc_report.go   Этап 13.4: блок КК отчёта, сравнение «контроль vs пациенты» по приборам (вердикты)
  internal/monitoring/qc_report_test.go  тесты сравнения и вердиктов
  migrations/00017_qc_events_reasons.sql  новые виды событий, события прибора без теста, таблица qc_point_reasons
  internal/monitoring/qc_reason_test.go  тесты причин исключения и событий прибора
  frontend/src/pages/QcJournal.tsx   Этап 13.5: журнал событий, модалки события и причины исключения, таблица исключённых точек
  frontend/src/pages/ReportQc.tsx    блок «Контроль качества» в отчёте: сводка, сравнение, смены серии, экспорт CSV
mock-lis/qc.go                       имитация get_lis_qc_data: 2 уровня, смена лота каждые 28 дней, сдвиг прибора «BS800.»
```

## Реагенты, дашборд, неподтверждённые результаты (Этап 14)

```
backend/
  migrations/00018_reagents_dashboard.sql  qc_aliases, monitoring_raw_values.done_at, настройки qc_max_gap_hours / reagent_*,
                                           таблицы reagent_udf_fields, reagent_lots, reagent_lot_photos
  migrations/00019_qc_collect_interval.sql настройка qc_collect_interval_min (внутридневная дозагрузка КК, по умолчанию 15 мин)
  migrations/00023_raw_sample_no.sql  monitoring_raw_values.sample_no / unit — номер пробы и ед. изм. результата пациента
  migrations/00024_raw_activation_date.sql  monitoring_raw_values.activation_date — дата активации пробы (строка из ЛИС)
  migrations/00025_equipment_catalog.sql   таблица equipment_catalog — локальный справочник анализаторов
  internal/httpapi/equipment.go      /api/equipment — CRUD справочника анализаторов и синхронизация из ЛИС
  frontend/src/pages/Equipment.tsx   страница «Анализаторы» (/equipment): таблица, поиск, фильтр активных, модальное окно, синхронизация
  internal/reagents/reagents.go      регистрации вскрытия реагентов, UDF-атрибуты (проверка значений), фото, поиск предыдущего лота
  internal/reagents/stock.go         запрос складской системы о предыдущем лоте (Bearer, таймаут 5 с, ошибка не блокирует)
  internal/reagents/reagents_test.go тесты нормализации, UDF и проверки склада
  internal/httpapi/reagents.go       /api/reagents*, предупреждения, автособытия reagent_lot/reagent_open, test-stock
  internal/monitoring/dashboard.go   светофор тест × прибор, постановки КК (окно 2 ч), отбраковки, смены лотов,
                                     результаты без подтверждения контролем (qc_rejected / lot_no_qc / no_qc_gap)
  internal/monitoring/dashboard_test.go  тесты светофора и классификации результатов
  internal/httpapi/dashboard.go      GET /api/dashboard (+ непросмотренные тревоги)
  internal/lis/client.go             поле done_date / doneDate в values[]
  internal/monitoring/collector.go   разбор done_date (форматы, часовой пояс сервиса) → done_at
frontend/src/
  pages/Dashboard.tsx                стартовая страница на вкладках (?tab=): «Обзор» (KPI, отбраковки, смены лотов, тревоги), «Анализаторы»
                                     (светофор с фильтром по цвету), «Результаты без подтверждения» (сводка + построчный список)
  pages/Reagents.tsx                 раздел «Реагенты»: список, регистрация с предпроверкой и складом, фото, справочник UDF
  pages/MonitoringConfig.tsx         поле «Алиасы контроля качества»
  pages/admin/Settings.tsx           секции «Состояние контроля» и «Реагенты и склад» (проверка соединения)
mock-lis/main.go                     done_date в values[], GET /stock (имитация складской системы)
```
