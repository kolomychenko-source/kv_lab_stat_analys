-- +goose Up
-- Правила Вестгарда для контроля качества (docs/QC_DATA_DESIGN.md §6). Пустое значение = набор по умолчанию;
-- значение — JSON-массив [{"code","enabled","level"}], редактируется через PUT /api/qc/rules.
INSERT INTO system_settings (key, value, is_secret) VALUES
    ('qc_westgard_rules', '', FALSE)
ON CONFLICT (key) DO NOTHING;

-- +goose Down
DELETE FROM system_settings WHERE key = 'qc_westgard_rules';
