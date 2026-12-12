// Сервис Subscription: тарифы, подписки, продление и оплата через внешний шлюз (С1, А2).
// Платежи идемпотентны (Idempotency-Key): повтор запроса возвращает результат первой попытки.
// Шлюз — отдельный внешний сервис (локально его имитирует services/payment-mock);
// карты обрабатывает он, а не мы (PCI DSS). Адрес задаётся PAYMENT_GATEWAY_URL.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"lyra/pkg/cfg"
	"lyra/pkg/httpx"
	"lyra/pkg/ids"
	"lyra/pkg/pg"
)

//go:embed schema.sql
var schema string

const graceDays = 3

type app struct{ db *pgxpool.Pool }

func main() {
	c := cfg.Load()
	ctx := context.Background()
	gatewayURL = cfg.Str("PAYMENT_GATEWAY_URL", "http://payment-mock:8080")
	a := &app{db: pg.Connect(ctx, cfg.Str("PG_DSN", ""), schema)}
	go a.renewLoop(ctx)

	r := httpx.Base("subscription")
	r.Route("/v1", func(r chi.Router) {
		r.Method("GET", "/plans", httpx.H(a.plans))
		r.Group(func(r chi.Router) {
			r.Use(httpx.Auth())
			r.Method("POST", "/subscriptions", httpx.H(a.subscribe))
			r.Method("GET", "/me/subscription", httpx.H(a.mine))
			r.Method("DELETE", "/me/subscription", httpx.H(a.cancel))
			r.Method("GET", "/me/subscription/payments", httpx.H(a.payments))
		})
		r.With(httpx.Auth("admin")).Method("PUT", "/admin/plans/{plan_id}", httpx.H(a.updatePlan))
	})
	r.Method("GET", "/internal/users/{id}/plan", httpx.H(a.planOf))
	httpx.Serve(c.Addr, r)
}

// ───────────── Тарифы ─────────────

type plan struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Tier       string          `json:"tier"`
	Price      float64         `json:"price"`
	Currency   string          `json:"currency"`
	PeriodDays int             `json:"period_days"`
	Features   json.RawMessage `json:"features"`
	Active     bool            `json:"active"`
}

const planCols = `id, name, tier, price::float8, currency, period_days, features, active`

func scanPlan(row pgx.Row) (*plan, error) {
	p := &plan{}
	err := row.Scan(&p.ID, &p.Name, &p.Tier, &p.Price, &p.Currency, &p.PeriodDays, &p.Features, &p.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.E(404, "PLAN_NOT_FOUND", "Тариф не найден")
	}
	return p, err
}

func (a *app) plans(w http.ResponseWriter, r *http.Request) error {
	rows, err := a.db.Query(r.Context(), `SELECT `+planCols+` FROM plans WHERE active ORDER BY sort`)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []*plan{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return err
		}
		items = append(items, p)
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
	return nil
}

// PUT /v1/admin/plans/{plan_id} — изменить цену и условия тарифа.
func (a *app) updatePlan(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name       *string          `json:"name"`
		Price      *float64         `json:"price"`
		PeriodDays *int             `json:"period_days"`
		Features   *json.RawMessage `json:"features"`
		Active     *bool            `json:"active"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.Price != nil && *in.Price < 0 {
		return httpx.BadRequest("Цена не может быть отрицательной")
	}
	var features any
	if in.Features != nil {
		features = []byte(*in.Features)
	}
	p, err := scanPlan(a.db.QueryRow(r.Context(), `UPDATE plans SET name = coalesce($2, name), price = coalesce($3, price),
		period_days = coalesce($4, period_days), features = coalesce($5::jsonb, features), active = coalesce($6, active)
		WHERE id = $1 RETURNING `+planCols, chi.URLParam(r, "plan_id"), in.Name, in.Price, in.PeriodDays, features, in.Active))
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, p)
	return nil
}

// ───────────── Подписка ─────────────

type subscription struct {
	ID                string     `json:"id"`
	PlanID            string     `json:"plan_id"`
	PlanName          string     `json:"plan_name"`
	Tier              string     `json:"tier"`
	Status            string     `json:"status"`
	StartedAt         time.Time  `json:"started_at"`
	CurrentPeriodEnd  time.Time  `json:"current_period_end"`
	CancelAtPeriodEnd bool       `json:"cancel_at_period_end"`
	GraceUntil        *time.Time `json:"grace_until,omitempty"`
}

func (a *app) active(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, userID string) (*subscription, error) {
	s := &subscription{}
	err := q.QueryRow(ctx, `SELECT s.id, s.plan_id, p.name, p.tier, s.status, s.started_at, s.current_period_end, s.cancel_at_period_end, s.grace_until
		FROM subscriptions s JOIN plans p ON p.id = s.plan_id WHERE s.user_id = $1 AND s.status = 'ACTIVE'`, userID).
		Scan(&s.ID, &s.PlanID, &s.PlanName, &s.Tier, &s.Status, &s.StartedAt, &s.CurrentPeriodEnd, &s.CancelAtPeriodEnd, &s.GraceUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return s, err
}

type subscribeResult struct {
	Subscription *subscription `json:"subscription"`
	Payment      struct {
		ID     string  `json:"id"`
		Status string  `json:"status"`
		Amount float64 `json:"amount"`
		Error  *string `json:"error,omitempty"`
	} `json:"payment"`
	Plan string `json:"plan"` // free | premium — клиенту нужно обновить токен
}

// POST /v1/subscriptions — оформить подписку; обязателен Idempotency-Key (этап 8.1).
// Повтор с тем же ключом возвращает результат первой попытки: деньги не спишутся второй раз.
func (a *app) subscribe(w http.ResponseWriter, r *http.Request) error {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		return httpx.BadRequest("Нужен заголовок Idempotency-Key")
	}
	var in struct {
		PlanID        string `json:"plan_id"`
		PaymentMethod string `json:"payment_method"` // токен способа оплаты у шлюза (здесь: mock_ok / mock_decline)
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	uid := httpx.Who(r).UserID
	scopedKey := uid + ":" + key

	if res, err := a.replay(ctx, scopedKey, uid); err != nil || res != nil {
		if err != nil {
			return err
		}
		httpx.JSON(w, 200, res)
		return nil
	}
	p, err := scanPlan(a.db.QueryRow(ctx, `SELECT `+planCols+` FROM plans WHERE id = $1 AND active`, in.PlanID))
	if err != nil {
		return err
	}
	if p.Tier != "premium" {
		return httpx.BadRequest("Бесплатный тариф не требует оформления")
	}
	if cur, err := a.active(ctx, a.db, uid); err != nil {
		return err
	} else if cur != nil && cur.PlanID == p.ID && !cur.CancelAtPeriodEnd {
		return httpx.E(409, "ALREADY_SUBSCRIBED", "Подписка уже оформлена")
	}

	// 1. Платёж «pending» с уникальным ключом: параллельный дубль упрётся в UNIQUE.
	payID := ids.New("pay")
	_, err = a.db.Exec(ctx, `INSERT INTO payments (id, user_id, plan_id, amount, currency, status, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,'pending',$6)`, payID, uid, p.ID, p.Price, p.Currency, scopedKey)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		time.Sleep(500 * time.Millisecond)
		res, err := a.replay(ctx, scopedKey, uid)
		if err != nil {
			return err
		}
		if res == nil {
			return httpx.E(409, "PAYMENT_IN_PROGRESS", "Платёж с этим ключом ещё обрабатывается")
		}
		httpx.JSON(w, 200, res)
		return nil
	}
	if err != nil {
		return err
	}

	// 2. Списание во внешнем шлюзе.
	ref, gwErr := chargeGateway(ctx, in.PaymentMethod, p.Price, scopedKey)

	// 3. Результат и подписка — одной транзакцией.
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if gwErr != nil {
		if _, err := tx.Exec(ctx, `UPDATE payments SET status = 'failed', error = $2 WHERE id = $1`, payID, gwErr.Error()); err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		res, _ := a.replay(ctx, scopedKey, uid)
		httpx.JSON(w, 402, res)
		return nil
	}
	// Смена тарифа: старая подписка закрывается, новая начинается сейчас.
	if _, err := tx.Exec(ctx, `UPDATE subscriptions SET status = 'CANCELED', ended_at = now() WHERE user_id = $1 AND status = 'ACTIVE'`, uid); err != nil {
		return err
	}
	subID := ids.New("sub")
	if _, err := tx.Exec(ctx, `INSERT INTO subscriptions (id, user_id, plan_id, status, payment_method, current_period_end)
		VALUES ($1,$2,$3,'ACTIVE',$4, now() + make_interval(days => $5))`, subID, uid, p.ID, in.PaymentMethod, p.PeriodDays); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments SET status = 'succeeded', gateway_ref = $2, subscription_id = $3 WHERE id = $1`, payID, ref, subID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	res, err := a.replay(ctx, scopedKey, uid)
	if err != nil {
		return err
	}
	httpx.JSON(w, 201, res)
	return nil
}

// replay собирает результат по ключу идемпотентности (nil — ключ ещё не использовался).
func (a *app) replay(ctx context.Context, key, uid string) (*subscribeResult, error) {
	res := &subscribeResult{Plan: "free"}
	var subID *string
	err := a.db.QueryRow(ctx, `SELECT id, status, amount::float8, error, subscription_id FROM payments WHERE idempotency_key = $1`, key).
		Scan(&res.Payment.ID, &res.Payment.Status, &res.Payment.Amount, &res.Payment.Error, &subID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if res.Payment.Status == "pending" {
		return nil, nil
	}
	if res.Payment.Status == "failed" && res.Payment.Error == nil {
		e := "Платёж отклонён"
		res.Payment.Error = &e
	}
	if s, err := a.active(ctx, a.db, uid); err == nil && s != nil {
		res.Subscription = s
		res.Plan = s.Tier
	}
	return res, nil
}

var (
	gatewayURL    string
	gatewayClient = &http.Client{Timeout: 10 * time.Second}
)

// chargeGateway — списание через внешний платёжный шлюз (HTTP). Шлюз получает тот же
// ключ идемпотентности, как у реальных провайдеров: повтор не спишет деньги второй раз.
// Ошибка сети или 5xx — тоже ошибка: платёж помечается failed, а продление уходит в отсрочку.
func chargeGateway(ctx context.Context, method string, amount float64, idemKey string) (string, error) {
	body, _ := json.Marshal(map[string]any{"payment_method": method, "amount": amount, "currency": "KZT"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gatewayURL+"/v1/charges", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idemKey)
	resp, err := gatewayClient.Do(req)
	if err != nil {
		slog.Error("payment gateway", "err", err)
		return "", errors.New("Платёжный шлюз недоступен")
	}
	defer resp.Body.Close()
	var out struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	switch {
	case resp.StatusCode == http.StatusOK && out.Status == "succeeded":
		return out.ID, nil
	case resp.StatusCode == http.StatusPaymentRequired:
		if out.Error == "" {
			out.Error = "Банк отклонил платёж"
		}
		return "", errors.New(out.Error)
	default:
		return "", fmt.Errorf("Платёжный шлюз ответил %d", resp.StatusCode)
	}
}

func (a *app) mine(w http.ResponseWriter, r *http.Request) error {
	s, err := a.active(r.Context(), a.db, httpx.Who(r).UserID)
	if err != nil {
		return err
	}
	if s == nil {
		httpx.JSON(w, 200, map[string]any{"plan": "free", "subscription": nil})
		return nil
	}
	httpx.JSON(w, 200, map[string]any{"plan": s.Tier, "subscription": s})
	return nil
}

// DELETE /v1/me/subscription — отмена: премиум остаётся до конца оплаченного периода.
func (a *app) cancel(w http.ResponseWriter, r *http.Request) error {
	tag, err := a.db.Exec(r.Context(), `UPDATE subscriptions SET cancel_at_period_end = true WHERE user_id = $1 AND status = 'ACTIVE'`, httpx.Who(r).UserID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.E(404, "NO_SUBSCRIPTION", "Активной подписки нет")
	}
	return a.mine(w, r)
}

func (a *app) payments(w http.ResponseWriter, r *http.Request) error {
	rows, err := a.db.Query(r.Context(), `SELECT p.id, p.plan_id, p.amount::float8, p.currency, p.status, p.kind, p.error, p.created_at
		FROM payments p WHERE p.user_id = $1 ORDER BY p.created_at DESC LIMIT 50`, httpx.Who(r).UserID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type item struct {
		ID        string    `json:"id"`
		PlanID    string    `json:"plan_id"`
		Amount    float64   `json:"amount"`
		Currency  string    `json:"currency"`
		Status    string    `json:"status"`
		Kind      string    `json:"kind"`
		Error     *string   `json:"error,omitempty"`
		CreatedAt time.Time `json:"created_at"`
	}
	items := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.ID, &it.PlanID, &it.Amount, &it.Currency, &it.Status, &it.Kind, &it.Error, &it.CreatedAt); err != nil {
			return err
		}
		items = append(items, it)
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
	return nil
}

// /internal/users/{id}/plan — тариф для токена (Auth).
func (a *app) planOf(w http.ResponseWriter, r *http.Request) error {
	s, err := a.active(r.Context(), a.db, chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	plan := "free"
	if s != nil {
		plan = s.Tier
	}
	httpx.JSON(w, 200, map[string]string{"plan": plan})
	return nil
}

// ───────────── Продление ─────────────

// renewLoop продлевает подписки. Если шлюз отказал — отсрочка 3 дня и повтор позже;
// ключ идемпотентности (подписка + конец периода) защищает от двойного списания (этап 7.2).
func (a *app) renewLoop(ctx context.Context) {
	for {
		if err := a.renewDue(ctx); err != nil {
			slog.Error("renew", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

func (a *app) renewDue(ctx context.Context) error {
	rows, err := a.db.Query(ctx, `SELECT s.id, s.user_id, s.plan_id, s.payment_method, s.current_period_end, s.cancel_at_period_end, s.grace_until,
		p.price::float8, p.currency, p.period_days
		FROM subscriptions s JOIN plans p ON p.id = s.plan_id
		WHERE s.status = 'ACTIVE' AND s.current_period_end <= now() LIMIT 100`)
	if err != nil {
		return err
	}
	type due struct {
		id, user, plan, method string
		end                    time.Time
		cancel                 bool
		grace                  *time.Time
		price                  float64
		currency               string
		days                   int
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.user, &d.plan, &d.method, &d.end, &d.cancel, &d.grace, &d.price, &d.currency, &d.days); err != nil {
			rows.Close()
			return err
		}
		list = append(list, d)
	}
	rows.Close()
	for _, d := range list {
		if d.cancel {
			_, _ = a.db.Exec(ctx, `UPDATE subscriptions SET status = 'CANCELED', ended_at = now() WHERE id = $1`, d.id)
			continue
		}
		if d.grace != nil && time.Now().After(*d.grace) {
			_, _ = a.db.Exec(ctx, `UPDATE subscriptions SET status = 'EXPIRED', ended_at = now() WHERE id = $1`, d.id)
			slog.Info("subscription expired after grace", "sub", d.id)
			continue
		}
		// Одна попытка в час во время отсрочки.
		key := "renew:" + d.id + ":" + d.end.UTC().Format(time.RFC3339) + ":" + time.Now().UTC().Format("2006010215")
		payID := ids.New("pay")
		tag, err := a.db.Exec(ctx, `INSERT INTO payments (id, user_id, subscription_id, plan_id, amount, currency, status, idempotency_key, kind)
			VALUES ($1,$2,$3,$4,$5,$6,'pending',$7,'renewal') ON CONFLICT (idempotency_key) DO NOTHING`, payID, d.user, d.id, d.plan, d.price, d.currency, key)
		if err != nil || tag.RowsAffected() == 0 {
			continue
		}
		ref, gwErr := chargeGateway(ctx, d.method, d.price, key)
		if gwErr != nil {
			_, _ = a.db.Exec(ctx, `UPDATE payments SET status = 'failed', error = $2 WHERE id = $1`, payID, gwErr.Error())
			_, _ = a.db.Exec(ctx, `UPDATE subscriptions SET grace_until = coalesce(grace_until, now() + make_interval(days => $2)) WHERE id = $1`, d.id, graceDays)
			slog.Warn("renewal failed, grace period", "sub", d.id)
			continue
		}
		tx, err := a.db.Begin(ctx)
		if err != nil {
			continue
		}
		_, _ = tx.Exec(ctx, `UPDATE payments SET status = 'succeeded', gateway_ref = $2 WHERE id = $1`, payID, ref)
		_, _ = tx.Exec(ctx, `UPDATE subscriptions SET current_period_end = current_period_end + make_interval(days => $2), grace_until = NULL WHERE id = $1`, d.id, d.days)
		if err := tx.Commit(ctx); err != nil {
			slog.Error("renew commit", "err", err)
		}
	}
	return nil
}
