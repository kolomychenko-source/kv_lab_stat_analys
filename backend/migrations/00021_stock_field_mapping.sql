-- +goose Up
-- Маппинг запроса и ответа складской системы (проверка остатков предыдущего лота реагента).
INSERT INTO system_settings (key, value, is_secret) VALUES
    ('reagent_stock_check_extra_params', '', FALSE),
    ('reagent_stock_check_lot_param', '', FALSE),
    ('reagent_stock_check_field_quantity', '', FALSE),
    ('reagent_stock_check_field_available', '', FALSE)
ON CONFLICT (key) DO NOTHING;

-- +goose Down
DELETE FROM system_settings WHERE key IN ('reagent_stock_check_extra_params', 'reagent_stock_check_lot_param',
    'reagent_stock_check_field_quantity', 'reagent_stock_check_field_available');
