// Package token выпускает и проверяет JWT (access 15 минут, этап 8.1).
package token

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const AccessTTL = 15 * time.Minute

type Claims struct {
	Role    string `json:"role"`
	Plan    string `json:"plan"`
	Country string `json:"country"`
	Artist  string `json:"artist,omitempty"`
	Label   string `json:"label,omitempty"`
	jwt.RegisteredClaims
}

var ErrExpired = errors.New("token expired")

func Sign(secret string, userID string, c Claims) (string, time.Time, error) {
	exp := time.Now().Add(AccessTTL)
	c.RegisteredClaims = jwt.RegisteredClaims{
		Subject:   userID,
		ExpiresAt: jwt.NewNumericDate(exp),
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		Issuer:    "lyra",
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(secret))
	return s, exp, err
}

func Parse(secret, raw string) (*Claims, error) {
	c := &Claims{}
	_, err := jwt.ParseWithClaims(raw, c, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("bad alg")
		}
		return []byte(secret), nil
	}, jwt.WithIssuer("lyra"))
	if errors.Is(err, jwt.ErrTokenExpired) {
		return nil, ErrExpired
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}
