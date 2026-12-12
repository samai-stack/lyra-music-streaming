// Буфер событий прослушивания (этап 5.2, п. 1): у каждого события свой event_id,
// события копятся локально и отправляются пачкой раз в 30 секунд; пачка повторяется,
// пока сервер не подтвердит приём (202). Без сети события не теряются: в браузере —
// localStorage, в приложении — SQLite.
import { API, refreshTokens } from "./api";
import { useAuth } from "./auth";
import { deviceId } from "./device";
import { desktop } from "./platform";

export interface PlayEventIn {
  event_id: string;
  type: "start" | "counted" | "skip" | "end";
  track_id: string;
  session_id: string;
  ts: string;
  played_ms?: number;
  /** start: от нажатия play до первого звука, мс (NFR: p95 < 1 с) */
  ttfa_ms?: number;
  /** skip/end: сколько трек стоял на буферизации, мс (NFR: < 0,5 % времени) */
  buffer_ms?: number;
  /** играла скачанная копия */
  offline?: boolean;
}

const KEY = "lyra.events";
const FLUSH_MS = 30_000;

function loadWeb(): PlayEventIn[] {
  try { return JSON.parse(localStorage.getItem(KEY) ?? "[]"); } catch { return []; }
}

export async function pushEvent(e: Omit<PlayEventIn, "event_id" | "ts">) {
  const ev: PlayEventIn = { ...e, event_id: crypto.randomUUID(), ts: new Date().toISOString() };
  if (desktop) {
    await desktop.events.push([ev]);
  } else {
    const all = loadWeb();
    all.push(ev);
    localStorage.setItem(KEY, JSON.stringify(all.slice(-5000)));
  }
}

export function pendingCount(): number {
  return desktop ? 0 : loadWeb().length;
}

async function hmacHex(key: string, body: string): Promise<string> {
  const k = await crypto.subtle.importKey("raw", new TextEncoder().encode(key), { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
  const sig = await crypto.subtle.sign("HMAC", k, new TextEncoder().encode(body));
  return Array.from(new Uint8Array(sig)).map((b) => b.toString(16).padStart(2, "0")).join("");
}

let flushing = false;

export async function flushEvents(): Promise<number> {
  if (flushing || !useAuth.getState().access) return 0;
  const deviceKey = localStorage.getItem("lyra.deviceKey");
  if (!deviceKey) return 0;
  flushing = true;
  try {
    let batch: PlayEventIn[];
    let ackIds: number[] = [];
    if (desktop) {
      const rows = await desktop.events.peek(500);
      batch = rows.map((r) => JSON.parse(r.body));
      ackIds = rows.map((r) => r.id);
    } else {
      batch = loadWeb().slice(0, 500);
    }
    if (batch.length === 0) return 0;
    const body = JSON.stringify({ device_id: deviceId(), events: batch });
    const send = async () =>
      fetch(`${API}/v1/playback/events`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${useAuth.getState().access}`,
          "X-Request-Signature": `hmac-sha256=${await hmacHex(deviceKey, body)}`,
        },
        body,
      });
    let res = await send();
    if (res.status === 401 && (await refreshTokens())) res = await send();
    if (res.status !== 202) return 0; // повторим в следующий раз: дубли сервер отсечёт по event_id
    if (desktop) {
      await desktop.events.ack(ackIds);
    } else {
      const sent = new Set(batch.map((e) => e.event_id));
      localStorage.setItem(KEY, JSON.stringify(loadWeb().filter((e) => !sent.has(e.event_id))));
    }
    return batch.length;
  } catch {
    return 0; // нет сети — события остаются в буфере
  } finally {
    flushing = false;
  }
}

let timer: number | undefined;
export function startEventLoop() {
  if (timer) return;
  timer = window.setInterval(flushEvents, FLUSH_MS);
  window.addEventListener("online", () => void flushEvents());
  window.addEventListener("beforeunload", () => void flushEvents());
}
