// Сервис Stats & Royalties: статистика прослушиваний для артистов (И2),
// ежемесячные отчёты по роялти для лейблов (И3) и очередь подозрений антифрода (А3).
package main

import (
	"strconv"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"lyra/pkg/breaker"
	"lyra/pkg/cfg"
	"lyra/pkg/httpx"
	"lyra/pkg/ids"
	"lyra/pkg/pg"
)

//go:embed schema.sql
var schema string

// Ставки за засчитанное прослушивание (упрощённая модель роялти).
var rates = map[string]float64{"premium": 2.0, "free": 0.8}

const currency = "KZT"

type app struct {
	db      *pgxpool.Pool
	ch      driver.Conn
	catalog string
	http    *http.Client
}

func main() {
	c := cfg.Load()
	ctx := context.Background()
	a := &app{
		db:      pg.Connect(ctx, cfg.Str("PG_DSN", ""), schema),
		ch:      connectCH(),
		catalog: cfg.Str("CATALOG_URL", "http://catalog:8080"),
		http:    breaker.Client("catalog", 5*time.Second),
	}
	go a.monthlyLoop(ctx)

	r := httpx.Base("stats")
	r.Route("/v1", func(r chi.Router) {
		r.Use(httpx.Auth())
		r.Method("GET", "/artists/{id}/stats", httpx.H(a.artistStats))
		r.Method("GET", "/labels/{id}/stats", httpx.H(a.labelStats))
		r.Method("GET", "/labels/{id}/royalty-statements", httpx.H(a.statements))
		r.Group(func(r chi.Router) {
			r.Use(httpx.Auth("admin"))
			r.Method("GET", "/admin/fraud", httpx.H(a.fraud))
			r.Method("POST", "/admin/royalties/generate", httpx.H(a.generateNow))
		})
	})
	httpx.Serve(c.Addr, r)
}

func connectCH() driver.Conn {
	for i := 0; ; i++ {
		conn, err := clickhouse.Open(&clickhouse.Options{
			Addr: []string{cfg.Str("CLICKHOUSE_ADDR", "clickhouse:9000")},
			Auth: clickhouse.Auth{Database: "lyra", Username: cfg.Str("CLICKHOUSE_USER", "default"), Password: cfg.Str("CLICKHOUSE_PASSWORD", "")},
		})
		if err == nil {
			if err = conn.Ping(context.Background()); err == nil {
				return conn
			}
		}
		if i > 60 {
			panic(err)
		}
		slog.Warn("clickhouse not ready", "err", err)
		time.Sleep(2 * time.Second)
	}
}

// ───────────── Доступ ─────────────

type trackInfo struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	LabelID string `json:"label_id"`
	Album   struct {
		Title string `json:"title"`
	} `json:"album"`
	Artists []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artists"`
	ISRC string `json:"isrc"`
}

func (a *app) tracks(ctx context.Context, idsList []string) map[string]trackInfo {
	out := map[string]trackInfo{}
	for start := 0; start < len(idsList); start += 200 {
		end := min(start+200, len(idsList))
		req, _ := http.NewRequestWithContext(ctx, "GET", a.catalog+"/internal/tracks?ids="+strings.Join(idsList[start:end], ","), nil)
		resp, err := a.http.Do(req)
		if err != nil {
			continue
		}
		var body struct {
			Items []trackInfo `json:"items"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		for _, t := range body.Items {
			out[t.ID] = t
		}
	}
	return out
}

// artistLabel — лейбл исполнителя из каталога, чтобы лейбл видел статистику своих артистов.
func (a *app) artistLabel(ctx context.Context, artistID string) string {
	req, _ := http.NewRequestWithContext(ctx, "GET", a.catalog+"/v1/artists/"+artistID, nil)
	resp, err := a.http.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var body struct {
		LabelID string `json:"label_id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return body.LabelID
}

func period(r *http.Request) (time.Time, time.Time, error) {
	to := time.Now().UTC()
	from := to.AddDate(0, 0, -29)
	if s := r.URL.Query().Get("from"); s != "" {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return from, to, httpx.BadRequest("from в формате ГГГГ-ММ-ДД")
		}
		from = t
	}
	if s := r.URL.Query().Get("to"); s != "" {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return from, to, httpx.BadRequest("to в формате ГГГГ-ММ-ДД")
		}
		to = t
	}
	if to.Before(from) {
		return from, to, httpx.BadRequest("to раньше from")
	}
	return from, to, nil
}

// ───────────── Статистика исполнителя (И2) ─────────────

type point struct {
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
	Plays uint64 `json:"plays"`
}

// GET /v1/artists/{id}/stats?from=...&to=...&group_by=day|country|track
func (a *app) artistStats(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	who := httpx.Who(r)
	id := chi.URLParam(r, "id")
	if who.Role != "admin" && who.ArtistID != id && (who.LabelID == "" || a.artistLabel(ctx, id) != who.LabelID) {
		return httpx.ErrForbidden
	}
	from, to, err := period(r)
	if err != nil {
		return err
	}
	group := r.URL.Query().Get("group_by")
	col := map[string]string{"": "toString(day)", "day": "toString(day)", "country": "toString(country)", "track": "track_id"}[group]
	if col == "" {
		return httpx.BadRequest("group_by: day, country или track")
	}
	// Агрегаты отсортированы по (artist_id, day, ...) — запрос читает только нужный диапазон.
	rows, err := a.ch.Query(ctx, fmt.Sprintf(`SELECT %s AS k, sum(plays) FROM lyra.play_agg_artist
		WHERE artist_id = ? AND day BETWEEN ? AND ? GROUP BY k ORDER BY %s`, col, map[bool]string{true: "k", false: "2 DESC"}[col == "toString(day)"]),
		id, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	series := []point{}
	var total uint64
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.Key, &p.Plays); err != nil {
			return err
		}
		total += p.Plays
		series = append(series, p)
	}
	if col == "toString(day)" {
		series = fillDays(series, from, to)
	}
	if col == "track_id" {
		keys := make([]string, len(series))
		for i, p := range series {
			keys[i] = p.Key
		}
		info := a.tracks(ctx, keys)
		for i := range series {
			series[i].Label = info[series[i].Key].Title
		}
	}
	var listeners uint64
	_ = a.ch.QueryRow(ctx, `SELECT uniq(user_id) FROM lyra.play_events WHERE has(artist_ids, ?) AND type = 'counted' AND fraud = 0 AND day BETWEEN ? AND ?`,
		id, from, to).Scan(&listeners)
	httpx.JSON(w, 200, map[string]any{
		"artist_id": id, "from": from.Format("2006-01-02"), "to": to.Format("2006-01-02"),
		"group_by": map[string]string{"": "day"}[group] + group, "total_plays": total, "listeners": listeners, "series": series,
	})
	return nil
}

func fillDays(series []point, from, to time.Time) []point {
	m := map[string]uint64{}
	for _, p := range series {
		m[p.Key] = p.Plays
	}
	out := []point{}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		out = append(out, point{Key: k, Plays: m[k]})
	}
	return out
}

// GET /v1/labels/{id}/stats — прослушивания лейбла по дням и трекам.
func (a *app) labelStats(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	id := chi.URLParam(r, "id")
	if who.Role != "admin" && who.LabelID != id {
		return httpx.ErrForbidden
	}
	from, to, err := period(r)
	if err != nil {
		return err
	}
	rows, err := a.ch.Query(r.Context(), `SELECT toString(day), sum(plays) FROM lyra.play_agg WHERE label_id = ? AND day BETWEEN ? AND ? GROUP BY day ORDER BY day`, id, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	series := []point{}
	var total uint64
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.Key, &p.Plays); err != nil {
			return err
		}
		total += p.Plays
		series = append(series, p)
	}
	httpx.JSON(w, 200, map[string]any{"label_id": id, "total_plays": total, "series": fillDays(series, from, to)})
	return nil
}

// ───────────── Роялти (И3) ─────────────

type line struct {
	TrackID string  `json:"track_id"`
	Title   string  `json:"title"`
	Artists string  `json:"artists"`
	ISRC    string  `json:"isrc"`
	Plan    string  `json:"plan"`
	Plays   uint64  `json:"plays"`
	Rate    float64 `json:"rate"`
	Amount  float64 `json:"amount"`
}

type statement struct {
	ID          string    `json:"id"`
	LabelID     string    `json:"label_id"`
	LabelName   string    `json:"label_name"`
	Month       string    `json:"month"`
	Currency    string    `json:"currency"`
	TotalPlays  int64     `json:"total_plays"`
	TotalAmount float64   `json:"total_amount"`
	RawPlays    int64     `json:"raw_plays"`
	AggPlays    int64     `json:"agg_plays"`
	Reconciled  bool      `json:"reconciled"`
	Lines       []line    `json:"lines"`
	GeneratedAt time.Time `json:"generated_at"`
}

// GET /v1/labels/{id}/royalty-statements?month=2026-09
func (a *app) statements(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	who := httpx.Who(r)
	labelID := chi.URLParam(r, "id")
	if who.Role != "admin" && who.LabelID != labelID {
		return httpx.ErrForbidden
	}
	if m := r.URL.Query().Get("month"); m != "" {
		month, err := time.Parse("2006-01", m)
		if err != nil {
			return httpx.BadRequest("month в формате ГГГГ-ММ")
		}
		st, err := a.load(ctx, labelID, month)
		if errors.Is(err, pgx.ErrNoRows) {
			// Прошедший месяц без отчёта — строим по запросу.
			if !month.Before(firstOfMonth(time.Now().UTC())) {
				return httpx.E(404, "NOT_READY", "Отчёт за текущий месяц формируется после его окончания")
			}
			if st, err = a.generate(ctx, labelID, month); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		httpx.JSON(w, 200, st)
		return nil
	}
	rows, err := a.db.Query(ctx, `SELECT id, label_id, label_name, to_char(month,'YYYY-MM'), currency, total_plays, total_amount::float8,
		raw_plays, agg_plays, reconciled, generated_at FROM royalty_statements WHERE label_id = $1 ORDER BY month DESC`, labelID)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []statement{}
	for rows.Next() {
		var s statement
		if err := rows.Scan(&s.ID, &s.LabelID, &s.LabelName, &s.Month, &s.Currency, &s.TotalPlays, &s.TotalAmount, &s.RawPlays, &s.AggPlays, &s.Reconciled, &s.GeneratedAt); err != nil {
			return err
		}
		items = append(items, s)
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
	return nil
}

func (a *app) load(ctx context.Context, labelID string, month time.Time) (*statement, error) {
	s := &statement{}
	var lines []byte
	err := a.db.QueryRow(ctx, `SELECT id, label_id, label_name, to_char(month,'YYYY-MM'), currency, total_plays, total_amount::float8,
		raw_plays, agg_plays, reconciled, lines, generated_at FROM royalty_statements WHERE label_id = $1 AND month = $2`, labelID, month).
		Scan(&s.ID, &s.LabelID, &s.LabelName, &s.Month, &s.Currency, &s.TotalPlays, &s.TotalAmount, &s.RawPlays, &s.AggPlays, &s.Reconciled, &lines, &s.GeneratedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(lines, &s.Lines)
	return s, nil
}

// generate строит отчёт по сырым событиям (uniqExact(event_id) — каждое прослушивание
// ровно один раз) и сверяет итог с агрегатами.
func (a *app) generate(ctx context.Context, labelID string, month time.Time) (*statement, error) {
	from := firstOfMonth(month)
	to := from.AddDate(0, 1, -1)
	rows, err := a.ch.Query(ctx, `SELECT track_id, plan, uniqExact(event_id) FROM lyra.play_events
		WHERE label_id = ? AND type = 'counted' AND fraud = 0 AND day BETWEEN ? AND ?
		GROUP BY track_id, plan ORDER BY track_id, plan`, labelID, from, to)
	if err != nil {
		return nil, err
	}
	var lines []line
	var raw uint64
	for rows.Next() {
		var l line
		if err := rows.Scan(&l.TrackID, &l.Plan, &l.Plays); err != nil {
			rows.Close()
			return nil, err
		}
		raw += l.Plays
		lines = append(lines, l)
	}
	rows.Close()
	var agg uint64
	if err := a.ch.QueryRow(ctx, `SELECT sum(plays) FROM lyra.play_agg WHERE label_id = ? AND day BETWEEN ? AND ?`, labelID, from, to).Scan(&agg); err != nil {
		return nil, err
	}
	idsList := []string{}
	for _, l := range lines {
		idsList = append(idsList, l.TrackID)
	}
	info := a.tracks(ctx, idsList)
	labelName := labelID
	var total float64
	for i := range lines {
		t := info[lines[i].TrackID]
		lines[i].Title = t.Title
		lines[i].ISRC = t.ISRC
		names := []string{}
		for _, ar := range t.Artists {
			names = append(names, ar.Name)
		}
		lines[i].Artists = strings.Join(names, ", ")
		lines[i].Rate = rates[lines[i].Plan]
		lines[i].Amount = math.Round(float64(lines[i].Plays)*lines[i].Rate*100) / 100
		total += lines[i].Amount
	}
	if name := a.labelName(ctx, labelID); name != "" {
		labelName = name
	}
	if lines == nil {
		lines = []line{}
	}
	st := &statement{
		ID: ids.New("roy"), LabelID: labelID, LabelName: labelName, Month: from.Format("2006-01"), Currency: currency,
		TotalPlays: int64(raw), TotalAmount: math.Round(total*100) / 100, RawPlays: int64(raw), AggPlays: int64(agg),
		// Агрегаты могли посчитать дубль при повторной доставке — тогда сверка не сходится,
		// а деньги всё равно считаются по сырым событиям без повторов.
		Reconciled: raw == agg, Lines: lines, GeneratedAt: time.Now().UTC(),
	}
	b, _ := json.Marshal(lines)
	_, err = a.db.Exec(ctx, `INSERT INTO royalty_statements (id, label_id, label_name, month, currency, total_plays, total_amount, raw_plays, agg_plays, reconciled, lines)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (label_id, month) DO UPDATE SET label_name=$3, total_plays=$6, total_amount=$7, raw_plays=$8, agg_plays=$9,
			reconciled=$10, lines=$11, generated_at=now()`,
		st.ID, labelID, labelName, from, currency, st.TotalPlays, st.TotalAmount, st.RawPlays, st.AggPlays, st.Reconciled, b)
	if err != nil {
		return nil, err
	}
	return a.load(ctx, labelID, from)
}

func (a *app) labelName(ctx context.Context, labelID string) string {
	req, _ := http.NewRequestWithContext(ctx, "GET", a.catalog+"/internal/labels/"+labelID+"/albums", nil)
	resp, err := a.http.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var body struct {
		Name string `json:"name"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return body.Name
}

// POST /v1/admin/royalties/generate?month=2026-11 — пересчитать отчёты (в т.ч. за текущий месяц для демо).
func (a *app) generateNow(w http.ResponseWriter, r *http.Request) error {
	month := firstOfMonth(time.Now().UTC())
	if m := r.URL.Query().Get("month"); m != "" {
		t, err := time.Parse("2006-01", m)
		if err != nil {
			return httpx.BadRequest("month в формате ГГГГ-ММ")
		}
		month = t
	}
	n, err := a.generateAll(r.Context(), month)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, map[string]any{"month": month.Format("2006-01"), "statements": n})
	return nil
}

func (a *app) generateAll(ctx context.Context, month time.Time) (int, error) {
	from := firstOfMonth(month)
	rows, err := a.ch.Query(ctx, `SELECT DISTINCT label_id FROM lyra.play_events WHERE label_id <> '' AND day BETWEEN ? AND ?`, from, from.AddDate(0, 1, -1))
	if err != nil {
		return 0, err
	}
	var labels []string
	for rows.Next() {
		var l string
		if rows.Scan(&l) == nil {
			labels = append(labels, l)
		}
	}
	rows.Close()
	for _, l := range labels {
		if _, err := a.generate(ctx, l, from); err != nil {
			return 0, err
		}
	}
	return len(labels), nil
}

// monthlyLoop — отчёты за прошлый месяц формируются в первые дни нового (NFR: до 5-го числа).
func (a *app) monthlyLoop(ctx context.Context) {
	for {
		now := time.Now().UTC()
		if now.Day() <= 5 {
			prev := firstOfMonth(now).AddDate(0, -1, 0)
			var exists bool
			_ = a.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM royalty_statements WHERE month = $1)`, prev).Scan(&exists)
			if !exists {
				if n, err := a.generateAll(ctx, prev); err != nil {
					slog.Error("monthly royalties", "err", err)
				} else {
					slog.Info("monthly royalties generated", "month", prev.Format("2006-01"), "labels", n)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}

// ───────────── Антифрод (А3) ─────────────

// GET /v1/admin/fraud — аккаунты с подозрительными событиями за последние N дней.
func (a *app) fraud(w http.ResponseWriter, r *http.Request) error {
	days := 7
	if d, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && d >= 1 && d <= 90 {
		days = d
	}
	rows, err := a.ch.Query(r.Context(), `SELECT user_id, count() AS events, uniqExact(track_id) AS tracks,
		groupUniqArray(fraud_reason) AS reasons, groupUniqArray(device_id) AS devices, max(ts) AS last_ts
		FROM lyra.play_events WHERE fraud = 1 AND ts >= now() - INTERVAL ? DAY
		GROUP BY user_id ORDER BY events DESC LIMIT ?`, days, httpx.Limit(r, 50, 500))
	if err != nil {
		return err
	}
	defer rows.Close()
	type item struct {
		UserID  string    `json:"user_id"`
		Events  uint64    `json:"events"`
		Tracks  uint64    `json:"tracks"`
		Reasons []string  `json:"reasons"`
		Devices []string  `json:"devices"`
		LastTS  time.Time `json:"last_ts"`
	}
	items := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.UserID, &it.Events, &it.Tracks, &it.Reasons, &it.Devices, &it.LastTS); err != nil {
			return err
		}
		items = append(items, it)
	}
	httpx.JSON(w, 200, map[string]any{"days": days, "items": items})
	return nil
}

func firstOfMonth(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC) }
