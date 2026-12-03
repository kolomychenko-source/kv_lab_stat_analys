-- +goose Up
-- Отдельное регламентное задание загрузки контроля качества (collect_qc): час запуска.
-- По умолчанию — тот же час, что и сбор результатов пациентов (monitoring_collect_hour).
INSERT INTO system_settings (key, value, is_secret)
SELECT 'qc_collect_hour', COALESCE((SELECT value FROM system_settings WHERE key = 'monitoring_collect_hour'), '2'), FALSE
ON CONFLICT (key) DO NOTHING;

-- +goose Down
DELETE FROM system_settings WHERE key = 'qc_collect_hour';
