-- PostgreSQL billing: тарифы, подписки и платежи — деньги требуют транзакций (этап 4).
CREATE TABLE IF NOT EXISTS plans (
    id          text PRIMARY KEY,
    name        text NOT NULL,
    tier        text NOT NULL CHECK (tier IN ('free','premium')),
    price       numeric(12,2) NOT NULL,
    currency    char(3) NOT NULL DEFAULT 'KZT',
    period_days int NOT NULL DEFAULT 30,
    features    jsonb NOT NULL DEFAULT '[]',
    active      boolean NOT NULL DEFAULT true,
    sort        int NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS subscriptions (
    id                   text PRIMARY KEY,
    user_id              text NOT NULL,
    plan_id              text NOT NULL REFERENCES plans(id),
    status               text NOT NULL CHECK (status IN ('ACTIVE','CANCELED','EXPIRED')),
    payment_method       text NOT NULL,
    started_at           timestamptz NOT NULL DEFAULT now(),
    current_period_end   timestamptz NOT NULL,
    cancel_at_period_end boolean NOT NULL DEFAULT false,
    grace_until          timestamptz,           -- отсрочка 3 дня при отказе платёжного шлюза
    ended_at             timestamptz
);
-- Одна активная подписка на пользователя (этап 6.2).
CREATE UNIQUE INDEX IF NOT EXISTS subscriptions_one_active ON subscriptions(user_id) WHERE status = 'ACTIVE';
CREATE INDEX IF NOT EXISTS subscriptions_renewal ON subscriptions(current_period_end) WHERE status = 'ACTIVE';

CREATE TABLE IF NOT EXISTS payments (
    id              text PRIMARY KEY,
    user_id         text NOT NULL,
    subscription_id text,
    plan_id         text NOT NULL,
    amount          numeric(12,2) NOT NULL,
    currency        char(3) NOT NULL,
    status          text NOT NULL CHECK (status IN ('pending','succeeded','failed')),
    idempotency_key text NOT NULL UNIQUE,      -- 0 двойных списаний
    gateway_ref     text,
    error           text,
    kind            text NOT NULL DEFAULT 'initial' CHECK (kind IN ('initial','renewal')),
    created_at      timestamptz NOT NULL DEFAULT now()
);

INSERT INTO plans (id, name, tier, price, currency, period_days, features, sort) VALUES
  ('free', 'Бесплатный', 'free', 0, 'KZT', 0,
   '["Реклама между треками","Качество до 160 кбит/с","Без скачивания"]', 0),
  ('premium', 'Премиум', 'premium', 1990, 'KZT', 30,
   '["Без рекламы","Качество до 320 кбит/с","Скачивание для офлайна"]', 1),
  ('student', 'Студенческий', 'premium', 990, 'KZT', 30,
   '["Всё, что в Премиум","Для студентов очной формы"]', 2)
ON CONFLICT (id) DO NOTHING;
