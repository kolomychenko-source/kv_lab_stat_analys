-- +goose Up
-- Исследования референсных интервалов (РИ-1 прямой метод, РИ-2 косвенный TML)
CREATE TABLE ri_studies (
    id          BIGSERIAL PRIMARY KEY,
    test_code   TEXT        NOT NULL,
    test_name   TEXT        NOT NULL DEFAULT '',
    sex         SMALLINT    NOT NULL CHECK (sex IN (1, 2)),
    age_groups  JSONB       NOT NULL DEFAULT '[]',   -- [{min,max,label}]
    analyzer    TEXT,                                 -- фильтр по анализатору (NULL = все, по каждому отдельно)
    period_from DATE        NOT NULL,
    period_to   DATE        NOT NULL,
    params      JSONB       NOT NULL DEFAULT '{}',   -- настройки расчёта
    status      TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'done', 'error')),
    error       TEXT        NOT NULL DEFAULT '',
    result      JSONB,
    created_by  BIGINT      REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ,
    CHECK (period_from <= period_to)
);
CREATE INDEX ri_studies_created_idx ON ri_studies (created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS ri_studies;
