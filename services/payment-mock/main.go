// payment-mock — имитация внешнего платёжного шлюза (этап 2: «карты обрабатывает
// внешний шлюз, PCI DSS»). В продакшене на его месте был бы реальный провайдер;
// здесь он нужен, чтобы Subscription ходил во внешнюю систему по сети, как в архитектуре.
//
// POST /v1/charges  (заголовок Idempotency-Key обязателен)
//
//	{"payment_method": "mock_ok", "amount": 1990, "currency": "KZT"}
//
// Поведение задаётся токеном способа оплаты:
//
//	mock_ok (или любой другой)  → 200 {"status":"succeeded"}
//	*decline*                   → 402 {"status":"failed","error":"Банк отклонил платёж"}
//	*unavailable*               → 503 (шлюз «лежит» — проверка отсрочки продления)
//
// Повтор с тем же Idempotency-Key возвращает тот же ответ и не создаёт второе списание.
// GET /v1/charges — список всех списаний (для тестов: видно, что дублей нет).
package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"lyra/pkg/cfg"
	"lyra/pkg/httpx"
	"lyra/pkg/ids"
)

type charge struct {
	ID            string    `json:"id"`
	Status        string    `json:"status"`
	Error         string    `json:"error,omitempty"`
	Amount        float64   `json:"amount"`
	Currency      string    `json:"currency"`
	PaymentMethod string    `json:"payment_method"`
	CreatedAt     time.Time `json:"created_at"`
	code          int
}

type store struct {
	mu    sync.Mutex
	byKey map[string]*charge
	all   []*charge
}

func main() {
	c := cfg.Load()
	s := &store{byKey: map[string]*charge{}}
	delay := cfg.Dur("PAYMENT_DELAY", 200*time.Millisecond)

	r := httpx.Base("payment-mock")
	r.Method("POST", "/v1/charges", httpx.H(func(w http.ResponseWriter, r *http.Request) error {
		key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if key == "" {
			return httpx.BadRequest("Нужен заголовок Idempotency-Key")
		}
		var in struct {
			PaymentMethod string  `json:"payment_method"`
			Amount        float64 `json:"amount"`
			Currency      string  `json:"currency"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if strings.Contains(in.PaymentMethod, "unavailable") {
			return httpx.E(503, "UNAVAILABLE", "Шлюз временно недоступен")
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if ch, ok := s.byKey[key]; ok {
			w.Header().Set("Idempotent-Replayed", "true")
			httpx.JSON(w, ch.code, ch)
			return nil
		}
		time.Sleep(delay) // «банк думает»
		ch := &charge{ID: ids.New("gw"), Amount: in.Amount, Currency: in.Currency,
			PaymentMethod: in.PaymentMethod, CreatedAt: time.Now().UTC(), Status: "succeeded", code: 200}
		if in.PaymentMethod == "" || strings.Contains(in.PaymentMethod, "decline") {
			ch.Status, ch.Error, ch.code = "failed", "Банк отклонил платёж", http.StatusPaymentRequired
		}
		s.byKey[key] = ch
		s.all = append(s.all, ch)
		httpx.JSON(w, ch.code, ch)
		return nil
	}))
	r.Method("GET", "/v1/charges", httpx.H(func(w http.ResponseWriter, r *http.Request) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		out, _ := json.Marshal(s.all)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(out)
		return nil
	}))
	httpx.Serve(c.Addr, r)
}
