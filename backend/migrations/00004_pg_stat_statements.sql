-- +goose Up
-- Расширение pg_stat_statements (статистика медленных запросов) и настройки регламентных заданий.
-- Если расширение недоступно (нет прав/пакета), миграция не падает: раздел статистики будет пуст.
-- +goose StatementBegin
DO $$
BEGIN
    CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
EXCEPTION WHEN OTHERS THEN
    RAISE NOTICE 'pg_stat_statements недоступно: %', SQLERRM;
END
$$;
-- +goose StatementEnd

INSERT INTO system_settings (key, value, is_secret) VALUES
    ('login_stats_retention_days', '90', FALSE),
    ('query_stats_retention_days', '90', FALSE),
    ('pg_stat_reset_daily', 'false', FALSE)
ON CONFLICT (key) DO NOTHING;

DELETE FROM system_settings WHERE key = 'stats_retention_days';

-- +goose Down
INSERT INTO system_settings (key, value, is_secret) VALUES ('stats_retention_days', '365', FALSE) ON CONFLICT (key) DO NOTHING;
DELETE FROM system_settings WHERE key IN ('login_stats_retention_days', 'query_stats_retention_days', 'pg_stat_reset_daily');
