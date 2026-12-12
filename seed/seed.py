"""Seed: заполняет Lyra демо-данными через публичный API (как это сделали бы люди).

Запуск из корня проекта, когда стек поднят (docker compose up -d):
    python seed/seed.py

Нужен только Python 3.10+ без сторонних пакетов. Скрипт идемпотентен: повторный запуск
не создаёт дублей (релиз создаётся с Idempotency-Key, аккаунты переиспользуются).

Что создаётся:
  * лейбл «Lyra Demo Records» и релиз «Первые шаги» из 3 треков (аудио — сгенерированные
    тоны WAV, обложка — сгенерированный PNG), релиз проходит весь путь:
    черновик → загрузка в S3 → перекодирование в HLS → модерация → публикация;
  * слушатель demo-listener@lyra.local с плейлистом, лайками и подпиской на исполнителя;
  * слушатель demo-premium@lyra.local с оформленной подпиской «Премиум».
Учётные данные демо-аккаунтов — в seed/demo_accounts.json.
"""
import datetime
import json
import math
import os
import struct
import sys
import time
import urllib.error
import urllib.request
import wave
import zlib
from io import BytesIO

API = os.environ.get("LYRA_API", "http://localhost:8000")
HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
ACCOUNTS = json.load(open(os.path.join(HERE, "demo_accounts.json"), encoding="utf-8"))


def env():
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


ENV = env()
RELEASE_TITLE = "Первые шаги"
ARTIST = "Lyra Demo Band"
TRACKS = [("Утро в Алматы", 220.0), ("Ночной поезд", 261.6), ("Степной ветер", 329.6)]

# Тексты демо-треков (написаны для проекта) в формате LRC: метка [мм:сс.xx] перед строкой,
# по ней плеер подсвечивает строку, которая звучит сейчас. Треки длятся 40 секунд.
LYRICS = {
    "Утро в Алматы": """[00:02.00] Горы проснулись раньше меня
[00:07.00] Солнце скользит по снегам Алатау
[00:12.00] Город зевает, кофе звенят
[00:17.00] Первый трамвай уходит к вокзалу
[00:22.00] Утро в Алматы, тихо и ясно
[00:27.00] Яблоком пахнет проспект Абая
[00:32.00] День начинается, всё не напрасно
[00:36.00] Я этот город опять выбираю""",
    "Ночной поезд": """[00:02.00] Стук колёс, и в окне темнота
[00:07.00] Где-то огни полустанков мелькают
[00:12.00] Чай в подстаканнике, ночь неспроста
[00:17.00] Мысли мои далеко улетают
[00:22.00] Ночной поезд, вези меня дальше
[00:27.00] Мимо уснувших степных городов
[00:32.00] Утром проснусь, и всё будет как раньше
[00:36.00] Только без лишних тяжёлых слов""",
    "Степной ветер": """[00:02.00] Ветер в степи, ни конца ни края
[00:07.00] Травы ложатся волной до небес
[00:12.00] Песню свою он по свету гоняет
[00:17.00] Слышишь, как дышит простор без чудес
[00:22.00] Степной ветер, лети на свободу
[00:27.00] Нам по пути до вечерней зари
[00:32.00] Я тебе отдал свою непогоду
[00:36.00] Ты мне о дальних дорогах шепни""",
}


def req(method, path, body=None, token=None, headers=None, raw=None, url=None):
    h = dict(headers or {})
    data = raw
    if body is not None:
        data = json.dumps(body).encode()
        h["Content-Type"] = "application/json"
    if token:
        h["Authorization"] = "Bearer " + token
    r = urllib.request.Request(url or API + path, data=data, method=method, headers=h)
    try:
        with urllib.request.urlopen(r, timeout=60) as resp:
            t = resp.read()
            ok_json = t and "json" in resp.headers.get("Content-Type", "")
            return resp.status, (json.loads(t) if ok_json else t)
    except urllib.error.HTTPError as e:
        t = e.read()
        try:
            return e.code, json.loads(t)
        except Exception:
            return e.code, t


def must(res, what, okc=(200, 201, 202, 204)):
    st, body = res
    if st not in okc:
        sys.exit(f"Ошибка: {what}: {st} {body}")
    print("  OK", what)
    return body


def account(key):
    """Входит под демо-аккаунтом или регистрирует его."""
    a = ACCOUNTS[key]
    st, r = req("POST", "/v1/auth/token", {"grant_type": "password", "login": a["email"], "password": a["password"]})
    if st == 200:
        print("  OK вход", a["email"])
        return r
    reg = {k: v for k, v in a.items() if k != "password"}
    return must(req("POST", "/v1/auth/register", {**reg, "password": a["password"]}), "регистрация " + a["email"])


def tone_wav(freq, seconds=40, rate=22050):
    """Синусоида с затуханием — достаточно, чтобы ffmpeg сделал HLS и было что слушать."""
    buf = BytesIO()
    with wave.open(buf, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(rate)
        frames = bytearray()
        for i in range(int(seconds * rate)):
            t = i / rate
            env_ = 0.5 + 0.5 * math.sin(2 * math.pi * 0.25 * t)
            v = 0.35 * env_ * (math.sin(2 * math.pi * freq * t) + 0.3 * math.sin(2 * math.pi * freq * 1.5 * t))
            frames += struct.pack("<h", int(max(-1, min(1, v)) * 32767))
        w.writeframes(bytes(frames))
    return buf.getvalue()


def cover_png(size=256):
    """Градиентная обложка PNG без сторонних библиотек."""
    rows = b""
    for y in range(size):
        row = b"\x00"
        for x in range(size):
            row += bytes((30 + x * 200 // size, 40 + y * 120 // size, 160))
        rows += row

    def chunk(tag, data):
        c = struct.pack(">I", len(data)) + tag + data
        return c + struct.pack(">I", zlib.crc32(tag + data) & 0xFFFFFFFF)

    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(rows, 9)) + chunk(b"IEND", b""))


def wait_api():
    for _ in range(90):
        try:
            st, _ = req("GET", "/v1/plans")
            if st == 200:
                return
        except Exception:
            pass
        time.sleep(2)
    sys.exit("API не отвечает на " + API + " — стек поднят? (docker compose up -d)")


def main():
    print("Lyra seed →", API)
    wait_api()

    print("1. Лейбл и релиз")
    label = account("label")
    lt = label["access_token"]
    rel = must(req("POST", "/v1/releases", {
        "title": RELEASE_TITLE, "type": "ep", "release_date": datetime.date.today().isoformat(),
        "genre": "Электроника", "artist_name": ARTIST, "tracks": [{"title": t} for t, _ in TRACKS],
    }, lt, {"Idempotency-Key": "seed-demo-release-v1"}), "черновик релиза")
    rid = rel["id"]

    if rel["status"] in ("draft", "rejected"):
        for (title, freq), tr in zip(TRACKS, rel["tracks"]):
            if tr["media_status"] == "ready":
                continue
            u = must(req("POST", f"/v1/releases/{rid}/files",
                         {"kind": "audio", "track_id": tr["track_id"], "filename": "track.wav"}, lt), f"ссылка на загрузку «{title}»")
            must(req("PUT", "", raw=tone_wav(freq), url=u["upload_url"], headers={"Content-Type": "audio/wav"}),
                 f"загрузка «{title}» в S3", (200,))
        u = must(req("POST", f"/v1/releases/{rid}/files", {"kind": "cover", "filename": "cover.png"}, lt), "ссылка на обложку")
        must(req("PUT", "", raw=cover_png(), url=u["upload_url"], headers={"Content-Type": "image/png"}), "загрузка обложки", (200,))

        print("   ждём перекодирование…")
        states = []
        for _ in range(120):
            time.sleep(3)
            _, rel = req("GET", f"/v1/releases/{rid}", token=lt)
            states = [t["media_status"] for t in rel["tracks"]]
            if all(s in ("ready", "failed") for s in states) and rel.get("cover_url"):
                break
        print("   статусы треков:", states)
        if "failed" in states or not all(s == "ready" for s in states):
            sys.exit("Перекодирование не удалось: " + str([t.get("media_error") for t in rel["tracks"]]))
        must(req("POST", f"/v1/releases/{rid}/submit", token=lt), "отправка на модерацию")

    print("2. Модерация")
    adm = must(req("POST", "/v1/auth/token", {"grant_type": "password", "login": ENV["ADMIN_EMAIL"],
                                              "password": ENV["ADMIN_PASSWORD"]}), "вход администратора")
    at = adm["access_token"]
    album_id = None
    for _ in range(40):
        for status in ("pending", "published", "approved"):
            _, q = req("GET", f"/v1/admin/moderation/releases?status={status}&limit=100", token=at)
            hit = next((a for a in (q or {}).get("items", []) if a["title"] == RELEASE_TITLE), None)
            if hit:
                if status == "pending":
                    must(req("POST", f"/v1/admin/releases/{hit['id']}/decision", {"decision": "approve"}, at), "одобрение релиза")
                album_id = hit["id"]
                break
        if album_id:
            break
        time.sleep(2)
    if not album_id:
        sys.exit("Релиз не появился в очереди модерации")

    album = None
    for _ in range(60):
        st, a = req("GET", f"/v1/albums/{album_id}")
        if st == 200 and a.get("tracks"):
            album = a
            break
        time.sleep(2)
    if not album:
        sys.exit("Релиз не опубликовался")
    print("  OK опубликован альбом", album["id"])
    track_ids = [t["id"] for t in album["tracks"]]
    artist_id = album.get("artist_id") or (album.get("artist") or {}).get("id")

    # тексты песен добавляет лейбл (PUT перезаписывает, повторный запуск безопасен)
    for t in album["tracks"]:
        if t["title"] in LYRICS:
            must(req("PUT", f"/v1/tracks/{t['id']}/lyrics", {"text": LYRICS[t["title"]]}, lt), f"текст «{t['title']}»")

    print("3. Слушатели")
    lis = account("listener")
    ut = lis["access_token"]
    _, mine = req("GET", "/v1/me/playlists", token=ut)
    if not any(p["title"] == "Демо-плейлист" for p in (mine or {}).get("items", [])):
        p = must(req("POST", "/v1/playlists", {"title": "Демо-плейлист", "description": "Создан seed-скриптом", "is_public": True}, ut), "плейлист")
        must(req("PATCH", f"/v1/playlists/{p['id']}/tracks", {"ops": [{"op": "add", "track_id": t} for t in track_ids]}, ut), "треки в плейлисте")
    must(req("PUT", f"/v1/me/likes/{track_ids[0]}", token=ut), "лайк")
    if artist_id:
        must(req("PUT", f"/v1/me/follows/{artist_id}", token=ut), "подписка на исполнителя")

    prem = account("premium")
    pt = prem["access_token"]
    st, sub = req("GET", "/v1/me/subscription", token=pt)
    if (sub or {}).get("plan") != "premium":
        must(req("POST", "/v1/subscriptions", {"plan_id": "premium", "payment_method": "mock_ok"}, pt,
                 {"Idempotency-Key": "seed-premium-v1"}), "подписка Премиум (через payment-mock)")

    out = {"album_id": album["id"], "artist_id": artist_id, "track_ids": track_ids,
           # запросы для теста поиска: «Ночной» в английской раскладке и транслитом
           "search": {"layout": "Yjxyjq", "layout_variant": "ночной", "translit": "nochnoy"}}
    json.dump(out, open(os.path.join(HERE, "demo_ids.json"), "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print("Готово:", out)


if __name__ == "__main__":
    main()
