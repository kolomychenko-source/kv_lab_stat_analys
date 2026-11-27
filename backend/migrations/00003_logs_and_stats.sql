-- +goose Up
-- Журнал ошибок/событий, статистика входов и построения запросов, экспорт логов во внешний мониторинг.

CREATE TABLE system_logs (
    id          BIGSERIAL PRIMARY KEY,
    ts          TIMESTAMPTZ NOT NULL DEFAULT now(),
    level       TEXT NOT NULL CHECK (level IN ('debug', 'info', 'warning', 'error', 'critical')),
    module      TEXT NOT NULL DEFAULT 'app',
    message     TEXT NOT NULL,
    details     JSONB NOT NULL DEFAULT '{}',
    request_id  TEXT NOT NULL DEFAULT '',
    user_id     BIGINT,
    path        TEXT NOT NULL DEFAULT '',
    status      INT NOT NULL DEFAULT 0
);
CREATE INDEX ix_system_logs_ts ON system_logs (ts DESC);
CREATE INDEX ix_system_logs_level_ts ON system_logs (level, ts DESC);
CREATE INDEX ix_system_logs_module_ts ON system_logs (module, ts DESC);

CREATE TABLE login_events (
    id           BIGSERIAL PRIMARY KEY,
    ts           TIMESTAMPTZ NOT NULL DEFAULT now(),
    username     TEXT NOT NULL,
    user_id      BIGINT REFERENCES users (id) ON DELETE SET NULL,
    success      BOOLEAN NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    auth_source  TEXT NOT NULL DEFAULT '',
    ip           TEXT NOT NULL DEFAULT '',
    user_agent   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ix_login_events_ts ON login_events (ts DESC);
CREATE INDEX ix_login_events_user_ts ON login_events (lower(username), ts DESC);
CREATE INDEX ix_login_events_success_ts ON login_events (success, ts DESC);

CREATE TABLE query_events (
    id           BIGSERIAL PRIMARY KEY,
    ts           TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id      BIGINT REFERENCES users (id) ON DELETE SET NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('lis_stats', 'lis_tests', 'report_build', 'report_rerun', 'compare', 'trend', 'schedule')),
    test_code    TEXT NOT NULL DEFAULT '',
    params       JSONB NOT NULL DEFAULT '{}',
    duration_ms  BIGINT NOT NULL DEFAULT 0,
    rows         INT NOT NULL DEFAULT 0,
    success      BOOLEAN NOT NULL DEFAULT TRUE,
    error        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ix_query_events_ts ON query_events (ts DESC);
CREATE INDEX ix_query_events_kind_ts ON query_events (kind, ts DESC);
CREATE INDEX ix_query_events_user_ts ON query_events (user_id, ts DESC);
CREATE INDEX ix_query_events_test_ts ON query_events (test_code, ts DESC);
CREATE INDEX ix_query_events_success_ts ON query_events (success, ts DESC);

INSERT INTO system_settings (key, value, is_secret) VALUES
    ('log_retention_days', '30', FALSE),
    ('stats_retention_days', '365', FALSE),
    ('log_db_min_level', 'info', FALSE),
    ('log_export_enabled', 'false', FALSE),
    ('log_export_token', '', TRUE)
ON CONFLICT (key) DO NOTHING;

-- +goose Down
DELETE FROM system_settings WHERE key IN ('log_retention_days', 'stats_retention_days', 'log_db_min_level', 'log_export_enabled', 'log_export_token');
DROP TABLE IF EXISTS query_events;
DROP TABLE IF EXISTS login_events;
DROP TABLE IF EXISTS system_logs;
