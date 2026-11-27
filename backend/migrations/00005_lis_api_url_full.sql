-- +goose Up
-- lis_api_url теперь хранит полный URL эндпоинта (…/api/v1/query); дописываем путь к прежним значениям «только хост».
UPDATE system_settings
SET value = rtrim(value, '/') || '/api/v1/query'
WHERE key = 'lis_api_url' AND value <> '' AND value NOT LIKE '%/api/v1/query%';

-- +goose Down
UPDATE system_settings
SET value = regexp_replace(value, '/api/v1/query/?$', '')
WHERE key = 'lis_api_url';
