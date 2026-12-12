// Тексты песен: GET /v1/tracks/{id}/lyrics. Синхронизированный текст (LRC)
// приходит с метками времени, по ним подсвечиваем текущую строку.
import { useQuery } from "@tanstack/react-query";
import { api, ApiError } from "./api";

export interface LyricLine { t_ms: number; text: string }
export interface Lyrics { track_id: string; synced: boolean; lines: LyricLine[] }

export function useLyrics(trackId?: string) {
  return useQuery({
    queryKey: ["lyrics", trackId],
    queryFn: async () => {
      try {
        return await api<Lyrics>(`/v1/tracks/${trackId}/lyrics`, { retry: false });
      } catch (e) {
        if (e instanceof ApiError && e.status === 404) return null; // текста нет — это не ошибка
        throw e;
      }
    },
    enabled: !!trackId,
    staleTime: 10 * 60_000,
  });
}

/** Индекс строки, которая звучит сейчас (последняя с t_ms ≤ позиции); -1 до первой. */
export function currentLine(l: Lyrics | null | undefined, positionMs: number): number {
  if (!l?.synced) return -1;
  let i = -1;
  for (let k = 0; k < l.lines.length; k++) {
    if (l.lines[k].t_ms <= positionMs + 250) i = k;
    else break;
  }
  return i;
}
