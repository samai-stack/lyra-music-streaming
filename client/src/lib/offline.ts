// Офлайн-режим (С4): лицензия выдаётся только Premium-подписчикам, файл
// скачивается по подписанной ссылке и хранится на диске зашифрованным (AES-256-GCM).
// При запуске приложение сверяет лицензии с сервером: если трек сняли с публикации
// или подписка закончилась, копия удаляется.
import { api, ApiError } from "./api";
import { deviceId } from "./device";
import { desktop } from "./platform";
import { toast } from "./toast";
import type { PlayableTrack } from "./types";

interface License { license_id: string; track_id: string; key: string; download_url: string; expires_at: string }

export async function downloadOffline(t: PlayableTrack) {
  if (!desktop) { toast("Скачивание доступно в приложении Lyra для компьютера"); return; }
  try {
    const lic = await api<License>("/v1/offline/licenses", { method: "POST", body: { track_id: t.id, device_id: deviceId() } });
    toast(`Скачиваю «${t.title}»…`);
    await desktop.offline.download({
      trackId: t.id, url: lic.download_url, key: lic.key, expiresAt: lic.expires_at,
      meta: { title: t.title, artists: t.artists.map((a) => a.name).join(", "), cover: t.cover, durationMs: t.durationMs },
    });
    toast(`«${t.title}» доступен офлайн`, "success");
  } catch (e) {
    if (e instanceof ApiError && e.code === "SUBSCRIPTION_REQUIRED") toast("Скачивание доступно с подпиской Premium", "error");
    else toast(e instanceof Error ? e.message : "Не удалось скачать трек", "error");
  }
}

/** Проверка лицензий при запуске (POST /v1/offline/licenses/check). */
export async function checkOfflineLicenses() {
  if (!desktop || !navigator.onLine) return;
  const items = await desktop.offline.list().catch(() => []);
  if (items.length === 0) return;
  try {
    const res = await api<{ tracks: Record<string, string> }>("/v1/offline/licenses/check", {
      method: "POST", body: { track_ids: items.map((i) => i.trackId) }, retry: false,
    });
    let removed = 0;
    for (const [id, status] of Object.entries(res.tracks)) {
      if (status !== "OK" && status !== "UNKNOWN") { await desktop.offline.remove(id); removed++; }
    }
    if (removed) toast(`Удалено офлайн-копий: ${removed} (трек снят или закончилась подписка)`);
  } catch { /* нет сети — проверим позже */ }
}
