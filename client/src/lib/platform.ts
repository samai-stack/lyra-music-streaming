// Мост к десктоп-оболочке Electron (preload.cjs). В браузере его нет:
// офлайн-скачивание (С4) работает только в приложении.

export interface OfflineTrackMeta {
  trackId: string;
  title: string;
  artists: string;
  cover: string;
  durationMs: number;
  expiresAt: string;
  downloadedAt: string;
}

export interface LyraDesktop {
  isDesktop: true;
  offline: {
    download(args: { trackId: string; url: string; key: string; expiresAt: string; meta: Omit<OfflineTrackMeta, "trackId" | "expiresAt" | "downloadedAt"> }): Promise<void>;
    list(): Promise<OfflineTrackMeta[]>;
    remove(trackId: string): Promise<void>;
    /** Расшифровывает файл и возвращает байты для воспроизведения. */
    read(trackId: string): Promise<Uint8Array>;
    markRevoked(trackId: string): Promise<void>;
  };
  events: {
    push(events: unknown[]): Promise<void>;
    peek(limit: number): Promise<{ id: number; body: string }[]>;
    ack(ids: number[]): Promise<void>;
  };
}

declare global {
  interface Window { lyra?: LyraDesktop }
}

export const desktop: LyraDesktop | undefined = typeof window !== "undefined" ? window.lyra : undefined;
export const isDesktop = !!desktop;
