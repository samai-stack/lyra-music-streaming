import { useAuth } from "./auth";

export const API = (import.meta.env.VITE_API as string | undefined) ?? "http://localhost:8000";

/** Ошибка API в едином формате {"error":{code,message,request_id}} (этап 8.1). */
export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public requestId?: string, public retryAfter?: number) {
    super(message);
  }
}

let refreshing: Promise<boolean> | null = null;

/** Обновляет пару токенов через /v1/auth/token (один запрос на все параллельные 401). */
export function refreshTokens(): Promise<boolean> {
  if (refreshing) return refreshing;
  const { refresh, setSession, logout } = useAuth.getState();
  if (!refresh) return Promise.resolve(false);
  refreshing = fetch(`${API}/v1/auth/token`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ grant_type: "refresh_token", refresh_token: refresh }),
  })
    .then(async (r) => {
      if (!r.ok) {
        if (r.status === 401 || r.status === 403) logout();
        return false;
      }
      setSession(await r.json());
      return true;
    })
    .catch(() => false)
    .finally(() => { refreshing = null; });
  return refreshing;
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

export interface ApiOptions extends Omit<RequestInit, "body"> {
  body?: unknown;
  rawBody?: BodyInit;
  idempotencyKey?: string;
  /** Повторять ли при 503 и 429 (по умолчанию — для GET). */
  retry?: boolean;
}

/**
 * Запрос к API. Поведение клиента при ошибках — по таблице 16:
 * 401 TOKEN_EXPIRED → обновить токен и повторить; 429 → ждать Retry-After;
 * 503 → повтор с растущей задержкой (1, 2, 4 с).
 */
export async function api<T = unknown>(path: string, opts: ApiOptions = {}): Promise<T> {
  const method = opts.method ?? "GET";
  const retry = opts.retry ?? method === "GET";
  for (let attempt = 0; ; attempt++) {
    const headers = new Headers(opts.headers);
    const { access } = useAuth.getState();
    if (access) headers.set("Authorization", `Bearer ${access}`);
    if (opts.idempotencyKey) headers.set("Idempotency-Key", opts.idempotencyKey);
    let body: BodyInit | undefined = opts.rawBody;
    if (opts.body !== undefined) {
      headers.set("Content-Type", "application/json");
      body = JSON.stringify(opts.body);
    }
    let res: Response;
    try {
      res = await fetch(`${API}${path}`, { ...opts, method, headers, body });
    } catch {
      if (retry && attempt < 3) { await sleep(1000 * 2 ** attempt); continue; }
      throw new ApiError(0, "NETWORK", "Нет соединения с сервером");
    }
    if (res.status === 204) return undefined as T;
    const text = await res.text();
    const data = text ? safeJSON(text) : undefined;
    if (res.ok) return data as T;

    const err = (data as { error?: { code: string; message: string; request_id?: string } } | undefined)?.error;
    const code = err?.code ?? `HTTP_${res.status}`;
    if (res.status === 401 && code === "TOKEN_EXPIRED" && attempt === 0) {
      if (await refreshTokens()) continue;
    }
    const retryAfter = Number(res.headers.get("Retry-After") ?? "0");
    if (res.status === 429 && retry && attempt < 2) { await sleep(Math.max(1, retryAfter) * 1000); continue; }
    if (res.status === 503 && retry && attempt < 3) { await sleep(1000 * 2 ** attempt); continue; }
    throw new ApiError(res.status, code, err?.message ?? res.statusText, err?.request_id, retryAfter);
  }
}

function safeJSON(t: string): unknown {
  try { return JSON.parse(t); } catch { return { error: { code: "BAD_RESPONSE", message: t.slice(0, 200) } }; }
}

export const newKey = () => crypto.randomUUID();
