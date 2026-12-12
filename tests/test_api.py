"""Интеграционные тесты Lyra: ходят в поднятый стек через API Gateway (как клиент).

Запуск (стек поднят, seed выполнен):
    python -m unittest discover -s tests -v

Только стандартная библиотека Python 3.10+. Адреса можно переопределить:
LYRA_API (по умолчанию http://localhost:8000), LYRA_PAYMENT_MOCK (http://localhost:8089).
Тесты, которым нужен опубликованный каталог, используют seed/demo_ids.json
(его пишет seed/seed.py) и пропускаются, если файла нет.
"""
import hashlib
import hmac
import json
import os
import secrets
import time
import unittest
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timedelta, timezone

API = os.environ.get("LYRA_API", "http://localhost:8000")
PAYMENT_MOCK = os.environ.get("LYRA_PAYMENT_MOCK", "http://localhost:8089")
ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def _env():
    path = os.path.join(ROOT, ".env")
    if not os.path.exists(path):
        path = os.path.join(ROOT, ".env.example")
    out = {}
    for line in open(path, encoding="utf-8"):
        line = line.strip()
        if line and not line.startswith("#") and "=" in line:
            k, v = line.split("=", 1)
            out[k] = v
    return out


ENV = _env()
DEMO_PATH = os.path.join(ROOT, "seed", "demo_ids.json")
DEMO = json.load(open(DEMO_PATH, encoding="utf-8")) if os.path.exists(DEMO_PATH) else None
needs_seed = unittest.skipUnless(DEMO, "нет seed/demo_ids.json — сначала python seed/seed.py")
# Запросы для проверки поиска: слово из демо-релиза в другой раскладке и транслитом.
# seed пишет их в demo_ids.json; по умолчанию — для релиза из seed («Ночной поезд»).
SEARCH = {"layout": "Yjxyjq", "layout_variant": "ночной", "translit": "nochnoy", **((DEMO or {}).get("search") or {})}


class Resp:
    def __init__(self, status, headers, body):
        self.status, self.headers, self.raw = status, headers, body
        try:
            self.json = json.loads(body) if body else None
        except ValueError:
            self.json = None

    def error_code(self):
        return ((self.json or {}).get("error") or {}).get("code")

    def __repr__(self):
        return f"<{self.status} {self.raw[:300]!r}>"


def call(method, path, body=None, token=None, headers=None, raw=None, base=API):
    h = dict(headers or {})
    data = raw
    if body is not None:
        data = json.dumps(body).encode()
        h["Content-Type"] = "application/json"
    if token:
        h["Authorization"] = "Bearer " + token
    req = urllib.request.Request(base + path, data=data, method=method, headers=h)
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            return Resp(r.status, r.headers, r.read())
    except urllib.error.HTTPError as e:
        return Resp(e.code, e.headers, e.read())


def new_user(role="listener", country="KZ", **extra):
    email = f"t_{role}_{secrets.token_hex(5)}@test.lyra"
    pw = "test-" + secrets.token_hex(6)
    r = call("POST", "/v1/auth/register", {"email": email, "password": pw, "role": role,
                                           "country": country, "display_name": "Тест " + role, **extra})
    assert r.status == 201, r
    return {"email": email, "password": pw, "token": r.json["access_token"],
            "refresh": r.json["refresh_token"], "user": r.json["user"]}


def login(email, password):
    r = call("POST", "/v1/auth/token", {"grant_type": "password", "login": email, "password": password})
    assert r.status == 200, r
    return r.json["access_token"]


_admin = None


def admin_token():
    global _admin
    if _admin is None:
        _admin = login(ENV["ADMIN_EMAIL"], ENV["ADMIN_PASSWORD"])
    return _admin


def subscribe(token, key=None, method="mock_ok", plan="premium"):
    return call("POST", "/v1/subscriptions", {"plan_id": plan, "payment_method": method}, token,
                {"Idempotency-Key": key or secrets.token_hex(8)})


class T01Gateway(unittest.TestCase):
    def test_plans_public(self):
        r = call("GET", "/v1/plans")
        self.assertEqual(r.status, 200, r)
        ids = [p["id"] for p in r.json["items"]] if isinstance(r.json, dict) else [p["id"] for p in r.json]
        self.assertIn("premium", ids)

    def test_unknown_route_404(self):
        self.assertEqual(call("GET", "/v1/definitely-not-here").status, 404)

    def test_request_id_header(self):
        r = call("GET", "/v1/plans")
        self.assertTrue(r.headers.get("X-Request-Id"))


class T02Auth(unittest.TestCase):
    """С1: регистрация, вход, обновление токенов; единый формат ошибок."""

    def test_register_login_refresh_me(self):
        u = new_user()
        self.assertEqual(u["user"]["role"], "listener")
        me = call("GET", "/v1/me", token=u["token"])
        self.assertEqual(me.status, 200, me)
        self.assertEqual(me.json["email"], u["email"])

        tok = login(u["email"], u["password"])
        self.assertTrue(tok)

        r = call("POST", "/v1/auth/token", {"grant_type": "refresh_token", "refresh_token": u["refresh"]})
        self.assertEqual(r.status, 200, r)
        # ротация: старый refresh-токен второй раз не принимается
        r2 = call("POST", "/v1/auth/token", {"grant_type": "refresh_token", "refresh_token": u["refresh"]})
        self.assertEqual(r2.status, 401)
        self.assertEqual(r2.error_code(), "INVALID_REFRESH_TOKEN")

    def test_error_format_and_validation(self):
        r = call("POST", "/v1/auth/register", {"email": "x@test.lyra", "password": "123"})
        self.assertEqual(r.status, 400)
        err = r.json["error"]
        self.assertEqual(err["code"], "BAD_REQUEST")
        self.assertTrue(err["message"])
        self.assertTrue(err["request_id"])

    def test_duplicate_email(self):
        u = new_user()
        r = call("POST", "/v1/auth/register", {"email": u["email"], "password": "another-pass-1"})
        self.assertEqual(r.status, 409)
        self.assertEqual(r.error_code(), "ALREADY_EXISTS")

    def test_wrong_password(self):
        u = new_user()
        r = call("POST", "/v1/auth/token", {"grant_type": "password", "login": u["email"], "password": "wrong-password"})
        self.assertEqual(r.status, 401)
        self.assertEqual(r.error_code(), "INVALID_CREDENTIALS")

    def test_protected_without_token(self):
        self.assertEqual(call("GET", "/v1/me").status, 401)
        self.assertEqual(call("POST", "/v1/playlists", {"title": "x"}).status, 401)

    def test_forged_token_rejected(self):
        self.assertEqual(call("GET", "/v1/me", token="eyJhbGciOiJIUzI1NiJ9.e30.forged").status, 401)


class T03Subscription(unittest.TestCase):
    """С1, NFR «0 двойных списаний»: Idempotency-Key + внешний платёжный шлюз (mock)."""

    def test_idempotency_key_required(self):
        u = new_user()
        r = call("POST", "/v1/subscriptions", {"plan_id": "premium", "payment_method": "mock_ok"}, u["token"])
        self.assertEqual(r.status, 400)

    def test_subscribe_and_replay(self):
        u = new_user()
        key = "test-" + secrets.token_hex(6)
        before = call("GET", "/v1/charges", base=PAYMENT_MOCK)
        r1 = subscribe(u["token"], key)
        self.assertEqual(r1.status, 201, r1)
        self.assertEqual(r1.json["payment"]["status"], "succeeded")
        self.assertEqual(r1.json["plan"], "premium")
        r2 = subscribe(u["token"], key)
        self.assertEqual(r2.status, 200, r2)
        self.assertEqual(r2.json["payment"]["id"], r1.json["payment"]["id"])
        after = call("GET", "/v1/charges", base=PAYMENT_MOCK)
        if before.status == 200 and after.status == 200:
            # повтор не дошёл до шлюза вторым списанием
            self.assertEqual(len(after.json or []) - len(before.json or []), 1)
        mine = call("GET", "/v1/me/subscription", token=u["token"])
        self.assertEqual(mine.json["plan"], "premium")
        pays = call("GET", "/v1/me/subscription/payments", token=u["token"])
        self.assertEqual(pays.status, 200)

    def test_declined_card(self):
        u = new_user()
        r = subscribe(u["token"], method="mock_decline")
        self.assertEqual(r.status, 402, r)
        self.assertEqual(r.json["payment"]["status"], "failed")
        self.assertEqual(call("GET", "/v1/me/subscription", token=u["token"]).json["plan"], "free")

    def test_cancel(self):
        u = new_user()
        self.assertEqual(subscribe(u["token"]).status, 201)
        r = call("DELETE", "/v1/me/subscription", token=u["token"])
        self.assertEqual(r.status, 200, r)
        self.assertTrue(r.json["subscription"]["cancel_at_period_end"])

    def test_admin_plans_rbac(self):
        u = new_user()
        r = call("PUT", "/v1/admin/plans/premium", {"price": 1}, u["token"])
        self.assertEqual(r.status, 403)


class T04Library(unittest.TestCase):
    """С5, С6, С8: плейлисты, лайки, подписки на исполнителей."""

    def test_playlist_crud_and_share(self):
        u = new_user()
        r = call("POST", "/v1/playlists", {"title": "Тестовый", "is_public": False}, u["token"])
        self.assertEqual(r.status, 201, r)
        pid = r.json["id"]
        mine = call("GET", "/v1/me/playlists", token=u["token"])
        self.assertIn(pid, [p["id"] for p in mine.json["items"]])
        share = call("POST", f"/v1/playlists/{pid}/share-link", token=u["token"])
        self.assertEqual(share.status, 200, share)
        shared = call("GET", f"/v1/shared/{share.json['token']}")
        self.assertEqual(shared.status, 200, shared)
        # чужой пользователь не может менять плейлист
        other = new_user()
        r = call("PATCH", f"/v1/playlists/{pid}", {"title": "взлом"}, other["token"])
        self.assertIn(r.status, (403, 404))
        self.assertEqual(call("DELETE", f"/v1/playlists/{pid}", token=u["token"]).status, 204)

    @needs_seed
    def test_playlist_tracks_fractional_positions(self):
        u = new_user()
        t = DEMO["track_ids"]
        pid = call("POST", "/v1/playlists", {"title": "Порядок"}, u["token"]).json["id"]
        r = call("PATCH", f"/v1/playlists/{pid}/tracks",
                 {"ops": [{"op": "add", "track_id": t[0]}, {"op": "add", "track_id": t[1]},
                          {"op": "add", "track_id": t[2]}, {"op": "add", "track_id": t[0]}]}, u["token"])
        self.assertEqual(r.status, 200, r)
        pl = call("GET", f"/v1/playlists/{pid}", token=u["token"]).json
        self.assertEqual(pl["total"], 4)  # один трек может стоять дважды
        entries = pl["tracks"]
        first, last = entries[0], entries[-1]
        # переставить последний между первым и вторым дробной позицией
        mid = (entries[0]["position"] + entries[1]["position"]) / 2
        r = call("PATCH", f"/v1/playlists/{pid}/tracks",
                 {"ops": [{"op": "move", "entry_id": last["entry_id"], "position": mid},
                          {"op": "remove", "entry_id": first["entry_id"]}]}, u["token"])
        self.assertEqual(r.status, 200, r)
        pl = call("GET", f"/v1/playlists/{pid}", token=u["token"]).json
        self.assertEqual(pl["total"], 3)
        self.assertEqual(pl["tracks"][0]["entry_id"], last["entry_id"])
        # постраничная выдача курсором
        p1 = call("GET", f"/v1/playlists/{pid}?limit=2", token=u["token"]).json
        self.assertEqual(len(p1["tracks"]), 2)
        self.assertTrue(p1["next_cursor"])
        p2 = call("GET", f"/v1/playlists/{pid}?limit=2&cursor={p1['next_cursor']}", token=u["token"]).json
        self.assertEqual(len(p2["tracks"]), 1)

    @needs_seed
    def test_likes_idempotent(self):
        u = new_user()
        tid = DEMO["track_ids"][1]
        for _ in range(2):
            self.assertIn(call("PUT", f"/v1/me/likes/{tid}", token=u["token"]).status, (200, 204))
        likes = call("GET", "/v1/me/likes", token=u["token"]).json["items"]
        self.assertEqual(len(likes), 1)
        self.assertIn(call("DELETE", f"/v1/me/likes/{tid}", token=u["token"]).status, (200, 204))
        self.assertEqual(len(call("GET", "/v1/me/likes", token=u["token"]).json["items"]), 0)

    @needs_seed
    def test_follow_artist(self):
        u = new_user()
        aid = DEMO["artist_id"]
        self.assertIn(call("PUT", f"/v1/me/follows/{aid}", token=u["token"]).status, (200, 204))
        items = call("GET", "/v1/me/follows", token=u["token"]).json["items"]
        self.assertIn(aid, [i.get("artist_id") or i.get("id") for i in items])
        self.assertIn(call("DELETE", f"/v1/me/follows/{aid}", token=u["token"]).status, (200, 204))


@needs_seed
class T05CatalogSearch(unittest.TestCase):
    """С2: карточка трека, альбом, поиск с раскладкой и транслитом."""

    def test_track_card(self):
        r = call("GET", f"/v1/tracks/{DEMO['track_ids'][0]}")
        self.assertEqual(r.status, 200, r)
        self.assertIn("plays", r.json)
        self.assertTrue(r.json["isrc"] if "isrc" in r.json else True)

    def test_track_404(self):
        r = call("GET", "/v1/tracks/trk_nope")
        self.assertEqual(r.status, 404)
        self.assertEqual(r.error_code(), "NOT_FOUND")

    def test_album(self):
        r = call("GET", f"/v1/albums/{DEMO['album_id']}")
        self.assertEqual(r.status, 200)
        self.assertEqual(len(r.json["tracks"]), len(DEMO["track_ids"]))

    def test_search_plain(self):
        title = call("GET", f"/v1/albums/{DEMO['album_id']}").json["title"]
        r = call("GET", "/v1/search?" + urllib.parse.urlencode({"q": title, "type": "album"}))
        self.assertEqual(r.status, 200, r)
        self.assertTrue(any(a.get("id") == DEMO["album_id"] for a in r.json["albums"]), r)

    def test_search_wrong_layout_and_translit(self):
        # слово из демо-релиза, набранное в другой раскладке (например, «Ночной» как «Yjxyjq»)
        r = call("GET", "/v1/search?" + urllib.parse.urlencode({"q": SEARCH["layout"], "type": "track"}))
        self.assertEqual(r.status, 200)
        self.assertTrue(any(SEARCH["layout_variant"] in v.lower() for v in r.json["variants"]), r.json["variants"])
        self.assertTrue(any(t["id"] in DEMO["track_ids"] for t in r.json["tracks"]), "трек должен находиться в другой раскладке")
        r = call("GET", "/v1/search?" + urllib.parse.urlencode({"q": SEARCH["translit"], "type": "track"}))
        self.assertTrue(any(t["id"] in DEMO["track_ids"] for t in r.json["tracks"]), "трек должен находиться транслитом")

    def test_search_empty_query(self):
        self.assertEqual(call("GET", "/v1/search?q=").status, 400)


@needs_seed
class T06Playback(unittest.TestCase):
    """С3, С4, С9, NFR о защите аудио; приём событий прослушивания (этап 5)."""

    def test_session_and_signed_link(self):
        u = new_user()
        r = call("POST", "/v1/playback/sessions",
                 {"track_id": DEMO["track_ids"][0], "device_id": "dev_test", "network": "cellular"}, u["token"])
        self.assertEqual(r.status, 200, r)
        # ссылка вида /hls/<подпись>/<срок>/<трек>/master.m3u8 (nginx secure_link)
        url = r.json["manifest_url"]
        parts = url.split("/")
        self.assertEqual(parts[3], "hls")
        exp = datetime.fromisoformat(r.json["expires_at"].replace("Z", "+00:00"))
        self.assertLessEqual(exp - datetime.now(timezone.utc), timedelta(hours=1, minutes=1))
        self.assertNotIn(320, r.json["qualities"])  # 320 кбит/с только по подписке
        self.assertTrue(r.json["ads"])

        # манифест реально отдаётся CDN по подписанной ссылке…
        with urllib.request.urlopen(r.json["manifest_url"], timeout=10) as m:
            self.assertIn(b"#EXTM3U", m.read())
        # …а с поддельной подписью — нет
        forged = "/".join(parts[:4] + ["A" * len(parts[4])] + parts[5:])
        with self.assertRaises(urllib.error.HTTPError):
            urllib.request.urlopen(forged, timeout=10)

    def test_events_signed_batch_202(self):
        u = new_user()
        tid = DEMO["track_ids"][0]
        s = call("POST", "/v1/playback/sessions", {"track_id": tid, "device_id": "dev_ev"}, u["token"]).json
        now = datetime.now(timezone.utc)
        batch = {"device_id": "dev_ev", "events": [
            {"event_id": secrets.token_hex(8), "type": "start", "track_id": tid, "session_id": s["session_id"],
             "ts": now.isoformat().replace("+00:00", "Z")},
            {"event_id": secrets.token_hex(8), "type": "counted", "track_id": tid, "session_id": s["session_id"],
             "ts": (now + timedelta(seconds=30)).isoformat().replace("+00:00", "Z"), "played_ms": 30000},
        ]}
        body = json.dumps(batch).encode()
        sig = hmac.new(s["device_key"].encode(), body, hashlib.sha256).hexdigest()
        h = {"Content-Type": "application/json", "X-Request-Signature": "hmac-sha256=" + sig}
        r = call("POST", "/v1/playback/events", token=u["token"], raw=body, headers=h)
        self.assertEqual(r.status, 202, r)
        self.assertEqual(r.json["accepted"], 2)
        # повтор той же пачки безопасен (дубли отсекает stream-processor по event_id)
        self.assertEqual(call("POST", "/v1/playback/events", token=u["token"], raw=body, headers=h).status, 202)
        # неверная подпись
        bad = dict(h, **{"X-Request-Signature": "hmac-sha256=" + "0" * 64})
        r = call("POST", "/v1/playback/events", token=u["token"], raw=body, headers=bad)
        self.assertEqual(r.status, 401)
        self.assertEqual(r.error_code(), "BAD_SIGNATURE")

    def test_offline_requires_subscription(self):
        u = new_user()
        body = {"track_id": DEMO["track_ids"][0], "device_id": "dev_off"}
        r = call("POST", "/v1/offline/licenses", body, u["token"])
        self.assertEqual(r.status, 403)
        self.assertEqual(r.error_code(), "SUBSCRIPTION_REQUIRED")
        self.assertEqual(subscribe(u["token"]).status, 201)
        tok = login(u["email"], u["password"])  # новый токен несёт тариф premium
        r = call("POST", "/v1/offline/licenses", body, tok)
        self.assertEqual(r.status, 200, r)

    def test_continue_on_other_device(self):
        u = new_user()
        tid = DEMO["track_ids"][1]
        r = call("PUT", "/v1/me/player", {"track_id": tid, "position_ms": 42000, "is_playing": True,
                                          "device_id": "phone", "device_name": "Телефон"}, u["token"])
        self.assertEqual(r.status, 200, r)
        st = call("GET", "/v1/me/player", token=u["token"]).json
        self.assertEqual(st["position_ms"], 42000)
        s = call("POST", "/v1/playback/sessions", {"track_id": tid, "device_id": "laptop"}, u["token"]).json
        self.assertEqual(s["start_position_ms"], 42000)

    def test_region_rights(self):
        tid = DEMO["track_ids"][2]
        at = admin_token()
        try:
            r = call("PUT", f"/v1/admin/tracks/{tid}/territories", {"countries": ["US"]}, at)
            self.assertEqual(r.status, 200, r)
            u = new_user(country="KZ")
            r = call("POST", "/v1/playback/sessions", {"track_id": tid, "device_id": "d"}, u["token"])
            self.assertEqual(r.status, 403, r)
            self.assertEqual(r.error_code(), "NOT_AVAILABLE_IN_REGION")
            us = new_user(country="US")
            self.assertEqual(call("POST", "/v1/playback/sessions", {"track_id": tid, "device_id": "d"}, us["token"]).status, 200)
        finally:
            call("PUT", f"/v1/admin/tracks/{tid}/territories", {"countries": []}, at)


class T07ReleasesAndAdmin(unittest.TestCase):
    """И1, А1, А3 и ролевой доступ."""

    def test_listener_cannot_upload_or_moderate(self):
        u = new_user()
        self.assertEqual(call("POST", "/v1/releases", {"title": "x"}, u["token"],
                              {"Idempotency-Key": "k"}).status, 403)
        self.assertEqual(call("GET", "/v1/admin/moderation/releases?status=pending", token=u["token"]).status, 403)

    def test_release_draft_idempotent(self):
        lab = new_user(role="label", label_name="Test Label")
        body = {"title": "Тестовый релиз", "type": "single", "release_date": "2030-01-01",
                "artist_name": "Test Artist", "tracks": [{"title": "Трек 1"}]}
        r1 = call("POST", "/v1/releases", body, lab["token"], {"Idempotency-Key": "rel-1"})
        self.assertIn(r1.status, (200, 201), r1)
        r2 = call("POST", "/v1/releases", body, lab["token"], {"Idempotency-Key": "rel-1"})
        self.assertEqual(r1.json["id"], r2.json["id"])
        # без аудио и обложки отправить на модерацию нельзя
        r = call("POST", f"/v1/releases/{r1.json['id']}/submit", token=lab["token"])
        self.assertEqual(r.status, 422)
        self.assertEqual(r.error_code(), "RELEASE_INCOMPLETE")
        # загрузка файла идёт напрямую в S3 по подписанной ссылке
        tr = r1.json["tracks"][0]["track_id"]
        u = call("POST", f"/v1/releases/{r1.json['id']}/files", {"kind": "audio", "track_id": tr, "filename": "a.flac"}, lab["token"])
        self.assertEqual(u.status, 200, u)
        self.assertIn("X-Amz-Signature", u.json["upload_url"])

    def test_moderation_queue_admin(self):
        r = call("GET", "/v1/admin/moderation/releases?status=pending", token=admin_token())
        self.assertEqual(r.status, 200, r)
        self.assertIn("items", r.json)

    def test_block_user(self):
        u = new_user()
        r = call("POST", f"/v1/admin/users/{u['user']['id']}/block", {"reason": "накрутка"}, admin_token())
        self.assertIn(r.status, (200, 204), r)
        r = call("POST", "/v1/auth/token", {"grant_type": "password", "login": u["email"], "password": u["password"]})
        self.assertEqual(r.status, 403)
        self.assertEqual(r.error_code(), "ACCOUNT_BLOCKED")
        # уже выданный access-токен тоже перестаёт работать
        self.assertIn(call("GET", "/v1/me", token=u["token"]).status, (401, 403))


class T08StatsHome(unittest.TestCase):
    """С7, И2, И3."""

    def test_home(self):
        u = new_user()
        r = call("GET", "/v1/me/home", token=u["token"])
        self.assertEqual(r.status, 200, r)

    @needs_seed
    def test_artist_stats_rbac(self):
        u = new_user()
        r = call("GET", f"/v1/artists/{DEMO['artist_id']}/stats", token=u["token"])
        self.assertEqual(r.status, 403)

    def test_label_royalty_statements(self):
        lab = new_user(role="label", label_name="Royalty Label")
        lid = lab["user"]["label_id"]
        r = call("GET", f"/v1/labels/{lid}/royalty-statements?month=2026-11", token=lab["token"])
        self.assertEqual(r.status, 200, r)
        other = new_user(role="label", label_name="Other")
        self.assertEqual(call("GET", f"/v1/labels/{lid}/royalty-statements", token=other["token"]).status, 403)


if __name__ == "__main__":
    unittest.main(verbosity=2)
