-- +goose Up
-- Фильтр тревог по уровню (severity) переводится в список alert_type — индекс под этот фильтр.
CREATE INDEX IF NOT EXISTS monitoring_alerts_cfg_type_idx ON monitoring_alerts (config_id, alert_type, stat_date DESC);

-- +goose Down
DROP INDEX IF EXISTS monitoring_alerts_cfg_type_idx;
