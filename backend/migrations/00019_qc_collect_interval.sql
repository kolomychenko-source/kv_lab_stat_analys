-- +goose Up
-- Интервал внутридневной дозагрузки данных контроля качества (в минутах).
-- 0 — выключено (только ежедневная загрузка в qc_collect_hour); иначе 5–1440 мин (по умолчанию 15).
INSERT INTO system_settings (key, value, is_secret)
VALUES ('qc_collect_interval_min', '15', FALSE)
ON CONFLICT (key) DO NOTHING;

-- +goose Down
DELETE FROM system_settings WHERE key = 'qc_collect_interval_min';
