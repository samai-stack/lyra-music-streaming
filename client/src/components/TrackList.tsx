import { ChevronDown, ChevronUp, Clock3, Download, Heart, ListPlus, MoreHorizontal, Pause, Play, Trash2 } from "lucide-react";
import { Fragment, useEffect, useRef, useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { useAuth } from "../lib/auth";
import { duration, plays } from "../lib/format";
import { downloadOffline } from "../lib/offline";
import { usePlayer } from "../lib/player";
import { isDesktop } from "../lib/platform";
import { useAddToPlaylist, useLiked, useMyPlaylists, useToggleLike } from "../lib/queries";
import type { PlayableTrack } from "../lib/types";
import type { SortKey, SortState } from "./TrackTools";
import { cn, Cover } from "./ui";

export function ArtistLinks({ artists, className }: { artists: { id: string; name: string }[]; className?: string }) {
  return (
    <span className={className}>
      {artists.map((a, i) => (
        <Fragment key={`${a.id}-${i}`}>
          {i > 0 && ", "}
          {a.id ? <Link to={`/artist/${a.id}`} className="hover:text-white hover:underline" onClick={(e) => e.stopPropagation()}>{a.name}</Link> : a.name}
        </Fragment>
      ))}
    </span>
  );
}

export function LikeButton({ id, liked, className }: { id: string; liked?: boolean; className?: string }) {
  const toggle = useToggleLike();
  return (
    <button
      className={cn("cursor-pointer p-1 transition-colors", liked ? "text-accent-400" : "text-neutral-500 hover:text-white", className, liked && "opacity-100")}
      onClick={(e) => { e.stopPropagation(); toggle.mutate({ id, liked: !!liked }); }}
      aria-label={liked ? "Убрать из любимых" : "В любимые"}
    >
      <Heart className="h-4 w-4" fill={liked ? "currentColor" : "none"} />
    </button>
  );
}

function TrackMenu({ track, extra }: { track: PlayableTrack; extra?: ReactNode }) {
  const [open, setOpen] = useState(false);
  const [lists, setLists] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const playlists = useMyPlaylists();
  const add = useAddToPlaylist();
  const addToQueue = usePlayer((s) => s.addToQueue);
  const user = useAuth((s) => s.user);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => { if (!ref.current?.contains(e.target as Node)) { setOpen(false); setLists(false); } };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [open]);

  const item = "flex w-full items-center gap-3 px-3 py-2 text-left text-sm text-neutral-200 hover:bg-white/10 cursor-pointer";
  return (
    <div className="relative" ref={ref}>
      <button className="cursor-pointer p-1 text-neutral-400 opacity-0 group-hover:opacity-100 hover:text-white focus:opacity-100" onClick={(e) => { e.stopPropagation(); setOpen(!open); }} aria-label="Ещё">
        <MoreHorizontal className="h-5 w-5" />
      </button>
      {open && (
        <div className="absolute right-0 z-40 mt-1 w-60 overflow-hidden rounded-md bg-neutral-800 py-1 shadow-xl ring-1 ring-white/10" onClick={(e) => e.stopPropagation()}>
          <button className={item} onClick={() => { addToQueue(track); setOpen(false); }}><ListPlus className="h-4 w-4" />Добавить в очередь</button>
          {user && (
            <button className={item} onClick={() => setLists(!lists)}><ListPlus className="h-4 w-4" />Добавить в плейлист…</button>
          )}
          {lists && (
            <div className="max-h-48 overflow-y-auto border-y border-white/10 bg-neutral-900/60">
              {(playlists.data ?? []).filter((p) => p.owner_id === user?.id).map((p) => (
                <button key={p.id} className={cn(item, "pl-10")} onClick={() => { add.mutate({ playlistId: p.id, trackId: track.id, title: p.title }); setOpen(false); }}>{p.title}</button>
              ))}
              {(playlists.data ?? []).length === 0 && <p className="px-10 py-2 text-xs text-neutral-500">Плейлистов пока нет</p>}
            </div>
          )}
          {isDesktop && (
            <button className={item} onClick={() => { void downloadOffline(track); setOpen(false); }}><Download className="h-4 w-4" />Скачать для офлайна</button>
          )}
          {track.albumId && <Link className={item} to={`/album/${track.albumId}`}>Перейти к альбому</Link>}
          {track.artists[0]?.id && <Link className={item} to={`/artist/${track.artists[0].id}`}>Перейти к исполнителю</Link>}
          {extra}
        </div>
      )}
    </div>
  );
}

interface Props {
  tracks: PlayableTrack[];
  context: string;
  showCover?: boolean;
  showAlbum?: boolean;
  showPlays?: boolean;
  onRemove?(index: number): void;
  rowWrapper?(index: number, row: ReactNode): ReactNode;
  sort?: SortState;
  onSort?(key: SortKey): void;
}

function Head({ k, sort, onSort, children, className }: { k: SortKey; sort?: SortState; onSort?(key: SortKey): void; children: ReactNode; className?: string }) {
  if (!onSort) return <span className={className}>{children}</span>;
  const on = sort?.key === k;
  return (
    <button onClick={() => onSort(k)} className={cn("flex cursor-pointer items-center gap-1 uppercase tracking-wider hover:text-white", on && "text-white", className)}>
      {children}{on && (sort!.dir === 1 ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />)}
    </button>
  );
}

export function TrackList({ tracks, context, showCover = true, showAlbum = true, showPlays, onRemove, rowWrapper, sort, onSort }: Props) {
  const liked = useLiked(tracks.map((t) => t.id));
  const playList = usePlayer((s) => s.playList);
  const toggle = usePlayer((s) => s.toggle);
  const cur = usePlayer((s) => s.queue[s.index]?.id);
  const playing = usePlayer((s) => s.playing);
  const curContext = usePlayer((s) => s.context);

  return (
    <div className="flex flex-col">
      <div className="sticky top-0 z-10 -mx-1 mb-1 grid grid-cols-[2rem_1fr_auto] items-center gap-4 border-b border-white/10 bg-surface px-5 py-2 text-xs uppercase tracking-wider text-neutral-500 md:grid-cols-[2rem_3fr_2fr_auto]">
        <Head k="custom" sort={sort} onSort={onSort}>#</Head>
        <Head k="title" sort={sort} onSort={onSort}>Название</Head>
        {showAlbum ? <Head k="album" sort={sort} onSort={onSort} className="hidden md:flex">Альбом</Head> : <span className="hidden md:block">{showPlays ? "Прослушивания" : ""}</span>}
        <Head k="duration" sort={sort} onSort={onSort} className="justify-end pr-9"><Clock3 className="h-3.5 w-3.5" /></Head>
      </div>
      {tracks.map((t, i) => {
        const active = cur === t.id && curContext === context;
        const row = (
          <div
            key={`${t.id}-${i}`}
            className={cn("group grid cursor-default grid-cols-[2rem_1fr_auto] items-center gap-4 rounded-md px-4 py-1.5 hover:bg-white/[0.07]", active && "bg-white/[0.04]", " md:grid-cols-[2rem_3fr_2fr_auto]", t.available === false && "opacity-40")}
            onDoubleClick={() => playList(tracks, i, context)}
          >
            <button className="flex w-6 cursor-pointer justify-center text-sm text-neutral-400" onClick={() => (active ? toggle() : playList(tracks, i, context))} aria-label="Играть">
              <span className={cn("group-hover:hidden", active && "text-accent-400")}>{active && playing ? "♪" : i + 1}</span>
              <span className="hidden text-white group-hover:block">{active && playing ? <Pause className="h-4 w-4" /> : <Play className="h-4 w-4" />}</span>
            </button>
            <div className="flex min-w-0 items-center gap-3">
              {showCover && <Cover src={t.cover} alt={t.albumTitle || t.title} className="h-10 w-10 shrink-0" />}
              <div className="min-w-0">
                <p className={cn("truncate font-medium", active ? "text-accent-400" : "text-white")}>
                  {t.title}
                  {t.explicit && <span className="ml-2 rounded bg-neutral-600 px-1 text-[10px] font-bold text-neutral-200 align-middle">E</span>}
                </p>
                <ArtistLinks artists={t.artists} className="truncate text-sm text-neutral-400 block" />
              </div>
            </div>
            <div className="hidden truncate text-sm text-neutral-400 md:block">
              {showAlbum ? <Link to={`/album/${t.albumId}`} className="hover:text-white hover:underline">{t.albumTitle}</Link> : showPlays ? plays(t.plays) : null}
            </div>
            <div className="flex items-center gap-2">
              <LikeButton id={t.id} liked={liked.data?.[t.id]} className="opacity-0 group-hover:opacity-100 data-[on=true]:opacity-100" />
              <span className="w-12 text-right text-sm tabular-nums text-neutral-400">{duration(t.durationMs)}</span>
              <TrackMenu
                track={t}
                extra={onRemove && (
                  <button className="flex w-full items-center gap-3 px-3 py-2 text-left text-sm text-red-300 hover:bg-white/10 cursor-pointer" onClick={() => onRemove(i)}>
                    <Trash2 className="h-4 w-4" />Удалить из плейлиста
                  </button>
                )}
              />
            </div>
          </div>
        );
        return rowWrapper ? <Fragment key={`${t.id}-${i}`}>{rowWrapper(i, row)}</Fragment> : row;
      })}
    </div>
  );
}
