-- +goose Up
-- Базовая схема КВ ЛабСтат (kv_lab_stat_analys)

-- Системные настройки (ключ/значение). Секреты хранятся зашифрованными (AES-GCM).
CREATE TABLE system_settings (
    key         TEXT PRIMARY KEY,
    value       TEXT NOT NULL DEFAULT '',
    is_secret   BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO system_settings (key, value, is_secret) VALUES
    ('lis_api_url', 'http://192.168.29.137:6060', FALSE),
    ('lis_api_key', '', TRUE),
    ('lis_api_method', 'get_lis_test_stats_by_sex_age', FALSE),
    ('lis_tests_method', 'get_lis_tests', FALSE),
    ('lis_timeout_sec', '60', FALSE),
    ('lis_test_code', '', FALSE),
    ('ldap_enabled', 'false', FALSE),
    ('ldap_host', '', FALSE),
    ('ldap_port', '389', FALSE),
    ('ldap_use_tls', 'false', FALSE),
    ('ldap_base_dn', '', FALSE),
    ('ldap_bind_dn', '', FALSE),
    ('ldap_bind_password', '', TRUE),
    ('ldap_user_filter', '(sAMAccountName=%s)', FALSE),
    ('ldap_auto_create', 'true', FALSE),
    -- Параметры анализа (лучшие практики PBRTQC, см. docs/ANALYSIS_BEST_PRACTICES.md)
    ('analysis_min_n', '30', FALSE),
    ('analysis_bias_index_threshold', '10', FALSE),
    ('analysis_shift_threshold_pct', '10', FALSE),
    ('analysis_p_value', '0.01', FALSE),
    ('analysis_ewma_lambda', '0.2', FALSE),
    ('analysis_baseline_points', '4', FALSE);

-- Пользователи (локальные и LDAP)
CREATE TABLE users (
    id             BIGSERIAL PRIMARY KEY,
    username       TEXT NOT NULL,
    display_name   TEXT NOT NULL DEFAULT '',
    email          TEXT NOT NULL DEFAULT '',
    auth_source    TEXT NOT NULL DEFAULT 'local' CHECK (auth_source IN ('local', 'ldap')),
    password_hash  TEXT,
    role           TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'user')),
    is_active      BOOLEAN NOT NULL DEFAULT TRUE,
    is_protected   BOOLEAN NOT NULL DEFAULT FALSE,
    last_login_at  TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ux_users_username ON users (lower(username));

-- Справочник тестов
CREATE TABLE tests_catalog (
    id           BIGSERIAL PRIMARY KEY,
    code         TEXT NOT NULL,
    name         TEXT NOT NULL,
    unit         TEXT NOT NULL DEFAULT '',
    description  TEXT NOT NULL DEFAULT '',
    lis_id       BIGINT NULL,            -- id теста в ЛИС (метод get_lis_tests)
    is_active    BOOLEAN NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ux_tests_catalog_code ON tests_catalog (code);
CREATE INDEX ix_tests_catalog_active ON tests_catalog (is_active);

-- Справочник диапазонов возрастов
CREATE TABLE age_ranges (
    id          BIGSERIAL PRIMARY KEY,
    code        TEXT NOT NULL,
    name        TEXT NOT NULL,
    age_from    INT NOT NULL CHECK (age_from >= 0),
    age_to      INT NOT NULL CHECK (age_to >= age_from),
    sort_order  INT NOT NULL DEFAULT 0,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ux_age_ranges_code ON age_ranges (code);
CREATE INDEX ix_age_ranges_active_sort ON age_ranges (is_active, sort_order);

INSERT INTO age_ranges (code, name, age_from, age_to, sort_order) VALUES
    ('A18_29', '18–29 лет', 18, 29, 10),
    ('A30_39', '30–39 лет', 30, 39, 20),
    ('A40_49', '40–49 лет', 40, 49, 30),
    ('A50_59', '50–59 лет', 50, 59, 40),
    ('A60_69', '60–69 лет', 60, 69, 50),
    ('A70_120', '70+ лет', 70, 120, 60);

-- Регулярные (плановые) отчёты
CREATE TABLE schedules (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT NOT NULL,
    test_id         BIGINT NOT NULL REFERENCES tests_catalog (id) ON DELETE RESTRICT,
    sex             SMALLINT NOT NULL DEFAULT 0 CHECK (sex IN (0, 1, 2)),
    age_range_ids   BIGINT[] NOT NULL DEFAULT '{}',
    period_type     TEXT NOT NULL DEFAULT 'prev_week'
                    CHECK (period_type IN ('prev_week', 'prev_month', 'last_7_days', 'last_14_days', 'last_30_days')),
    cron_expr       TEXT NOT NULL DEFAULT '0 6 * * 1',
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    next_run_at     TIMESTAMPTZ,
    last_run_at     TIMESTAMPTZ,
    last_status     TEXT NOT NULL DEFAULT '',
    last_report_id  BIGINT,
    created_by      BIGINT REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ix_schedules_due ON schedules (is_active, next_run_at);
CREATE INDEX ix_schedules_test ON schedules (test_id);

-- Отчёты (один запуск: тест + пол + период + набор возрастных диапазонов)
CREATE TABLE reports (
    id            BIGSERIAL PRIMARY KEY,
    title         TEXT NOT NULL DEFAULT '',
    test_id       BIGINT REFERENCES tests_catalog (id) ON DELETE SET NULL,
    test_code     TEXT NOT NULL,
    test_name     TEXT NOT NULL DEFAULT '',
    sex           SMALLINT NOT NULL DEFAULT 0 CHECK (sex IN (0, 1, 2)),
    date_from     DATE NOT NULL,
    date_to       DATE NOT NULL,
    status        TEXT NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'running', 'done', 'partial', 'error')),
    error         TEXT NOT NULL DEFAULT '',
    source        TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'scheduled')),
    schedule_id   BIGINT REFERENCES schedules (id) ON DELETE SET NULL,
    flags         JSONB NOT NULL DEFAULT '[]',
    age_groups    JSONB NOT NULL DEFAULT '{}',
    created_by    BIGINT REFERENCES users (id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at   TIMESTAMPTZ
);
CREATE INDEX ix_reports_test_sex_period ON reports (test_code, sex, date_from DESC);
CREATE INDEX ix_reports_created ON reports (created_at DESC);
CREATE INDEX ix_reports_schedule ON reports (schedule_id);
CREATE INDEX ix_reports_status ON reports (status);

-- Результаты по каждому возрастному диапазону
CREATE TABLE report_items (
    id              BIGSERIAL PRIMARY KEY,
    report_id       BIGINT NOT NULL REFERENCES reports (id) ON DELETE CASCADE,
    age_range_id    BIGINT REFERENCES age_ranges (id) ON DELETE SET NULL,
    age_range_code  TEXT NOT NULL DEFAULT '',
    age_range_name  TEXT NOT NULL DEFAULT '',
    age_from        INT NOT NULL,
    age_to          INT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'done', 'error')),
    error           TEXT NOT NULL DEFAULT '',
    n               INT NOT NULL DEFAULT 0,
    stats           JSONB NOT NULL DEFAULT '{}',
    observations    JSONB NOT NULL DEFAULT '[]',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ix_report_items_report ON report_items (report_id);
CREATE INDEX ix_report_items_age_code ON report_items (age_range_code);

-- +goose Down
DROP TABLE IF EXISTS report_items;
DROP TABLE IF EXISTS reports;
DROP TABLE IF EXISTS schedules;
DROP TABLE IF EXISTS age_ranges;
DROP TABLE IF EXISTS tests_catalog;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS system_settings;
