// Сервис Playback (этапы 4, 5, 8.3): проверяет подписку и права по стране,
// выдаёт подписанную ссылку на CDN, принимает события прослушивания (202, без записи в БД),
// хранит «что играет сейчас» для продолжения на другом устройстве и выдаёт офлайн-лицензии.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"

	"lyra/pkg/breaker"
	"lyra/pkg/bus"
	"lyra/pkg/cdnsign"
	"lyra/pkg/cfg"
	"lyra/pkg/events"
	"lyra/pkg/httpx"
	"lyra/pkg/ids"
	"lyra/pkg/metrics"
	"lyra/pkg/rdb"
	"lyra/pkg/rpc"
)

const (
	linkTTL     = time.Hour      // ссылки на аудио живут ≤ 1 ч (NFR)
	rightsTTL   = time.Hour      // кэш прав не дольше часа (этап 7.1)
	sessionTTL  = 12 * time.Hour //
	licenseTTL  = 30 * 24 * time.Hour
	maxBatch    = 500
	countedFrom = 30_000 // прослушивание засчитывается после 30 секунд
)

// Метрики из NFR (этапы 2 и 7.3). Время до первого звука и буферизацию меряет плеер
// и присылает в событиях прослушивания; ошибки выдачи ссылок считает сам Playback.
var (
	mTTFA = metrics.NewHistogram("lyra_playback_ttfa_ms", "Время от нажатия play до первого звука, мс (NFR: p95 < 1000)",
		[]float64{100, 250, 500, 750, 1000, 1500, 2000, 3000, 5000, 10000})
	mPlayed   = metrics.NewCounter("lyra_playback_played_ms_total", "Проиграно аудио, мс")
	mBuffered = metrics.NewCounter("lyra_playback_buffering_ms_total", "Паузы на буферизацию во время воспроизведения, мс (NFR: < 0,5 % от проигранного)")
	mSessions = metrics.NewCounter("lyra_playback_sessions_total", "Выдача ссылок на аудио по результату")
	mEvents   = metrics.NewCounter("lyra_playback_events_total", "Принятые события прослушивания по типу")
)

// errCode — код ошибки API для метки метрики.
func errCode(err error) string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return "INTERNAL"
}

type app struct {
	rds        *redis.Client
	prod       *bus.Producer
	rights     *rpc.RightsClient
	catalogCB  *breaker.Breaker
	cdn        string
	cdnSecret  string
	offlineKey []byte
	deviceKey  []byte
}

func main() {
	c := cfg.Load()
	rc, err := rpc.DialRights(cfg.Str("CATALOG_GRPC", "catalog:9090"))
	if err != nil {
		panic(err)
	}
	a := &app{
		rds:        rdb.Connect(c.Redis),
		prod:       bus.NewProducer(c.Brokers),
		rights:     rc,
		catalogCB:  breaker.New("catalog-grpc"),
		cdn:        cfg.Str("PUBLIC_CDN", "http://localhost:8088"),
		cdnSecret:  cfg.Str("CDN_SECRET", ""),
		offlineKey: []byte(cfg.Str("OFFLINE_KEY_SECRET", "offline")),
		deviceKey:  []byte(c.JWTSecret + ":device"),
	}
	r := httpx.Base("playback")
	r.Route("/v1", func(r chi.Router) {
		r.Use(httpx.Auth())
		r.Method("POST", "/playback/sessions", httpx.H(a.createSession))
		r.Method("POST", "/playback/events", httpx.H(a.acceptEvents))
		r.Method("GET", "/me/player", httpx.H(a.getPlayer))
		r.Method("PUT", "/me/player", httpx.H(a.putPlayer))
		r.Method("POST", "/offline/licenses", httpx.H(a.offlineLicense))
		r.Method("POST", "/offline/licenses/check", httpx.H(a.offlineCheck))
	})
	httpx.Serve(c.Addr, r)
}

// ───────────── Права на трек (gRPC к Catalog + кэш в Redis) ─────────────

func (a *app) checkRights(ctx context.Context, trackID string) (*rpc.CheckResponse, error) {
	key := "rights:" + trackID
	if b, err := a.rds.Get(ctx, key).Bytes(); err == nil {
		var cr rpc.CheckResponse
		if json.Unmarshal(b, &cr) == nil {
			return &cr, nil
		}
	}
	// Права — CP (этап 7.1): без ответа каталога ссылку не выдаём. Breaker не даёт
	// при упавшем каталоге каждому «play» ждать таймаут: после серии сбоев ответ 503
	// приходит сразу, а уже выданные ссылки и скачанные треки продолжают играть.
	var cr *rpc.CheckResponse
	err := a.catalogCB.Do(ctx, func(ctx context.Context) error {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var err error
		cr, err = a.rights.Check(cctx, trackID)
		return err
	})
	if err != nil {
		if errors.Is(err, breaker.ErrOpen) {
			slog.Warn("catalog breaker open, rights check skipped", "track", trackID)
		}
		return nil, httpx.E(503, "CATALOG_UNAVAILABLE", "Каталог временно недоступен, повторите позже")
	}
	b, _ := json.Marshal(cr)
	a.rds.Set(ctx, key, b, rightsTTL)
	return cr, nil
}

// allowed — общая проверка перед выдачей ссылки или лицензии.
func allowed(cr *rpc.CheckResponse, who httpx.Identity) error {
	if !cr.Exists {
		return httpx.ErrNotFound
	}
	owner := who.Role == "admin" || (who.LabelID != "" && who.LabelID == cr.LabelID)
	if !cr.Published && !owner {
		return httpx.ErrNotFound
	}
	if len(cr.Countries) > 0 && !slices.Contains(cr.Countries, who.Country) && !owner {
		return httpx.E(403, "NOT_AVAILABLE_IN_REGION", "Трек недоступен в вашей стране")
	}
	if cr.HLSPrefix == "" {
		return httpx.E(409, "MEDIA_NOT_READY", "Аудио ещё готовится")
	}
	return nil
}

// ───────────── Нажатие «play» ─────────────

type sessionReq struct {
	TrackID  string `json:"track_id"`
	DeviceID string `json:"device_id"`
	Network  string `json:"network"` // wifi | cellular | unknown
	Context  string `json:"context"` // album:..., playlist:... — для истории
}

type session struct {
	ID        string   `json:"session_id"`
	UserID    string   `json:"user_id"`
	TrackID   string   `json:"track_id"`
	DeviceID  string   `json:"device_id"`
	Country   string   `json:"country"`
	Plan      string   `json:"plan"`
	ArtistIDs []string `json:"artist_ids"`
	LabelID   string   `json:"label_id"`
}

// POST /v1/playback/sessions — ответ содержит всё, что нужно плееру: второй запрос к API не нужен.
func (a *app) createSession(w http.ResponseWriter, r *http.Request) error {
	err := a.issueSession(w, r)
	if err != nil {
		mSessions.Inc("result", errCode(err))
	} else {
		mSessions.Inc("result", "OK")
	}
	return err
}

func (a *app) issueSession(w http.ResponseWriter, r *http.Request) error {
	var in sessionReq
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.TrackID == "" || in.DeviceID == "" {
		return httpx.BadRequest("Нужны track_id и device_id")
	}
	who := httpx.Who(r)
	ctx := r.Context()
	cr, err := a.checkRights(ctx, in.TrackID)
	if err != nil {
		return err
	}
	if err := allowed(cr, who); err != nil {
		return err
	}
	manifest, qualities := "master_free.m3u8", []int32{}
	for _, q := range cr.Qualities {
		if who.IsPremium() || q < 320 {
			qualities = append(qualities, q)
		}
	}
	if who.IsPremium() {
		manifest = "master.m3u8"
	}
	url, exp := cdnsign.Sign(a.cdn, a.cdnSecret, in.TrackID, manifest, linkTTL)

	s := session{ID: ids.New("ps"), UserID: who.UserID, TrackID: in.TrackID, DeviceID: in.DeviceID,
		Country: who.Country, Plan: who.Plan, ArtistIDs: cr.ArtistIDs, LabelID: cr.LabelID}
	b, _ := json.Marshal(s)
	a.rds.Set(ctx, "ps:"+s.ID, b, sessionTTL)

	// Продолжение с того же места: если на другом устройстве играл этот же трек.
	var start int64
	if st, err := a.player(ctx, who.UserID); err == nil && st.TrackID == in.TrackID && st.DeviceID != in.DeviceID {
		start = st.PositionMS
	}
	startQ := int32(160)
	if in.Network == "cellular" {
		startQ = 96 // в мобильной сети начинаем с меньшего качества: первый звук быстрее
	}
	httpx.JSON(w, 200, map[string]any{
		"session_id":        s.ID,
		"manifest_url":      url,
		"expires_at":        exp.UTC().Format(time.RFC3339),
		"qualities":         qualities,
		"start_quality":     startQ,
		"start_position_ms": start,
		"duration_ms":       cr.DurationMS,
		"device_key":        a.deviceSecret(who.UserID, in.DeviceID),
		"ads":               !who.IsPremium(),
	})
	return nil
}

// deviceSecret — ключ устройства, которым клиент подписывает пачки событий.
func (a *app) deviceSecret(userID, deviceID string) string {
	m := hmac.New(sha256.New, a.deviceKey)
	m.Write([]byte(userID + "|" + deviceID))
	return hex.EncodeToString(m.Sum(nil))
}

// ───────────── События прослушивания ─────────────

type eventsReq struct {
	DeviceID string `json:"device_id"`
	Events   []struct {
		EventID   string    `json:"event_id"`
		Type      string    `json:"type"`
		TrackID   string    `json:"track_id"`
		SessionID string    `json:"session_id"`
		TS        time.Time `json:"ts"`
		PlayedMS  int64     `json:"played_ms"`
		// Показатели качества воспроизведения (необязательные, этап 7.3):
		TTFAMS   *int64 `json:"ttfa_ms,omitempty"`   // в событии start: от нажатия play до первого звука
		BufferMS *int64 `json:"buffer_ms,omitempty"` // в событиях skip/end: сколько трек стоял на буферизации
		Offline  bool   `json:"offline,omitempty"`   // играла скачанная копия
	} `json:"events"`
}

// POST /v1/playback/events — приём ничего не пишет в базу: события уходят в Kafka
// (ключ — user_id), ответ 202 «принято, но ещё не посчитано». Дубли отсекает
// stream-processor по event_id, поэтому клиент может смело повторять пачку.
func (a *app) acceptEvents(w http.ResponseWriter, r *http.Request) error {
	who := httpx.Who(r)
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		return httpx.BadRequest("Слишком большая пачка")
	}
	var in eventsReq
	if err := json.Unmarshal(body, &in); err != nil {
		return httpx.BadRequest("Некорректное тело запроса")
	}
	// Подпись тела ключом устройства (hmac-sha256=...)
	sig := strings.TrimPrefix(r.Header.Get("X-Request-Signature"), "hmac-sha256=")
	m := hmac.New(sha256.New, []byte(a.deviceSecret(who.UserID, in.DeviceID)))
	m.Write(body)
	if !hmac.Equal([]byte(sig), []byte(hex.EncodeToString(m.Sum(nil)))) {
		return httpx.E(401, "BAD_SIGNATURE", "Неверная подпись пачки событий")
	}
	if len(in.Events) > maxBatch {
		return httpx.BadRequest("Не больше 500 событий в пачке")
	}
	ctx := r.Context()
	now := time.Now().UTC()
	keys := make([]string, 0, len(in.Events))
	vals := make([]any, 0, len(in.Events))
	sessions := map[string]*session{}
	for _, e := range in.Events {
		if e.EventID == "" || e.TrackID == "" || (e.Type != "start" && e.Type != "counted" && e.Type != "skip" && e.Type != "end") {
			continue
		}
		pe := events.PlayEvent{
			EventID: e.EventID, Type: e.Type, TrackID: e.TrackID, SessionID: e.SessionID, TS: e.TS, PlayedMS: e.PlayedMS,
			UserID: who.UserID, DeviceID: in.DeviceID, Country: who.Country, Plan: who.Plan, Received: now,
		}
		if pe.TS.IsZero() || pe.TS.After(now.Add(5*time.Minute)) {
			pe.TS = now
		}
		// Правообладатели берутся из сессии на сервере, а не из запроса клиента.
		s, ok := sessions[e.SessionID]
		if !ok {
			s = a.loadSession(ctx, e.SessionID)
			sessions[e.SessionID] = s
		}
		if s != nil && s.UserID == who.UserID && s.TrackID == e.TrackID {
			pe.ArtistIDs, pe.LabelID, pe.Plan, pe.Country = s.ArtistIDs, s.LabelID, s.Plan, s.Country
		} else if cr, err := a.checkRights(ctx, e.TrackID); err == nil && cr.Exists {
			pe.ArtistIDs, pe.LabelID = cr.ArtistIDs, cr.LabelID
		} else {
			continue
		}
		keys = append(keys, who.UserID)
		vals = append(vals, pe)
		mEvents.Inc("type", e.Type)
		a.observeQoE(ctx, e.EventID, e.Type, e.PlayedMS, e.TTFAMS, e.BufferMS, e.Offline)
	}
	if len(vals) > 0 {
		if err := a.prod.PublishBatch(ctx, bus.TopicPlayEvents, keys, vals); err != nil {
			slog.Error("kafka publish", "err", err)
			return httpx.E(503, "UNAVAILABLE", "Сервис временно недоступен")
		}
	}
	httpx.JSON(w, 202, map[string]int{"accepted": len(vals)})
	return nil
}

// observeQoE учитывает показатели качества из события. Пачку клиент может прислать
// повторно, поэтому событие учитывается один раз (отметка event_id в Redis на сутки).
func (a *app) observeQoE(ctx context.Context, eventID, typ string, playedMS int64, ttfa, buffer *int64, offline bool) {
	if ttfa == nil && buffer == nil {
		return
	}
	if ok, err := a.rds.SetNX(ctx, "qoe:"+eventID, 1, 24*time.Hour).Result(); err == nil && !ok {
		return
	}
	source := "stream"
	if offline {
		source = "offline"
	}
	if typ == "start" && ttfa != nil && *ttfa >= 0 && *ttfa < 120_000 {
		mTTFA.Observe(float64(*ttfa), "source", source)
	}
	if (typ == "skip" || typ == "end") && buffer != nil && *buffer >= 0 && playedMS > 0 {
		mPlayed.Add(playedMS, "source", source)
		mBuffered.Add(min(*buffer, 3_600_000), "source", source)
	}
}

func (a *app) loadSession(ctx context.Context, id string) *session {
	if id == "" {
		return nil
	}
	b, err := a.rds.Get(ctx, "ps:"+id).Bytes()
	if err != nil {
		return nil
	}
	var s session
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}

// ───────────── Что играет сейчас (С9) ─────────────

type playerState struct {
	TrackID    string    `json:"track_id"`
	PositionMS int64     `json:"position_ms"`
	IsPlaying  bool      `json:"is_playing"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Queue      []string  `json:"queue,omitempty"`
	Context    string    `json:"context,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (a *app) player(ctx context.Context, userID string) (*playerState, error) {
	b, err := a.rds.Get(ctx, "player:"+userID).Bytes()
	if err != nil {
		return nil, err
	}
	var st playerState
	return &st, json.Unmarshal(b, &st)
}

func (a *app) getPlayer(w http.ResponseWriter, r *http.Request) error {
	st, err := a.player(r.Context(), httpx.Who(r).UserID)
	if errors.Is(err, redis.Nil) {
		w.WriteHeader(204)
		return nil
	}
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, st)
	return nil
}

func (a *app) putPlayer(w http.ResponseWriter, r *http.Request) error {
	var st playerState
	if err := httpx.Decode(r, &st); err != nil {
		return err
	}
	if len(st.Queue) > 200 {
		st.Queue = st.Queue[:200]
	}
	st.UpdatedAt = time.Now().UTC()
	b, _ := json.Marshal(st)
	if err := a.rds.Set(r.Context(), "player:"+httpx.Who(r).UserID, b, 30*24*time.Hour).Err(); err != nil {
		return err
	}
	httpx.JSON(w, 200, st)
	return nil
}

// ───────────── Офлайн (С4) ─────────────

// offlineKeyFor — ключ AES-256 для файла на конкретном устройстве. Детерминирован,
// поэтому повторная выдача лицензии не требует хранения ключей.
func (a *app) offlineKeyFor(userID, deviceID, trackID string) string {
	m := hmac.New(sha256.New, a.offlineKey)
	m.Write([]byte(userID + "|" + deviceID + "|" + trackID))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// POST /v1/offline/licenses — ключ DRM и ссылка на файл; только по подписке.
func (a *app) offlineLicense(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		TrackID  string `json:"track_id"`
		DeviceID string `json:"device_id"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	who := httpx.Who(r)
	if !who.IsPremium() {
		return httpx.E(403, "SUBSCRIPTION_REQUIRED", "Скачивание доступно только по подписке")
	}
	if in.DeviceID == "" {
		return httpx.BadRequest("Нужен device_id")
	}
	cr, err := a.checkRights(r.Context(), in.TrackID)
	if err != nil {
		return err
	}
	if err := allowed(cr, who); err != nil {
		return err
	}
	url, _ := cdnsign.Sign(a.cdn, a.cdnSecret, in.TrackID, "offline_160.m4a", linkTTL)
	httpx.JSON(w, 200, map[string]any{
		"license_id":   ids.New("lic"),
		"track_id":     in.TrackID,
		"algorithm":    "AES-256-GCM",
		"key":          a.offlineKeyFor(who.UserID, in.DeviceID, in.TrackID),
		"download_url": url,
		"expires_at":   time.Now().Add(licenseTTL).UTC().Format(time.RFC3339),
		"duration_ms":  cr.DurationMS,
	})
	return nil
}

// POST /v1/offline/licenses/check — права по стране проверяются при каждом запуске (NFR).
func (a *app) offlineCheck(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		TrackIDs []string `json:"track_ids"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	who := httpx.Who(r)
	out := map[string]string{}
	for _, id := range in.TrackIDs {
		if !who.IsPremium() {
			out[id] = "SUBSCRIPTION_REQUIRED"
			continue
		}
		cr, err := a.checkRights(r.Context(), id)
		if err != nil {
			out[id] = "UNKNOWN"
			continue
		}
		if err := allowed(cr, who); err != nil {
			var he *httpx.Error
			if errors.As(err, &he) {
				out[id] = he.Code
			}
			continue
		}
		out[id] = "OK"
	}
	httpx.JSON(w, 200, map[string]any{"tracks": out, "checked_at": time.Now().UTC()})
	return nil
}
