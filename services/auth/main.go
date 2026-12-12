// Сервис User & Auth: регистрация, вход, профиль, блокировка аккаунтов,
// а также forward-auth для API Gateway (проверка JWT и лимиты запросов, этап 8.1).
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"lyra/pkg/breaker"
	"lyra/pkg/cfg"
	"lyra/pkg/httpx"
	"lyra/pkg/ids"
	"lyra/pkg/pg"
	"lyra/pkg/rdb"
	"lyra/pkg/token"
)

//go:embed schema.sql
var schema string

const refreshTTL = 30 * 24 * time.Hour

type app struct {
	db     *pgxpool.Pool
	rds    *redis.Client
	secret string
	subURL string
	http   *http.Client
}

type user struct {
	ID          string    `json:"id"`
	Email       *string   `json:"email,omitempty"`
	Phone       *string   `json:"phone,omitempty"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
	Country     string    `json:"country"`
	ArtistID    *string   `json:"artist_id,omitempty"`
	ArtistName  *string   `json:"artist_name,omitempty"`
	LabelID     *string   `json:"label_id,omitempty"`
	LabelName   *string   `json:"label_name,omitempty"`
	Blocked     bool      `json:"blocked"`
	BlockedWhy  *string   `json:"blocked_reason,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	Plan        string    `json:"plan,omitempty"`
	hash        string
}

const userCols = `id, email, phone, display_name, role, country, artist_id, artist_name, label_id, label_name, blocked, blocked_reason, created_at, password_hash`

func scanUser(row pgx.Row) (*user, error) {
	u := &user{}
	err := row.Scan(&u.ID, &u.Email, &u.Phone, &u.DisplayName, &u.Role, &u.Country, &u.ArtistID, &u.ArtistName,
		&u.LabelID, &u.LabelName, &u.Blocked, &u.BlockedWhy, &u.CreatedAt, &u.hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	return u, err
}

func main() {
	c := cfg.Load()
	ctx := context.Background()
	a := &app{
		db:     pg.Connect(ctx, cfg.Str("PG_DSN", ""), schema),
		rds:    rdb.Connect(c.Redis),
		secret: c.JWTSecret,
		subURL: cfg.Str("SUBSCRIPTION_URL", "http://subscription:8080"),
		http:   breaker.Client("subscription", time.Second),
	}
	a.ensureAdmin(ctx)
	a.syncBlocked(ctx)

	r := httpx.Base("auth")
	r.Get("/internal/verify", a.verify)
	r.Method("GET", "/internal/users/{id}", httpx.H(a.internalUser))

	r.Route("/v1", func(r chi.Router) {
		r.Method("POST", "/auth/register", httpx.H(a.register))
		r.Method("POST", "/auth/token", httpx.H(a.tokenHandler))
		r.Method("POST", "/auth/logout", httpx.H(a.logout))
		r.With(httpx.Auth()).Method("GET", "/me", httpx.H(a.me))
		r.Route("/admin/users", func(r chi.Router) {
			r.Use(httpx.Auth("admin"))
			r.Method("GET", "/", httpx.H(a.listUsers))
			r.Method("POST", "/{id}/block", httpx.H(a.block))
			r.Method("DELETE", "/{id}/block", httpx.H(a.unblock))
		})
	})
	httpx.Serve(c.Addr, r)
}

// ───────────── Gateway forward-auth ─────────────

var suggestPath = regexp.MustCompile(`^/v1/search/suggest`)

// verify вызывается Traefik на каждый запрос. Без токена — анонимный запрос
// (сервис сам решает, нужен ли вход), с битым или истёкшим токеном — 401.
func (a *app) verify(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Forwarded-Method") == http.MethodOptions {
		w.WriteHeader(200)
		return
	}
	fwdURI := r.Header.Get("X-Forwarded-Uri")
	raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if raw == "" {
		// EventSource не умеет ставить заголовки, поэтому SSE передаёт токен в query
		if u, err := url.Parse(fwdURI); err == nil {
			raw = u.Query().Get("access_token")
		}
	}
	ctx := r.Context()
	subject := "ip:" + clientIP(r)
	if raw != "" {
		cl, err := token.Parse(a.secret, raw)
		if errors.Is(err, token.ErrExpired) {
			httpx.Fail(w, r, httpx.E(401, "TOKEN_EXPIRED", "Срок действия токена истёк"))
			return
		}
		if err != nil {
			httpx.Fail(w, r, httpx.E(401, "UNAUTHORIZED", "Недействительный токен"))
			return
		}
		if blocked, _ := a.rds.SIsMember(ctx, "blocked_users", cl.Subject).Result(); blocked {
			httpx.Fail(w, r, httpx.E(403, "ACCOUNT_BLOCKED", "Аккаунт заблокирован"))
			return
		}
		subject = "u:" + cl.Subject
		w.Header().Set("X-User-Id", cl.Subject)
		w.Header().Set("X-User-Role", cl.Role)
		w.Header().Set("X-User-Plan", cl.Plan)
		w.Header().Set("X-User-Country", cl.Country)
		w.Header().Set("X-User-Artist", cl.Artist)
		w.Header().Set("X-User-Label", cl.Label)
	}
	// Лимиты (этап 8.1): 300 запросов в минуту на пользователя, 10 в секунду на подсказки поиска.
	now := time.Now()
	if ok, ttl := rdb.Allow(ctx, a.rds, fmt.Sprintf("rl:%s:%d", subject, now.Unix()/60), 300, time.Minute); !ok {
		tooMany(w, r, ttl)
		return
	}
	if suggestPath.MatchString(fwdURI) {
		if ok, _ := rdb.Allow(ctx, a.rds, fmt.Sprintf("rls:%s:%d", subject, now.Unix()), 10, time.Second); !ok {
			tooMany(w, r, time.Second)
			return
		}
	}
	w.WriteHeader(200)
}

func tooMany(w http.ResponseWriter, r *http.Request, ttl time.Duration) {
	secs := int(ttl.Seconds())
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", fmt.Sprint(secs))
	httpx.Fail(w, r, httpx.E(429, "RATE_LIMITED", "Слишком много запросов"))
}

func clientIP(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		return strings.TrimSpace(strings.Split(f, ",")[0])
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

// ───────────── Регистрация и вход ─────────────

type registerReq struct {
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	Country     string `json:"country"`
	Role        string `json:"role"` // listener | artist | label
	ArtistName  string `json:"artist_name"`
	LabelName   string `json:"label_name"`
}

func (a *app) register(w http.ResponseWriter, r *http.Request) error {
	var in registerReq
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.Phone = strings.TrimSpace(in.Phone)
	if in.Email == "" && in.Phone == "" {
		return httpx.BadRequest("Укажите email или телефон")
	}
	if in.Email != "" && !strings.Contains(in.Email, "@") {
		return httpx.BadRequest("Некорректный email")
	}
	if len(in.Password) < 8 {
		return httpx.BadRequest("Пароль должен быть не короче 8 символов")
	}
	if in.Role == "" {
		in.Role = "listener"
	}
	if in.Role != "listener" && in.Role != "artist" && in.Role != "label" {
		return httpx.BadRequest("Недопустимая роль")
	}
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	if len(in.Country) != 2 {
		in.Country = "KZ"
	}
	if in.DisplayName == "" {
		in.DisplayName = strings.Split(in.Email+in.Phone, "@")[0]
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	u := &user{ID: ids.New("usr"), DisplayName: in.DisplayName, Role: in.Role, Country: in.Country}
	var artistID, artistName, labelID, labelName *string
	switch in.Role {
	case "artist":
		// У самостоятельного исполнителя есть собственный «лейбл» для отчётов по роялти.
		name := firstNonEmpty(in.ArtistName, in.DisplayName)
		aid, lid, lname := ids.New("art"), ids.New("lbl"), name+" (самиздат)"
		artistID, artistName, labelID, labelName = &aid, &name, &lid, &lname
	case "label":
		name := firstNonEmpty(in.LabelName, in.DisplayName)
		lid := ids.New("lbl")
		labelID, labelName = &lid, &name
	}
	_, err = a.db.Exec(r.Context(), `INSERT INTO users (id, email, phone, password_hash, display_name, role, country, artist_id, artist_name, label_id, label_name)
		VALUES ($1, NULLIF($2,''), NULLIF($3,''), $4, $5, $6, $7, $8, $9, $10, $11)`,
		u.ID, in.Email, in.Phone, string(hash), u.DisplayName, u.Role, u.Country, artistID, artistName, labelID, labelName)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return httpx.E(409, "ALREADY_EXISTS", "Пользователь с таким email или телефоном уже есть")
		}
		return err
	}
	full, err := a.byID(r.Context(), u.ID)
	if err != nil {
		return err
	}
	resp, err := a.issue(r.Context(), full)
	if err != nil {
		return err
	}
	httpx.JSON(w, 201, resp)
	return nil
}

type tokenReq struct {
	GrantType    string `json:"grant_type"` // password | refresh_token
	Login        string `json:"login"`
	Password     string `json:"password"`
	RefreshToken string `json:"refresh_token"`
}

func (a *app) tokenHandler(w http.ResponseWriter, r *http.Request) error {
	var in tokenReq
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	switch in.GrantType {
	case "password", "":
		login := strings.ToLower(strings.TrimSpace(in.Login))
		// 5 попыток входа в минуту на аккаунт (этап 8.1)
		if ok, ttl := rdb.Allow(ctx, a.rds, "login:"+login, 5, time.Minute); !ok {
			tooMany(w, r, ttl)
			return nil
		}
		u, err := scanUser(a.db.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE email = $1 OR phone = $1`, login))
		if err != nil || bcrypt.CompareHashAndPassword([]byte(u.hash), []byte(in.Password)) != nil {
			return httpx.E(401, "INVALID_CREDENTIALS", "Неверный логин или пароль")
		}
		if u.Blocked {
			return httpx.E(403, "ACCOUNT_BLOCKED", "Аккаунт заблокирован")
		}
		resp, err := a.issue(ctx, u)
		if err != nil {
			return err
		}
		httpx.JSON(w, 200, resp)
	case "refresh_token":
		h := hashToken(in.RefreshToken)
		var userID string
		// Ротация: старый refresh-токен отзывается, выдаётся новая пара.
		err := a.db.QueryRow(ctx, `UPDATE refresh_tokens SET revoked = true
			WHERE token_hash = $1 AND NOT revoked AND expires_at > now() RETURNING user_id`, h).Scan(&userID)
		if err != nil {
			return httpx.E(401, "INVALID_REFRESH_TOKEN", "Сессия истекла, войдите снова")
		}
		u, err := a.byID(ctx, userID)
		if err != nil {
			return err
		}
		if u.Blocked {
			return httpx.E(403, "ACCOUNT_BLOCKED", "Аккаунт заблокирован")
		}
		resp, err := a.issue(ctx, u)
		if err != nil {
			return err
		}
		httpx.JSON(w, 200, resp)
	default:
		return httpx.BadRequest("Неизвестный grant_type")
	}
	return nil
}

func (a *app) logout(w http.ResponseWriter, r *http.Request) error {
	var in tokenReq
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	_, err := a.db.Exec(r.Context(), `UPDATE refresh_tokens SET revoked = true WHERE token_hash = $1`, hashToken(in.RefreshToken))
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

type tokenResp struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	User         *user     `json:"user"`
}

// issue выпускает пару токенов. Тариф берётся у Subscription: Gateway потом
// передаёт его сервисам из токена, не обращаясь в базу.
func (a *app) issue(ctx context.Context, u *user) (*tokenResp, error) {
	u.Plan = a.planOf(ctx, u.ID)
	access, exp, err := token.Sign(a.secret, u.ID, token.Claims{
		Role: u.Role, Plan: u.Plan, Country: u.Country,
		Artist: deref(u.ArtistID), Label: deref(u.LabelID),
	})
	if err != nil {
		return nil, err
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	refresh := hex.EncodeToString(b)
	if _, err := a.db.Exec(ctx, `INSERT INTO refresh_tokens (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		hashToken(refresh), u.ID, time.Now().Add(refreshTTL)); err != nil {
		return nil, err
	}
	return &tokenResp{AccessToken: access, RefreshToken: refresh, ExpiresAt: exp, User: u}, nil
}

func (a *app) planOf(ctx context.Context, userID string) string {
	req, _ := http.NewRequestWithContext(ctx, "GET", a.subURL+"/internal/users/"+userID+"/plan", nil)
	resp, err := a.http.Do(req)
	if err != nil {
		slog.Warn("subscription unavailable, plan=free", "err", err)
		return "free"
	}
	defer resp.Body.Close()
	var out struct {
		Plan string `json:"plan"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil || out.Plan == "" {
		return "free"
	}
	return out.Plan
}

func (a *app) me(w http.ResponseWriter, r *http.Request) error {
	u, err := a.byID(r.Context(), httpx.Who(r).UserID)
	if err != nil {
		return err
	}
	u.Plan = httpx.Who(r).Plan
	httpx.JSON(w, 200, u)
	return nil
}

func (a *app) internalUser(w http.ResponseWriter, r *http.Request) error {
	u, err := a.byID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, u)
	return nil
}

// ───────────── Администрирование ─────────────

func (a *app) listUsers(w http.ResponseWriter, r *http.Request) error {
	q := "%" + strings.ToLower(r.URL.Query().Get("q")) + "%"
	limit := httpx.Limit(r, 50, 200)
	cursor := r.URL.Query().Get("cursor") // created_at|id последнего элемента
	args := []any{q, limit + 1}
	where := `(lower(coalesce(email,'')) LIKE $1 OR lower(display_name) LIKE $1 OR coalesce(phone,'') LIKE $1 OR id = $3)`
	args = append(args, r.URL.Query().Get("q"))
	if cursor != "" {
		where += ` AND id < $4`
		args = append(args, cursor)
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+userCols+` FROM users WHERE `+where+` ORDER BY id DESC LIMIT $2`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []*user{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return err
		}
		items = append(items, u)
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[limit-1].ID
	}
	httpx.JSON(w, 200, map[string]any{"items": items, "next_cursor": next})
	return nil
}

func (a *app) block(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Reason string `json:"reason"`
	}
	_ = httpx.Decode(r, &in)
	id := chi.URLParam(r, "id")
	tag, err := a.db.Exec(r.Context(), `UPDATE users SET blocked = true, blocked_reason = $2 WHERE id = $1 AND role <> 'admin'`, id, in.Reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.ErrNotFound
	}
	// Gateway проверяет блокировку по множеству в Redis: доступ закрывается сразу,
	// не дожидаясь истечения access-токена.
	a.rds.SAdd(r.Context(), "blocked_users", id)
	_, _ = a.db.Exec(r.Context(), `UPDATE refresh_tokens SET revoked = true WHERE user_id = $1`, id)
	w.WriteHeader(204)
	return nil
}

func (a *app) unblock(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if _, err := a.db.Exec(r.Context(), `UPDATE users SET blocked = false, blocked_reason = NULL WHERE id = $1`, id); err != nil {
		return err
	}
	a.rds.SRem(r.Context(), "blocked_users", id)
	w.WriteHeader(204)
	return nil
}

// ───────────── Служебное ─────────────

func (a *app) byID(ctx context.Context, id string) (*user, error) {
	return scanUser(a.db.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = $1`, id))
}

// ensureAdmin создаёт администратора из переменных окружения (тестовая учётка).
func (a *app) ensureAdmin(ctx context.Context) {
	email, pass := cfg.Str("ADMIN_EMAIL", ""), cfg.Str("ADMIN_PASSWORD", "")
	if email == "" || pass == "" {
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	_, err := a.db.Exec(ctx, `INSERT INTO users (id, email, password_hash, display_name, role, country)
		VALUES ($1, $2, $3, 'Администратор', 'admin', 'KZ') ON CONFLICT (email) DO NOTHING`, ids.New("usr"), email, string(hash))
	if err != nil {
		slog.Error("ensure admin", "err", err)
	}
}

func (a *app) syncBlocked(ctx context.Context) {
	rows, err := a.db.Query(ctx, `SELECT id FROM users WHERE blocked`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			a.rds.SAdd(ctx, "blocked_users", id)
		}
	}
}

func hashToken(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
