// Десктоп-оболочка Lyra (Electron).
// - офлайн-треки (С4): файлы на диске зашифрованы AES-256-GCM ключом из лицензии,
//   сам ключ хранится в SQLite, дополнительно защищённый safeStorage ОС;
// - буфер событий прослушивания в SQLite: без сети события не теряются.
const { app, BrowserWindow, ipcMain, safeStorage, session, shell } = require("electron");
const path = require("node:path");
const fs = require("node:fs");
const crypto = require("node:crypto");
const { DatabaseSync } = require("node:sqlite");

const DEV_URL = process.env.LYRA_DEV_URL;
const API = process.env.LYRA_API ?? "http://localhost:8000";
const CDN = process.env.LYRA_CDN ?? "http://localhost:8088";
const S3 = process.env.LYRA_S3 ?? "http://localhost:9000";

let db;
let offlineDir;

function openDb() {
  const dir = app.getPath("userData");
  offlineDir = path.join(dir, "offline");
  fs.mkdirSync(offlineDir, { recursive: true });
  db = new DatabaseSync(path.join(dir, "lyra.db"));
  db.exec(`
    PRAGMA journal_mode = WAL;
    CREATE TABLE IF NOT EXISTS offline_tracks (
      track_id      TEXT PRIMARY KEY,
      title         TEXT NOT NULL,
      artists       TEXT NOT NULL,
      cover         TEXT NOT NULL DEFAULT '',
      duration_ms   INTEGER NOT NULL DEFAULT 0,
      key_blob      BLOB NOT NULL,      -- ключ лицензии, зашифрованный safeStorage
      expires_at    TEXT NOT NULL,
      downloaded_at TEXT NOT NULL,
      revoked       INTEGER NOT NULL DEFAULT 0
    );
    CREATE TABLE IF NOT EXISTS event_buffer (
      id         INTEGER PRIMARY KEY AUTOINCREMENT,
      event_id   TEXT UNIQUE NOT NULL,  -- повторная запись того же события игнорируется
      body       TEXT NOT NULL,
      created_at TEXT NOT NULL DEFAULT (datetime('now'))
    );
  `);
}

const sealKey = (k) => (safeStorage.isEncryptionAvailable() ? safeStorage.encryptString(k) : Buffer.from(k, "utf8"));
const openKey = (b) => (safeStorage.isEncryptionAvailable() ? safeStorage.decryptString(Buffer.from(b)) : Buffer.from(b).toString("utf8"));

/** Ключ из лицензии (base64) → 32 байта для AES-256. */
function aesKey(licenseKey) {
  const raw = Buffer.from(licenseKey, "base64");
  return raw.length === 32 ? raw : crypto.createHash("sha256").update(raw).digest();
}

const fileOf = (trackId) => path.join(offlineDir, `${trackId.replace(/[^\w-]/g, "")}.lyra`);

function registerIpc() {
  ipcMain.handle("offline:download", async (_e, { trackId, url, key, expiresAt, meta }) => {
    if (!/^https?:\/\//.test(url) || !url.startsWith(CDN)) throw new Error("Недопустимый адрес загрузки");
    const res = await fetch(url);
    if (!res.ok) throw new Error(`CDN ответил ${res.status}`);
    const plain = Buffer.from(await res.arrayBuffer());
    // формат файла: iv (12 байт) | tag (16 байт) | шифротекст
    const iv = crypto.randomBytes(12);
    const c = crypto.createCipheriv("aes-256-gcm", aesKey(key), iv);
    const enc = Buffer.concat([c.update(plain), c.final()]);
    fs.writeFileSync(fileOf(trackId), Buffer.concat([iv, c.getAuthTag(), enc]));
    db.prepare(`INSERT INTO offline_tracks (track_id, title, artists, cover, duration_ms, key_blob, expires_at, downloaded_at, revoked)
      VALUES (?,?,?,?,?,?,?,?,0)
      ON CONFLICT(track_id) DO UPDATE SET title=excluded.title, artists=excluded.artists, cover=excluded.cover,
        duration_ms=excluded.duration_ms, key_blob=excluded.key_blob, expires_at=excluded.expires_at, downloaded_at=excluded.downloaded_at, revoked=0`)
      .run(trackId, meta.title, meta.artists, meta.cover ?? "", meta.durationMs ?? 0, sealKey(key), expiresAt, new Date().toISOString());
  });

  ipcMain.handle("offline:list", () =>
    db.prepare("SELECT track_id, title, artists, cover, duration_ms, expires_at, downloaded_at FROM offline_tracks WHERE revoked = 0 ORDER BY downloaded_at DESC")
      .all()
      .map((r) => ({ trackId: r.track_id, title: r.title, artists: r.artists, cover: r.cover, durationMs: r.duration_ms, expiresAt: r.expires_at, downloadedAt: r.downloaded_at })));

  ipcMain.handle("offline:read", (_e, trackId) => {
    const row = db.prepare("SELECT key_blob, expires_at, revoked FROM offline_tracks WHERE track_id = ?").get(trackId);
    if (!row || row.revoked) throw new Error("Трек не скачан");
    if (new Date(row.expires_at) < new Date()) throw new Error("Срок офлайн-лицензии истёк: подключитесь к сети");
    const buf = fs.readFileSync(fileOf(trackId));
    const d = crypto.createDecipheriv("aes-256-gcm", aesKey(openKey(row.key_blob)), buf.subarray(0, 12));
    d.setAuthTag(buf.subarray(12, 28));
    return new Uint8Array(Buffer.concat([d.update(buf.subarray(28)), d.final()]));
  });

  ipcMain.handle("offline:remove", (_e, trackId) => {
    db.prepare("DELETE FROM offline_tracks WHERE track_id = ?").run(trackId);
    fs.rmSync(fileOf(trackId), { force: true });
  });

  ipcMain.handle("offline:revoke", (_e, trackId) => {
    db.prepare("UPDATE offline_tracks SET revoked = 1 WHERE track_id = ?").run(trackId);
    fs.rmSync(fileOf(trackId), { force: true });
  });

  ipcMain.handle("events:push", (_e, events) => {
    const ins = db.prepare("INSERT OR IGNORE INTO event_buffer (event_id, body) VALUES (?, ?)");
    for (const ev of events) ins.run(String(ev.event_id), JSON.stringify(ev));
  });
  ipcMain.handle("events:peek", (_e, limit) =>
    db.prepare("SELECT id, body FROM event_buffer ORDER BY id LIMIT ?").all(Math.min(Number(limit) || 500, 1000)));
  ipcMain.handle("events:ack", (_e, ids) => {
    const del = db.prepare("DELETE FROM event_buffer WHERE id = ?");
    for (const id of ids) del.run(Number(id));
  });
}

function createWindow() {
  const win = new BrowserWindow({
    width: 1360,
    height: 860,
    minWidth: 960,
    minHeight: 600,
    backgroundColor: "#000000",
    title: "Lyra",
    autoHideMenuBar: true,
    webPreferences: {
      preload: path.join(__dirname, "preload.cjs"),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  });
  // внешние ссылки (лицензии в «Авторах») открываем в браузере
  win.webContents.setWindowOpenHandler(({ url }) => {
    if (/^https?:\/\//.test(url)) void shell.openExternal(url);
    return { action: "deny" };
  });
  if (DEV_URL) void win.loadURL(DEV_URL);
  else void win.loadFile(path.join(__dirname, "..", "dist", "index.html"));
}

app.whenReady().then(() => {
  openDb();
  registerIpc();
  // CSP для собранного приложения: только свой код, API, CDN и хранилище
  if (!DEV_URL) {
    session.defaultSession.webRequest.onHeadersReceived((details, cb) => {
      cb({
        responseHeaders: {
          ...details.responseHeaders,
          "Content-Security-Policy": [
            `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: ${CDN} ${S3}; ` +
              `media-src 'self' blob: ${CDN}; connect-src 'self' ${API} ${CDN} ${S3}; worker-src 'self' blob:`,
          ],
        },
      });
    });
  }
  createWindow();
  app.on("activate", () => { if (BrowserWindow.getAllWindows().length === 0) createWindow(); });
});

app.on("window-all-closed", () => {
  db?.close();
  if (process.platform !== "darwin") app.quit();
});
