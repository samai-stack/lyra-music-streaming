// Package ids генерирует идентификаторы вида trk_8Hq2xK3pQa (как в примерах этапа 8).
package ids

import (
	"crypto/rand"
	"math/big"
)

const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

func New(prefix string) string {
	b := make([]byte, 12)
	max := big.NewInt(int64(len(alphabet)))
	for i := range b {
		n, _ := rand.Int(rand.Reader, max)
		b[i] = alphabet[n.Int64()]
	}
	return prefix + "_" + string(b)
}
