// Плеер (С3): сессия воспроизведения → подписанная HLS-ссылка на CDN → hls.js.
// Начальное качество выбирает сервер (в мобильной сети ниже), дальше hls.js сам
// переключает качество под скорость сети. События прослушивания уходят в буфер.
// Облегчённая сборка hls.js: без субтитров, альтернативных дорожек и EME — нашему
// аудио-HLS они не нужны, а размер библиотеки почти вдвое меньше.
import Hls from "hls.js/light";
import { create } from "zustand";
import { api, ApiError } from "./api";
import { useAuth } from "./auth";
import { deviceId, deviceName, networkType } from "./device";
import { flushEvents, pushEvent } from "./eventBuffer";
import { desktop } from "./platform";
import { useHistory } from "./history";
import { qualityKbps, useSettings } from "./settings";
import { toast } from "./toast";
import type { PlayableTrack } from "./types";

const COUNTED_MS = 30_000; // прослушивание засчитывается после 30 секунд
const AD_EVERY = 3; // бесплатный тариф: реклама каждые 3 трека
const AD_SECONDS = 5;

interface Session {
  session_id: string;
  manifest_url: string;
  qualities: number[];
  start_quality: number;
  start_position_ms: number;
  duration_ms: number;
  device_key: string;
  ads: boolean;
}

export interface RemoteState {
  track_id: string;
  position_ms: number;
  is_playing: boolean;
  device_id: string;
  device_name: string;
  context?: string;
  updated_at: string;
}

interface PlayerState {
  queue: PlayableTrack[];
  index: number;
  context: string;
  playing: boolean;
  loading: boolean;
  position: number; // мс
  duration: number; // мс
  volume: number;
  shuffle: boolean;
  repeat: "off" | "all" | "one";
  quality?: number;
  qualities: number[];
  offline: boolean;
  ad: { left: number } | null;
  resume: RemoteState | null;

  playList(tracks: PlayableTrack[], start: number, context?: string, positionMs?: number): Promise<void>;
  toggle(): void;
  next(auto?: boolean): void;
  prev(): void;
  seek(ms: number): void;
  setVolume(v: number): void;
  setShuffle(v: boolean): void;
  cycleRepeat(): void;
  addToQueue(t: PlayableTrack): void;
  moveInQueue(from: number, to: number): void;
  dismissResume(): void;
}

const audio = typeof Audio !== "undefined" ? new Audio() : (undefined as unknown as HTMLAudioElement);
let hls: Hls | null = null;
let blobURL: string | null = null;
let session: Session | null = null;
let playedMs = 0;
let counted = false;
let lastTick = 0;
let tracksSinceAd = 0;
let loadSeq = 0;

// Показатели качества воспроизведения (этап 7.3): время до первого звука и паузы
// на буферизацию. Уходят на сервер вместе с событиями прослушивания.
let clickAt = 0; // момент нажатия play (performance.now)
let adMs = 0; // реклама не считается задержкой первого звука
let firstSound = false;
let bufferMs = 0;
let stallAt = 0;

function stallTotal(): number {
  return Math.round(bufferMs + (stallAt ? performance.now() - stallAt : 0));
}

function current(): PlayableTrack | undefined {
  const s = usePlayer.getState();
  return s.queue[s.index];
}

function resetSource() {
  hls?.destroy();
  hls = null;
  if (blobURL) URL.revokeObjectURL(blobURL);
  blobURL = null;
  audio.removeAttribute("src");
  audio.load();
}

/** Отправляет событие о завершении текущего трека (skip или end). */
function closeTrack(kind: "skip" | "end") {
  const t = current();
  if (!t || !session || playedMs === 0) return;
  void pushEvent({
    type: kind, track_id: t.id, session_id: session.session_id, played_ms: Math.round(playedMs),
    buffer_ms: stallTotal(), offline: usePlayer.getState().offline || undefined,
  });
}

async function runAd(): Promise<void> {
  const set = usePlayer.setState;
  for (let left = AD_SECONDS; left > 0; left--) {
    set({ ad: { left } });
    await new Promise((r) => setTimeout(r, 1000));
  }
  set({ ad: null });
}

async function load(index: number, positionMs?: number, autoplay = true): Promise<void> {
  const st = usePlayer.getState();
  const track = st.queue[index];
  if (!track) return;
  if (track.explicit && !useSettings.getState().allowExplicit) {
    // настройка «Разрешить откровенный контент» выключена — пропускаем трек
    toast(`«${track.title}» пропущен: откровенный контент отключён в настройках`, "info");
    const q = usePlayer.getState().queue;
    const n = q.findIndex((t, k) => k > index && !t.explicit);
    if (n >= 0) void load(n, undefined, autoplay);
    else usePlayer.setState({ playing: false });
    return;
  }
  const my = ++loadSeq;
  clickAt = performance.now();
  adMs = 0;
  firstSound = false;
  bufferMs = 0;
  stallAt = 0;
  usePlayer.setState({ index, loading: true, position: positionMs ?? 0, duration: track.durationMs, offline: false });
  useHistory.getState().push(track);
  resetSource();
  playedMs = 0;
  counted = false;

  // Офлайн-копия (только приложение): играем расшифрованный файл без сети.
  if (desktop) {
    const saved = (await desktop.offline.list().catch(() => [])).find((m) => m.trackId === track.id);
    if (saved && new Date(saved.expiresAt) > new Date()) {
      try {
        const bytes = await desktop.offline.read(track.id);
        if (my !== loadSeq) return;
        blobURL = URL.createObjectURL(new Blob([bytes as BlobPart], { type: "audio/mp4" }));
        audio.src = blobURL;
        session = { session_id: `offline_${crypto.randomUUID()}`, manifest_url: "", qualities: [160], start_quality: 160, start_position_ms: 0, duration_ms: track.durationMs, device_key: "", ads: false };
        usePlayer.setState({ offline: true, quality: 160, qualities: [160] });
        if (positionMs) audio.currentTime = positionMs / 1000;
        await startPlayback(track, autoplay);
        return;
      } catch { /* копия повреждена — пробуем по сети */ }
    }
  }

  let s: Session;
  try {
    s = await api<Session>("/v1/playback/sessions", {
      method: "POST",
      body: { track_id: track.id, device_id: deviceId(), network: networkType(), context: st.context },
    });
  } catch (e) {
    if (my !== loadSeq) return;
    usePlayer.setState({ loading: false, playing: false });
    if (e instanceof ApiError) {
      // Таблица 16: трек недоступен в стране — сообщение и переход к следующему.
      if (e.code === "NOT_AVAILABLE_IN_REGION") toast(`«${track.title}» недоступен в вашей стране`, "error");
      else if (e.code === "MEDIA_NOT_READY") toast(`«${track.title}»: аудио ещё готовится`, "error");
      else toast(e.message, "error");
      if (e.status === 403 || e.status === 404 || e.status === 409) {
        if (index < usePlayer.getState().queue.length - 1) setTimeout(() => void load(index + 1), 600);
      }
    } else toast("Не удалось начать воспроизведение", "error");
    return;
  }
  if (my !== loadSeq) return;
  session = s;
  localStorage.setItem("lyra.deviceKey", s.device_key);
  usePlayer.setState({ qualities: s.qualities, quality: s.start_quality, duration: s.duration_ms || track.durationMs });

  if (s.ads) {
    tracksSinceAd++;
    if (tracksSinceAd > AD_EVERY) {
      tracksSinceAd = 1;
      const adStart = performance.now();
      await runAd();
      adMs = performance.now() - adStart;
      if (my !== loadSeq) return;
    }
  }

  const start = (positionMs ?? s.start_position_ms ?? 0) / 1000;
  if (Hls.isSupported()) {
    hls = new Hls({ startPosition: start, maxBufferLength: 30 });
    hls.on(Hls.Events.MANIFEST_PARSED, (_e, data) => {
      const target = s.start_quality * 1000;
      let best = 0;
      data.levels.forEach((l, i) => {
        if (Math.abs(l.bitrate - target) < Math.abs(data.levels[best].bitrate - target)) best = i;
      });
      if (hls) hls.startLevel = best;
      applyQuality();
    });
    hls.on(Hls.Events.LEVEL_SWITCHED, (_e, data) => {
      const lvl = hls?.levels[data.level];
      if (lvl) usePlayer.setState({ quality: Math.round(lvl.bitrate / 1000) });
    });
    hls.on(Hls.Events.ERROR, (_e, data) => {
      if (!data.fatal) return;
      if (data.type === Hls.ErrorTypes.NETWORK_ERROR) hls?.startLoad();
      else if (data.type === Hls.ErrorTypes.MEDIA_ERROR) hls?.recoverMediaError();
      else { toast("Ошибка воспроизведения", "error"); usePlayer.setState({ playing: false, loading: false }); }
    });
    hls.loadSource(s.manifest_url);
    hls.attachMedia(audio);
  } else {
    audio.src = s.manifest_url; // Safari: встроенный HLS
    audio.currentTime = start;
  }
  await startPlayback(track, autoplay);
}

/**
 * Качество из настроек: «Автоматически» — адаптивный выбор, иначе фиксируем ближайший
 * уровень, не выше выбранного. Бесплатный тариф сервер и так ограничивает 160 кбит/с.
 */
export function applyQuality() {
  if (!hls || hls.levels.length === 0) return;
  const q = useSettings.getState().streamQuality;
  if (q === "auto") { hls.autoLevelCapping = -1; hls.currentLevel = -1; return; }
  const cap = qualityKbps[q] * 1000 * 1.15; // запас на служебные данные контейнера
  let idx = 0;
  hls.levels.forEach((l, i) => { if (l.bitrate <= cap && l.bitrate >= hls!.levels[idx].bitrate) idx = i; });
  hls.autoLevelCapping = idx;
  hls.currentLevel = idx;
}
useSettings.subscribe((st, prev) => { if (st.streamQuality !== prev.streamQuality) applyQuality(); });

/** Автовоспроизведение: очередь кончилась — добавляем похожие на последний трек. */
async function autoplayMore(): Promise<boolean> {
  const st = usePlayer.getState();
  const last = st.queue[st.index];
  if (!last || !useSettings.getState().autoplay) return false;
  try {
    const { api } = await import("./api");
    const { fromCard } = await import("./types");
    const r = await api<{ items: import("./types").TrackCard[] }>(`/v1/tracks/${last.id}/similar`, { retry: false });
    const have = new Set(st.queue.map((t) => t.id));
    const more = r.items.map(fromCard).filter((t) => !have.has(t.id) && t.available !== false);
    if (more.length === 0) return false;
    usePlayer.setState({ queue: [...usePlayer.getState().queue, ...more] });
    toast("Автовоспроизведение: включаем похожие треки", "info");
    void load(st.index + 1);
    return true;
  } catch { return false; }
}

async function startPlayback(track: PlayableTrack, autoplay: boolean) {
  lastTick = audio.currentTime;
  const s = session;
  const offline = usePlayer.getState().offline || undefined;
  if (!autoplay) {
    if (s) void pushEvent({ type: "start", track_id: track.id, session_id: s.session_id, offline });
    usePlayer.setState({ loading: false, playing: false });
    return;
  }
  const my = loadSeq;
  try {
    await audio.play(); // промис выполняется, когда звук пошёл
    firstSound = true;
    const ttfa = Math.round(performance.now() - clickAt - adMs);
    if (s && my === loadSeq) void pushEvent({ type: "start", track_id: track.id, session_id: s.session_id, ttfa_ms: ttfa, offline });
    usePlayer.setState({ playing: true, loading: false });
  } catch {
    // автозапуск запрещён браузером — первого звука не было, время не меряем
    if (s && my === loadSeq) void pushEvent({ type: "start", track_id: track.id, session_id: s.session_id, offline });
    usePlayer.setState({ playing: false, loading: false });
  }
  void syncRemote();
}

function pickNext(auto: boolean): number | null {
  const { queue, index, shuffle, repeat } = usePlayer.getState();
  if (queue.length === 0) return null;
  if (auto && repeat === "one") return index;
  if (shuffle && queue.length > 1) {
    let n = index;
    while (n === index) n = Math.floor(Math.random() * queue.length);
    return n;
  }
  if (index + 1 < queue.length) return index + 1;
  return repeat === "all" ? 0 : null;
}

export const usePlayer = create<PlayerState>((set, get) => ({
  queue: [],
  index: 0,
  context: "",
  playing: false,
  loading: false,
  position: 0,
  duration: 0,
  volume: Number(localStorage.getItem("lyra.volume") ?? "0.8"),
  shuffle: false,
  repeat: "off",
  qualities: [],
  offline: false,
  ad: null,
  resume: null,

  async playList(tracks, start, context = "", positionMs) {
    if (!useAuth.getState().access) { toast("Войдите, чтобы слушать музыку"); return; }
    if (get().queue.length) closeTrack("skip");
    set({ queue: tracks, context, resume: null });
    await load(start, positionMs);
  },
  toggle() {
    if (get().ad) return;
    if (!current()) return;
    if (audio.paused) {
      if (!audio.src && !hls) { void load(get().index, get().position); return; }
      void audio.play().then(() => set({ playing: true }));
    } else {
      audio.pause();
      set({ playing: false });
    }
    void syncRemote();
  },
  next(auto = false) {
    if (get().ad) return;
    closeTrack(auto ? "end" : "skip");
    const n = pickNext(auto);
    if (n === null) {
      audio.pause(); set({ playing: false });
      if (auto) void autoplayMore();
      return;
    }
    void load(n);
  },
  prev() {
    if (get().ad) return;
    if (audio.currentTime > 3) { audio.currentTime = 0; return; }
    closeTrack("skip");
    void load(Math.max(0, get().index - 1));
  },
  seek(ms) {
    audio.currentTime = ms / 1000;
    lastTick = audio.currentTime;
    set({ position: ms });
  },
  setVolume(v) {
    audio.volume = v;
    localStorage.setItem("lyra.volume", String(v));
    set({ volume: v });
  },
  setShuffle: (v) => set({ shuffle: v }),
  cycleRepeat: () => set({ repeat: get().repeat === "off" ? "all" : get().repeat === "all" ? "one" : "off" }),
  addToQueue(t) {
    set({ queue: [...get().queue, t] });
    toast(`«${t.title}» добавлен в очередь`, "success");
  },
  moveInQueue(from, to) {
    // перестановка в очереди (перетаскивание в панели «Сейчас играет»); текущий трек не прерываем
    const { queue, index } = get();
    if (from === to || from < 0 || to < 0 || from >= queue.length || to >= queue.length) return;
    const q = [...queue];
    const [t] = q.splice(from, 1);
    q.splice(to, 0, t);
    let i = index;
    if (from === index) i = to;
    else if (from < index && to >= index) i = index - 1;
    else if (from > index && to <= index) i = index + 1;
    set({ queue: q, index: i });
  },
  dismissResume: () => set({ resume: null }),
}));

if (audio) {
  audio.volume = usePlayer.getState().volume;
  audio.addEventListener("timeupdate", () => {
    const t = audio.currentTime;
    const delta = t - lastTick;
    // считаем только реально проигранное время (перемотка не засчитывается)
    if (delta > 0 && delta < 2) playedMs += delta * 1000;
    lastTick = t;
    usePlayer.setState({ position: t * 1000 });
    const tr = current();
    if (!counted && playedMs >= COUNTED_MS && tr && session) {
      counted = true;
      void pushEvent({ type: "counted", track_id: tr.id, session_id: session.session_id, played_ms: Math.round(playedMs) });
    }
  });
  audio.addEventListener("loadedmetadata", () => {
    if (isFinite(audio.duration)) usePlayer.setState({ duration: audio.duration * 1000 });
  });
  audio.addEventListener("ended", () => usePlayer.getState().next(true));
  audio.addEventListener("waiting", () => {
    // буферизация посреди трека (не стартовая загрузка и не перемотка) — это пауза для NFR
    if (firstSound && !audio.seeking && !stallAt) stallAt = performance.now();
    usePlayer.setState({ loading: true });
  });
  audio.addEventListener("playing", () => {
    if (stallAt) { bufferMs += performance.now() - stallAt; stallAt = 0; }
    usePlayer.setState({ loading: false, playing: true });
  });
  audio.addEventListener("pause", () => {
    // пауза пользователя во время буферизации — дальше это уже не ожидание сети
    if (stallAt) { bufferMs += performance.now() - stallAt; stallAt = 0; }
    // паузу могли поставить не кнопкой на сайте, а с наушников, клавиатуры или из системы:
    // кнопка плеера должна показать реальное состояние
    if (usePlayer.getState().playing) {
      usePlayer.setState({ playing: false });
      void syncRemote();
    }
  });

  // Media Session: кнопки наушников и медиаклавиши управляют плеером, а система
  // показывает название трека и обложку.
  if ("mediaSession" in navigator) {
    const ms = navigator.mediaSession;
    const handlers: [MediaSessionAction, MediaSessionActionHandler][] = [
      ["play", () => { if (audio.paused) usePlayer.getState().toggle(); }],
      ["pause", () => { if (!audio.paused) usePlayer.getState().toggle(); }],
      ["nexttrack", () => usePlayer.getState().next()],
      ["previoustrack", () => usePlayer.getState().prev()],
      ["seekto", (d) => { if (d.seekTime != null) usePlayer.getState().seek(d.seekTime * 1000); }],
    ];
    for (const [action, fn] of handlers) {
      try { ms.setActionHandler(action, fn); } catch { /* действие не поддерживается браузером */ }
    }
    usePlayer.subscribe((st, prev) => {
      const t = st.queue[st.index];
      if (t && (t !== prev.queue[prev.index])) {
        ms.metadata = new MediaMetadata({
          title: t.title,
          artist: t.artists.map((a) => a.name).join(", "),
          album: t.albumTitle,
          artwork: t.cover ? [{ src: t.cover, sizes: "512x512" }] : [],
        });
      }
      if (st.playing !== prev.playing) ms.playbackState = st.playing ? "playing" : "paused";
    });
  }
}

// ───────── Продолжение на другом устройстве (/v1/me/player) ─────────

async function syncRemote() {
  const t = current();
  if (!t || !useAuth.getState().access) return;
  const s = usePlayer.getState();
  try {
    await api("/v1/me/player", {
      method: "PUT",
      body: {
        track_id: t.id, position_ms: Math.round(s.position), is_playing: s.playing,
        device_id: deviceId(), device_name: deviceName(), queue: s.queue.slice(0, 100).map((q) => q.id), context: s.context,
      },
      retry: false,
    });
  } catch { /* не критично */ }
}

let syncTimer: number | undefined;
export function startPlayerSync() {
  if (syncTimer) return;
  syncTimer = window.setInterval(() => { if (usePlayer.getState().playing) void syncRemote(); }, 10_000);
  window.addEventListener("beforeunload", () => { void syncRemote(); void flushEvents(); });
}

/** При запуске: если на другом устройстве что-то играло — предложить продолжить. */
export async function checkResume() {
  if (!useAuth.getState().access) return;
  try {
    const st = await api<RemoteState | null>("/v1/me/player");
    if (!st?.track_id || st.device_id === deviceId()) return;
    if (Date.now() - new Date(st.updated_at).getTime() > 7 * 24 * 3600 * 1000) return;
    usePlayer.setState({ resume: st });
  } catch { /* нет сохранённого состояния */ }
}
