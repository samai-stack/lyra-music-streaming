import { ChevronDown, Laptop, ListMusic, Maximize2, PanelRight, Loader2, Pause, Play, Repeat, Repeat1, Shuffle, SkipBack, SkipForward, Volume1, Volume2, VolumeX, WifiOff } from "lucide-react";
import { memo, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { useShallow } from "zustand/react/shallow";
import { duration } from "../lib/format";
import { usePlayer } from "../lib/player";
import { useLiked } from "../lib/queries";
import { useUi } from "../lib/ui";
import { ArtistLinks, LikeButton } from "./TrackList";
import { Button, cn, Cover } from "./ui";

function Slider({ value, max, onChange, className, label }: { value: number; max: number; onChange(v: number): void; className?: string; label: string }) {
  const pct = max > 0 ? Math.min(100, (value / max) * 100) : 0;
  return (
    <input
      type="range" min={0} max={max || 1} step="any" value={Math.min(value, max || 1)} aria-label={label}
      onChange={(e) => onChange(Number(e.target.value))}
      className={cn("lyra-range h-1 cursor-pointer appearance-none rounded-full", className)}
      style={{ background: `linear-gradient(to right, var(--color-accent) ${pct}%, rgb(255 255 255 / 0.15) ${pct}%)` }}
    />
  );
}

/**
 * Позиция меняется несколько раз в секунду (timeupdate). На неё подписан только этот
 * маленький блок, поэтому остальная панель плеера при этом не перерисовывается.
 */
const Progress = memo(function Progress({ className, sliderClass }: { className: string; sliderClass?: string }) {
  const position = usePlayer((s) => s.position);
  const dur = usePlayer((s) => s.duration);
  const seek = usePlayer((s) => s.seek);
  return (
    <div className={className}>
      <span className="w-10 text-right">{duration(position)}</span>
      <Slider value={position} max={dur} onChange={seek} className={cn("flex-1", sliderClass)} label="Позиция" />
      <span className="w-10">{duration(dur)}</span>
    </div>
  );
});

/** Всё состояние плеера, кроме позиции: меняется только при действиях пользователя. */
const pickControls = (s: ReturnType<typeof usePlayer.getState>) => ({
  track: s.queue[s.index], playing: s.playing, loading: s.loading, volume: s.volume, shuffle: s.shuffle,
  repeat: s.repeat, quality: s.quality, offline: s.offline, ad: s.ad,
  toggle: s.toggle, next: s.next, prev: s.prev, setVolume: s.setVolume, setShuffle: s.setShuffle, cycleRepeat: s.cycleRepeat,
});

const QueuePopover = memo(function QueuePopover() {
  const { queue, index, context, playList } = usePlayer(useShallow((s) => ({ queue: s.queue, index: s.index, context: s.context, playList: s.playList })));
  return (
    <div className="absolute bottom-24 right-0 z-30 max-h-96 w-80 overflow-y-auto rounded-xl glass-strong p-3 shadow-2xl ring-1 ring-white/10">
      <p className="mb-2 px-2 text-sm font-bold text-white">Очередь</p>
      {queue.length === 0 && <p className="px-2 text-sm text-neutral-500">Очередь пуста</p>}
      {queue.map((t, i) => (
        <button key={`${t.id}-${i}`} className={cn("flex w-full cursor-pointer items-center gap-3 rounded px-2 py-1.5 text-left hover:bg-white/5", i === index && "bg-white/5")}
          onClick={() => playList(queue, i, context)}>
          <Cover src={t.cover} alt={t.title} className="h-8 w-8" />
          <div className="min-w-0">
            <p className={cn("truncate text-sm", i === index ? "text-accent-400" : "text-white")}>{t.title}</p>
            <p className="truncate text-xs text-neutral-500">{t.artists.map((a) => a.name).join(", ")}</p>
          </div>
        </button>
      ))}
    </div>
  );
});

export function PlayerBar() {
  const p = usePlayer(useShallow(pickControls));
  const track = p.track;
  const liked = useLiked(track ? [track.id] : []);
  const [showQueue, setShowQueue] = useState(false);
  const npOpen = useUi((s) => s.nowPlayingOpen);
  const toggleNp = useUi((s) => s.toggleNowPlaying);
  const setFullscreen = useUi((s) => s.setFullscreen);
  const VolIcon = p.volume === 0 ? VolumeX : p.volume < 0.5 ? Volume1 : Volume2;

  return (
    <footer className="panel-strong relative m-3 flex h-20 items-center gap-4 rounded-2xl px-4 shadow-2xl shadow-black/50">
      {p.ad && (
        <div className="absolute inset-0 z-20 flex items-center justify-center gap-4 overflow-hidden rounded-2xl bg-gradient-to-r from-accent-600 to-accent2-700 text-on-accent">
          <span className="font-bold">Реклама · {p.ad.left} с</span>
          <span className="hidden sm:inline">Слушайте без рекламы и в высоком качестве 320 кбит/с с Lyra Premium</span>
          <Link to="/plans" className="rounded-full bg-black px-4 py-1.5 text-sm font-semibold text-white">Попробовать</Link>
        </div>
      )}

      <div className="flex w-[30%] min-w-0 items-center gap-3">
        {track && (
          <>
            <Cover src={track.cover} alt={track.albumTitle || track.title} className="h-14 w-14 shrink-0 rounded-lg" />
            <div className="min-w-0">
              <Link to={`/album/${track.albumId}`} className="block truncate text-sm font-medium text-white hover:underline">{track.title}</Link>
              <ArtistLinks artists={track.artists} className="block truncate text-xs text-neutral-400" />
            </div>
            <LikeButton id={track.id} liked={liked.data?.[track.id]} />
          </>
        )}
      </div>

      <div className="flex flex-1 flex-col items-center gap-1">
        <div className="flex items-center gap-4">
          <button className={cn("cursor-pointer", p.shuffle ? "text-accent-400" : "text-neutral-400 hover:text-white")} onClick={() => p.setShuffle(!p.shuffle)} aria-label="Перемешать"><Shuffle className="h-4 w-4" /></button>
          <button className="cursor-pointer text-neutral-300 hover:text-white" onClick={p.prev} aria-label="Предыдущий"><SkipBack className="h-5 w-5" fill="currentColor" /></button>
          <button className="glow-accent flex h-11 w-11 cursor-pointer items-center justify-center rounded-full bg-accent-500 text-on-accent transition-transform hover:scale-105 hover:bg-accent-400" onClick={p.toggle} aria-label={p.playing ? "Пауза" : "Играть"} disabled={!track}>
            {p.loading && p.playing ? <Loader2 className="h-4 w-4 animate-spin" /> : p.playing ? <Pause className="h-5 w-5" fill="currentColor" /> : <Play className="h-5 w-5 translate-x-px" fill="currentColor" />}
          </button>
          <button className="cursor-pointer text-neutral-300 hover:text-white" onClick={() => p.next()} aria-label="Следующий"><SkipForward className="h-5 w-5" fill="currentColor" /></button>
          <button className={cn("cursor-pointer", p.repeat !== "off" ? "text-accent-400" : "text-neutral-400 hover:text-white")} onClick={p.cycleRepeat} aria-label="Повтор">
            {p.repeat === "one" ? <Repeat1 className="h-4 w-4" /> : <Repeat className="h-4 w-4" />}
          </button>
        </div>
        <Progress className="flex w-full max-w-xl items-center gap-2 text-xs tabular-nums text-neutral-400" />
      </div>

      <div className="flex w-[30%] items-center justify-end gap-3 text-neutral-400">
        {p.offline && <span className="flex items-center gap-1 text-xs text-emerald-400"><WifiOff className="h-3.5 w-3.5" />офлайн</span>}
        {p.quality && !p.offline && <span className="hidden rounded bg-white/10 px-1.5 py-0.5 text-[10px] font-semibold text-neutral-300 lg:inline" title="Текущее качество">{p.quality} кбит/с</span>}
        <button className={cn("hidden cursor-pointer hover:text-white xl:block", npOpen && "text-accent-400")} onClick={toggleNp} aria-label="Панель «Сейчас играет»"><PanelRight className="h-4 w-4" /></button>
        <button className={cn("cursor-pointer hover:text-white", showQueue && "text-accent-400")} onClick={() => setShowQueue(!showQueue)} aria-label="Очередь"><ListMusic className="h-4 w-4" /></button>
        <button className="cursor-pointer hover:text-white" onClick={() => p.setVolume(p.volume === 0 ? 0.8 : 0)} aria-label="Громкость"><VolIcon className="h-4 w-4" /></button>
        <Slider value={p.volume} max={1} onChange={p.setVolume} className="w-24" label="Громкость" />
        <button className="cursor-pointer hover:text-white disabled:opacity-40" onClick={() => setFullscreen(true)} disabled={!track} title="Полноэкранный режим" aria-label="Полноэкранный режим"><Maximize2 className="h-4 w-4" /></button>
      </div>

      {showQueue && <QueuePopover />}
    </footer>
  );
}

/**
 * Полноэкранный режим плеера (как в Spotify): размытая обложка на фоне,
 * крупная обложка и управление, очередь справа. Выход — кнопкой или Esc.
 */
export function FullscreenPlayer() {
  const open = useUi((s) => s.fullscreen);
  const setOpen = useUi((s) => s.setFullscreen);
  const p = usePlayer(useShallow((s) => ({ ...pickControls(s), queue: s.queue, index: s.index, context: s.context, playList: s.playList })));
  const track = p.track;
  const liked = useLiked(track ? [track.id] : []);
  const VolIcon = p.volume === 0 ? VolumeX : p.volume < 0.5 ? Volume1 : Volume2;

  useEffect(() => {
    if (!open) return;
    // настоящий полноэкранный режим окна; если браузер не дал — остаёмся в оверлее
    if (!document.fullscreenElement) document.documentElement.requestFullscreen?.().catch(() => undefined);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    // Esc в полноэкранном режиме браузер забирает себе — ловим выход отсюда
    const onFs = () => { if (!document.fullscreenElement) setOpen(false); };
    window.addEventListener("keydown", onKey);
    document.addEventListener("fullscreenchange", onFs);
    return () => {
      window.removeEventListener("keydown", onKey);
      document.removeEventListener("fullscreenchange", onFs);
      if (document.fullscreenElement) document.exitFullscreen().catch(() => undefined);
    };
  }, [open, setOpen]);

  useEffect(() => { if (open && !track) setOpen(false); }, [open, track, setOpen]);
  if (!open || !track) return null;
  const upNext = p.queue.slice(p.index + 1, p.index + 8);

  return (
    <div className="fixed inset-0 z-[70] flex flex-col overflow-hidden bg-canvas text-white" role="dialog" aria-label="Полноэкранный плеер">
      {/* фон: та же обложка, сильно размытая и затемнённая */}
      {track.cover
        ? <img src={track.cover} alt="" aria-hidden="true" className="absolute inset-0 h-full w-full scale-125 object-cover opacity-60 blur-3xl will-change-transform" />
        : <div className="app-backdrop absolute inset-0" />}
      <div className="absolute inset-0 bg-gradient-to-b from-black/30 via-black/50 to-black/90" />

      <div className="relative flex items-center justify-between px-8 pt-6">
        <div className="min-w-0">
          <p className="text-xs font-semibold uppercase tracking-wider text-white/60">Играет из альбома</p>
          <Link to={`/album/${track.albumId}`} onClick={() => setOpen(false)} className="block truncate text-sm font-bold hover:underline">{track.albumTitle || track.title}</Link>
        </div>
        <button onClick={() => setOpen(false)} className="flex cursor-pointer items-center gap-2 rounded-full bg-white/10 px-4 py-2 text-sm font-medium ring-1 ring-white/15 backdrop-blur hover:bg-white/20" aria-label="Свернуть">
          <ChevronDown className="h-4 w-4" />Свернуть
        </button>
      </div>

      <div className="relative flex min-h-0 flex-1 items-center gap-12 px-8 py-6 lg:px-16">
        <div className="flex min-w-0 flex-1 flex-col items-center justify-center gap-8 lg:flex-row lg:items-end lg:justify-start">
          <Cover src={track.cover} alt={track.albumTitle || track.title} className="aspect-square w-[min(55vh,420px)] shrink-0 rounded-2xl shadow-[0_30px_80px_-10px_rgba(0,0,0,0.8)]" />
          <div className="min-w-0 text-center lg:pb-4 lg:text-left">
            <h2 className="truncate text-4xl font-extrabold tracking-tight lg:text-6xl">{track.title}</h2>
            <ArtistLinks artists={track.artists} className="mt-2 block truncate text-lg text-white/70 lg:text-xl" />
          </div>
        </div>

        {upNext.length > 0 && (
          <div className="glass hidden w-80 shrink-0 self-stretch overflow-y-auto rounded-2xl p-4 xl:block">
            <p className="mb-3 text-sm font-bold">Далее в очереди</p>
            {upNext.map((t, i) => (
              <button key={`${t.id}-${i}`} onClick={() => p.playList(p.queue, p.index + 1 + i, p.context)} className="flex w-full cursor-pointer items-center gap-3 rounded-lg p-2 text-left hover:bg-white/10">
                <Cover src={t.cover} alt={t.title} className="h-11 w-11 shrink-0" />
                <span className="min-w-0"><span className="block truncate text-sm">{t.title}</span><span className="block truncate text-xs text-white/60">{t.artists.map((a) => a.name).join(", ")}</span></span>
              </button>
            ))}
          </div>
        )}
      </div>

      <div className="relative px-8 pb-8 lg:px-16">
        <Progress className="flex items-center gap-3 text-xs tabular-nums text-white/70" sliderClass="h-1.5" />
        <div className="mt-4 grid grid-cols-[1fr_auto_1fr] items-center">
          <div className="flex items-center gap-3">
            <LikeButton id={track.id} liked={liked.data?.[track.id]} />
            {p.quality && !p.offline && <span className="rounded bg-white/10 px-1.5 py-0.5 text-[10px] font-semibold">{p.quality} кбит/с</span>}
          </div>
          <div className="flex items-center gap-7">
            <button className={cn("cursor-pointer", p.shuffle ? "text-accent-400" : "text-white/70 hover:text-white")} onClick={() => p.setShuffle(!p.shuffle)} aria-label="Перемешать"><Shuffle className="h-5 w-5" /></button>
            <button className="cursor-pointer text-white/90 hover:text-white" onClick={p.prev} aria-label="Предыдущий"><SkipBack className="h-7 w-7" fill="currentColor" /></button>
            <button className="glow-accent flex h-16 w-16 cursor-pointer items-center justify-center rounded-full bg-accent-500 text-on-accent transition-transform hover:scale-105 hover:bg-accent-400" onClick={p.toggle} aria-label={p.playing ? "Пауза" : "Играть"}>
              {p.loading && p.playing ? <Loader2 className="h-7 w-7 animate-spin" /> : p.playing ? <Pause className="h-7 w-7" fill="currentColor" /> : <Play className="h-7 w-7 translate-x-0.5" fill="currentColor" />}
            </button>
            <button className="cursor-pointer text-white/90 hover:text-white" onClick={() => p.next()} aria-label="Следующий"><SkipForward className="h-7 w-7" fill="currentColor" /></button>
            <button className={cn("cursor-pointer", p.repeat !== "off" ? "text-accent-400" : "text-white/70 hover:text-white")} onClick={p.cycleRepeat} aria-label="Повтор">
              {p.repeat === "one" ? <Repeat1 className="h-5 w-5" /> : <Repeat className="h-5 w-5" />}
            </button>
          </div>
          <div className="flex items-center justify-end gap-3 text-white/70">
            <button className="cursor-pointer hover:text-white" onClick={() => p.setVolume(p.volume === 0 ? 0.8 : 0)} aria-label="Громкость"><VolIcon className="h-5 w-5" /></button>
            <Slider value={p.volume} max={1} onChange={p.setVolume} className="w-28" label="Громкость" />
          </div>
        </div>
      </div>
    </div>
  );
}

/** «Продолжить на этом устройстве» — состояние из /v1/me/player с другого устройства. */
export function ResumeBanner() {
  const resume = usePlayer((s) => s.resume);
  const dismiss = usePlayer((s) => s.dismissResume);
  const [busy, setBusy] = useState(false);
  if (!resume) return null;
  const go = async () => {
    setBusy(true);
    const { api } = await import("../lib/api");
    const { fromTrack } = await import("../lib/types");
    try {
      const t = await api<import("../lib/types").Track>(`/v1/tracks/${resume.track_id}`);
      await usePlayer.getState().playList([fromTrack(t)], 0, resume.context ?? "", resume.position_ms);
    } finally { setBusy(false); dismiss(); }
  };
  return (
    <div className="flex items-center gap-3 bg-sky-900/60 px-4 py-2 text-sm text-sky-100">
      <Laptop className="h-4 w-4" />
      <span className="flex-1">Вы слушали на «{resume.device_name}» · остановились на {duration(resume.position_ms)}</span>
      <Button size="sm" onClick={go} loading={busy}>Продолжить здесь</Button>
      <Button size="sm" variant="ghost" onClick={dismiss}>Скрыть</Button>
    </div>
  );
}
