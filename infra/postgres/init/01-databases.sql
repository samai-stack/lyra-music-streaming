-- Database per service (этап 4): у каждого сервиса своя база.
-- Таблицы создаёт сам сервис при старте (идемпотентный DDL в services/*/schema.sql).
CREATE DATABASE users;      -- User & Auth
CREATE DATABASE billing;    -- Subscription
CREATE DATABASE catalog;    -- Catalog
CREATE DATABASE royalties;  -- Stats & Royalties (итоговые отчёты)
CREATE DATABASE uploads;    -- Upload (черновики релизов)
