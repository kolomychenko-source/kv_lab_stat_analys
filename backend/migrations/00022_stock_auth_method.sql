-- +goose Up
-- Складская интеграция: HTTP-метод, место параметров (query/form/json) и способ аутентификации.
INSERT INTO system_settings (key, value, is_secret) VALUES
    ('reagent_stock_check_method', '', FALSE),
    ('reagent_stock_check_params_in', '', FALSE),
    ('reagent_stock_check_auth_type', '', FALSE),
    ('reagent_stock_check_auth_header', '', FALSE),
    ('reagent_stock_check_auth_login', '', TRUE)
ON CONFLICT (key) DO NOTHING;

-- +goose Down
DELETE FROM system_settings WHERE key IN ('reagent_stock_check_method', 'reagent_stock_check_params_in',
    'reagent_stock_check_auth_type', 'reagent_stock_check_auth_header', 'reagent_stock_check_auth_login');
