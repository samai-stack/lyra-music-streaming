-- PostgreSQL royalties: итоговые ежемесячные отчёты для лейблов (этап 6.3).
CREATE TABLE IF NOT EXISTS royalty_statements (
    id            text PRIMARY KEY,
    label_id      text NOT NULL,
    label_name    text NOT NULL DEFAULT '',
    month         date NOT NULL,              -- первое число месяца
    currency      char(3) NOT NULL DEFAULT 'KZT',
    total_plays   bigint NOT NULL,
    total_amount  numeric(14,2) NOT NULL,
    raw_plays     bigint NOT NULL,            -- uniqExact(event_id) по сырым событиям
    agg_plays     bigint NOT NULL,            -- сумма агрегатов
    reconciled    boolean NOT NULL,           -- сверка итогов с сырыми событиями
    lines         jsonb NOT NULL,             -- по трекам и тарифам
    generated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (label_id, month)
);
