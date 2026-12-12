// Правая панель «Сейчас играет»: обложка, текст песни, очередь с перетаскиванием
// и карточка исполнителя. Плюс полноэкранный режим текста.
import { closestCenter, DndContext, PointerSensor, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { SortableContext, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { useQuery } from "@tanstack/react-query";
import { ChevronDown, GripVertical, Maximize2, X } from "lucide-react";
import { useEffect, useRef } from "react";
import { Link } from "react-router-dom";
import { useShallow } from "zustand/react/shallow";
import { api } from "../lib/api";
import { useAuth } from "../lib/auth";
import { currentLine, useLyrics, type Lyrics } from "../lib/lyrics";
import { usePlayer } from "../lib/player";
import { useFollowing, useLiked, useToggleFollow } from "../lib/queries";
import type { ArtistPage, PlayableTrack } from "../lib/types";
import { useUi } from "../lib/ui";
import { ArtistLinks, LikeButton } from "./TrackList";
import { cn, Cover } from "./ui";

/** Компактная карточка текста: 4 строки вокруг текущей, текущая — акцентным цветом. */
function LyricsCard({ track }: { track: PlayableTrack }) {
  const lyrics = useLyrics(track.id);
  const l = lyrics.data;
  // подписка на номер текущей строки, а не на позицию: перерисовка только при смене строки
  const cur = usePlayer((s) => currentLine(l, s.position));
  const setOpen = useUi((s) => s.setLyricsOpen);
  let lines: { text: string; k: number }[] = [];
  if (l) {
    const start = l.synced ? Math.max(0, Math.min(cur, l.lines.length - 4)) : 0;
    lines = l.lines.slice(start, start + 4).map((x, i) => ({ text: x.text, k: start + i }));
  }
  return (
    <div className="mt-4 overflow-hidden rounded-xl bg-gradient-to-br from-accent2-700/40 via-accent-800/25 to-transparent p-3 ring-1 ring-white/10">
      <div className="mb-2 flex items-center justify-between">
        <p className="text-sm font-semibold text-white">Текст песни</p>
        {l && (
          <button onClick={() => setOpen(true)} className="cursor-pointer rounded-full p-1 text-neutral-300 hover:bg-white/10 hover:text-white" title="Открыть текст целиком" aria-label="Открыть текст целиком">
            <Maximize2 className="h-3.5 w-3.5" />
          </button>
        )}
      </div>
      {lyrics.isLoading && <div className="space-y-2 py-1">{[80, 60, 70].map((w) => <div key={w} className="h-3 animate-pulse rounded bg-white/10" style={{ width: `${w}%` }} />)}</div>}
      {!lyrics.isLoading && !l && <p className="text-sm text-neutral-400">Текст пока не добавлен. Его может загрузить исполнитель или лейбл на странице трека.</p>}
      {l && (
        <button onClick={() => setOpen(true)} className="block w-full cursor-pointer text-left">
          {lines.map((x) => (
            <p key={x.k} className={cn("truncate text-[15px] font-bold leading-7 transition-colors duration-300",
              !l.synced ? "text-white/85" : x.k === cur ? "text-accent-400" : x.k < cur ? "text-white/40" : "text-white/70")}>
              {x.text || "♪"}
            </p>
          ))}
        </button>
      )}
    </div>
  );
}

/** Полноэкранный текст: все строки, автопрокрутка к текущей, клик по строке — перемотка. */
export function LyricsOverlay() {
  const open = useUi((s) => s.lyricsOpen);
  const setOpen = useUi((s) => s.setLyricsOpen);
  const track = usePlayer((s) => s.queue[s.index]);
  const seek = usePlayer((s) => s.seek);
  const lyrics = useLyrics(open ? track?.id : undefined);
  const l: Lyrics | null | undefined = lyrics.data;
  const cur = usePlayer((s) => (open ? currentLine(l, s.position) : -1));
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, setOpen]);
  useEffect(() => {
    // прокручиваем только сам блок текста (scrollIntoView сдвинул бы и оверлей)
    const b = box.current;
    const el = b?.querySelector<HTMLElement>(`[data-line="${cur}"]`);
    if (b && el) b.scrollTo({ top: el.offsetTop - b.clientHeight / 2 + el.clientHeight / 2, behavior: "smooth" });
  }, [cur]);
  useEffect(() => { if (open && !track) setOpen(false); }, [open, track, setOpen]);
  if (!open || !track) return null;

  return (
    <div className="fixed inset-0 z-[75] flex flex-col overflow-hidden bg-canvas text-white" role="dialog" aria-label="Текст песни">
      {track.cover ? <img src={track.cover} alt="" aria-hidden="true" className="absolute inset-0 h-full w-full scale-125 object-cover opacity-50 blur-3xl" /> : <div className="app-backdrop absolute inset-0" />}
      <div className="absolute inset-0 bg-gradient-to-b from-accent2-800/50 via-black/60 to-black/90" />
      <div className="relative flex items-center gap-4 px-8 pt-6">
        <Cover src={track.cover} alt={track.title} className="h-14 w-14 rounded-lg" />
        <div className="min-w-0 flex-1">
          <p className="truncate text-lg font-bold">{track.title}</p>
          <p className="truncate text-sm text-white/70">{track.artists.map((a) => a.name).join(", ")}</p>
        </div>
        <button onClick={() => setOpen(false)} className="flex cursor-pointer items-center gap-2 rounded-full bg-white/10 px-4 py-2 text-sm font-medium ring-1 ring-white/15 hover:bg-white/20" aria-label="Свернуть текст">
          <ChevronDown className="h-4 w-4" />Свернуть
        </button>
      </div>
      <div ref={box} className="relative min-h-0 flex-1 overflow-y-auto px-8 py-[30vh] [scrollbar-width:none] lg:px-24">
        {lyrics.isLoading && <p className="text-2xl text-white/60">Загружаем текст…</p>}
        {!lyrics.isLoading && !l && <p className="text-2xl text-white/60">Текст пока не добавлен</p>}
        {l?.lines.map((x, i) => (
          <p key={i} data-line={i}
            onClick={() => l.synced && x.t_ms >= 0 && seek(x.t_ms)}
            className={cn("max-w-4xl py-1.5 text-3xl font-extrabold leading-snug transition-all duration-300 lg:text-4xl",
              l.synced && "cursor-pointer hover:text-white",
              !l.synced ? "text-white/90" : i === cur ? "text-accent-400 [text-shadow:0_0_24px_color-mix(in_srgb,var(--color-accent-500)_60%,transparent)]" : i < cur ? "text-white/35" : "text-white/60")}>
            {x.text || "♪"}
          </p>
        ))}
        {l && !l.synced && <p className="mt-8 text-sm text-white/50">Текст без синхронизации: строки не подсвечиваются по времени.</p>}
      </div>
    </div>
  );
}

function QueueRow({ id, t, onPlay }: { id: string; t: PlayableTrack; onPlay(): void }) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id });
  return (
    <div ref={setNodeRef} style={{ transform: CSS.Transform.toString(transform), transition }}
      className={cn("group flex items-center gap-2 rounded-lg p-1.5 hover:bg-white/5", isDragging && "z-10 bg-white/10 opacity-80")}>
      <button className="cursor-grab touch-none p-0.5 text-neutral-600 opacity-0 group-hover:opacity-100 hover:text-white active:cursor-grabbing" {...attributes} {...listeners} aria-label="Перетащить">
        <GripVertical className="h-4 w-4" />
      </button>
      <button onClick={onPlay} className="flex min-w-0 flex-1 cursor-pointer items-center gap-3 text-left">
        <Cover src={t.cover} alt={t.title} className="h-10 w-10 shrink-0" />
        <span className="min-w-0"><span className="block truncate text-sm text-white">{t.title}</span><span className="block truncate text-xs text-neutral-400">{t.artists.map((a) => a.name).join(", ")}</span></span>
      </button>
    </div>
  );
}

/** Очередь: следующие треки, порядок меняется перетаскиванием. */
function QueueCard() {
  const { queue, index, playList, context, moveInQueue } = usePlayer(useShallow((s) => ({ queue: s.queue, index: s.index, playList: s.playList, context: s.context, moveInQueue: s.moveInQueue })));
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }));
  const upNext = queue.slice(index + 1, index + 11).map((t, k) => ({ t, abs: index + 1 + k, id: `${index + 1 + k}:${t.id}` }));
  const onDragEnd = (e: DragEndEvent) => {
    if (!e.over || e.active.id === e.over.id) return;
    const from = upNext.find((x) => x.id === e.active.id)?.abs;
    const to = upNext.find((x) => x.id === e.over!.id)?.abs;
    if (from !== undefined && to !== undefined) moveInQueue(from, to);
  };
  return (
    <div className="mt-3 rounded-xl bg-white/[0.04] p-3 ring-1 ring-white/5">
      <p className="mb-1 text-sm font-semibold text-white" title="Перетащите трек за ручку слева, чтобы изменить порядок">Далее в очереди</p>
      {upNext.length === 0 && <p className="py-1 text-sm text-neutral-500">Это последний трек в очереди</p>}
      <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
        <SortableContext items={upNext.map((x) => x.id)} strategy={verticalListSortingStrategy}>
          {upNext.map((x) => <QueueRow key={x.id} id={x.id} t={x.t} onPlay={() => playList(queue, x.abs, context)} />)}
        </SortableContext>
      </DndContext>
    </div>
  );
}

/** Карточка исполнителя: фото, начало описания, кнопка подписки. */
function ArtistCard({ id, name }: { id: string; name: string }) {
  const user = useAuth((s) => s.user);
  const a = useQuery({ queryKey: ["artist", id], queryFn: () => api<ArtistPage>(`/v1/artists/${id}`), staleTime: 5 * 60_000 });
  const following = useFollowing(user?.role === "listener" ? id : undefined);
  const toggle = useToggleFollow();
  const img = a.data?.image_url;
  return (
    <div className="mt-3 overflow-hidden rounded-xl bg-white/[0.04] ring-1 ring-white/5">
      <Link to={`/artist/${id}`} className="relative block h-28 overflow-hidden">
        {img ? <img src={img} alt={name} className="h-full w-full object-cover" /> : <div className="cover-fallback h-full w-full" />}
        <div className="absolute inset-0 bg-gradient-to-t from-black/80 to-transparent" />
        <p className="absolute left-3 top-2 text-xs font-semibold uppercase tracking-wider text-white/80">Об исполнителе</p>
        <p className="absolute bottom-2 left-3 text-lg font-bold text-white">{name}</p>
      </Link>
      <div className="p-3">
        <p className="line-clamp-3 text-sm text-neutral-300">{a.data?.bio || "Исполнитель пока не добавил описание. Откройте страницу, чтобы увидеть релизы."}</p>
        <div className="mt-3 flex items-center justify-between">
          <span className="text-xs text-neutral-500">{a.data ? `${a.data.albums.length} ${a.data.albums.length === 1 ? "релиз" : "релиза"}` : ""}</span>
          {user?.role === "listener" && (
            <button onClick={() => toggle.mutate({ id, name, following: !!following.data })} disabled={toggle.isPending}
              className={cn("cursor-pointer rounded-full px-4 py-1 text-sm font-semibold ring-1 transition-colors",
                following.data ? "text-white ring-white/30 hover:ring-white" : "bg-accent-500 text-on-accent ring-accent-500 hover:bg-accent-400")}>
              {following.data ? "Вы подписаны" : "Подписаться"}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

export function NowPlayingPanel() {
  const open = useUi((s) => s.nowPlayingOpen);
  const toggle = useUi((s) => s.toggleNowPlaying);
  const track = usePlayer((s) => s.queue[s.index]);
  const liked = useLiked(track ? [track.id] : []);
  if (!open || !track) return null;
  const artist = track.artists.find((a) => a.id);
  return (
    <aside className="glass hidden w-80 shrink-0 flex-col overflow-hidden rounded-2xl xl:flex">
      <div className="flex items-center justify-between px-4 pb-2 pt-4">
        <span className="truncate text-base font-bold text-white">{track.albumTitle || "Сейчас играет"}</span>
        <button onClick={toggle} className="cursor-pointer rounded-full p-1 text-neutral-400 hover:bg-white/10 hover:text-white" aria-label="Скрыть панель"><X className="h-4 w-4" /></button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">
        <Link to={`/album/${track.albumId}`} className="block">
          <Cover src={track.cover} alt={track.albumTitle || track.title} className="aspect-square w-full rounded-xl shadow-2xl shadow-accent2-800/40" />
        </Link>
        <div className="mt-4 flex items-start gap-2">
          <div className="min-w-0 flex-1">
            <Link to={`/track/${track.id}`} className="block truncate text-xl font-bold text-white hover:underline">{track.title}</Link>
            <ArtistLinks artists={track.artists} className="block truncate text-sm text-neutral-400" />
          </div>
          <LikeButton id={track.id} liked={liked.data?.[track.id]} className="mt-1" />
        </div>
        <LyricsCard track={track} />
        <QueueCard />
        {artist && <ArtistCard id={artist.id} name={artist.name} />}
      </div>
    </aside>
  );
}
