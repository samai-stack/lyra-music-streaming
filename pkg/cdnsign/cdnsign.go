// Package cdnsign подписывает ссылки на CDN (nginx secure_link).
// Подпись и срок лежат в пути, а не в query: тогда относительные ссылки внутри
// HLS-манифеста (варианты качества, сегменты) наследуют подпись автоматически.
//
//	/hls/{sig}/{expires}/{track_id}/master.m3u8
//	sig = base64url(md5("{expires}/{track_id} {secret}"))
package cdnsign

import (
	"crypto/md5"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
)

func Sign(baseURL, secret, trackID, file string, ttl time.Duration) (string, time.Time) {
	exp := time.Now().Add(ttl)
	e := exp.Unix()
	sum := md5.Sum([]byte(fmt.Sprintf("%d/%s %s", e, trackID, secret)))
	sig := strings.TrimRight(base64.URLEncoding.EncodeToString(sum[:]), "=")
	return fmt.Sprintf("%s/hls/%s/%d/%s/%s", strings.TrimRight(baseURL, "/"), sig, e, trackID, file), exp
}
