// Общие блоки страниц-коллекций (плейлист, любимые, микс): компактная шапка,
// панель действий (играть, перемешать, поиск внутри, сортировка) и состояние фильтра.
import { ArrowDownUp, Check, Play, Search, Shuffle, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { usePlayer } from "../lib/player";
import type { PlayableTrack } from "../lib/types";
import { cn } from "./ui";

export type SortKey = "custom" | "title" | "artist" | "album" | "duration";
export interface SortState { key: SortKey; dir: 1 | -1 }

const sortLabels: Record<SortKey, string> = {
  custom: "Свой порядок", title: "Название", artist: "Исполнитель", album: "Альбом", duration: "Длительность",
};

/** Фильтр и сортировка списка с сохранением исходных индексов (нужны для удаления и перетаскивания). */
export function useTrackView(tracks: PlayableTrack[]) {
  const [query, setQuery] = useState("");
  const [sort, setSort] = useState<SortState>({ key: "custom", dir: 1 });
  const view = useMemo(() => {
    const q = query.trim().toLowerCase();
    let items = tracks.map((t, i) => ({ t, i }));
    if (q) {
      items = items.filter(({ t }) =>
        t.title.toLowerCase().includes(q) || t.albumTitle.toLowerCase().includes(q) || t.artists.some((a) => a.name.toLowerCase().includes(q)));
    }
    if (sort.key !== "custom") {
      const val = (t: PlayableTrack): string | number =>
        sort.key === "title" ? t.title : sort.key === "artist" ? (t.artists[0]?.name ?? "") : sort.key === "album" ? t.albumTitle : t.durationMs;
      items = [...items].sort((a, b) => {
        const x = val(a.t), y = val(b.t);
        return (typeof x === "number" ? x - (y as number) : x.localeCompare(y as string, "ru")) * sort.dir;
      });
    } else if (sort.dir === -1) {
      items = [...items].reverse();
    }
    return items;
  }, [tracks, query, sort]);
  // перетаскивать можно только в исходном порядке без фильтра
  const pristine = !query.trim() && sort.key === "custom" && sort.dir === 1;
  const onSort = (key: SortKey) => setSort((s) => (s.key === key ? { key, dir: (s.dir * -1) as 1 | -1 } : { key, dir: 1 }));
  return { query, setQuery, sort, setSort, onSort, view, tracks: view.map((v) => v.t), pristine };
}

/** Компактная шапка коллекции: обложка 128px, тип, название, мета-строка. */
export function CollectionHeader({ cover, kind, title, meta, description, tone = "from-accent2-800/50" }: {
  cover: ReactNode; kind: ReactNode; title: string; meta: ReactNode; description?: string; tone?: string;
}) {
  return (
    <div className={cn("-mx-6 -mt-5 mb-4 flex items-end gap-5 bg-gradient-to-b to-transparent px-6 pb-4 pt-6", tone)}>
      <div className="h-32 w-32 shrink-0 shadow-2xl shadow-black/50">{cover}</div>
      <div className="min-w-0 pb-1">
        <p className="flex items-center gap-1 text-xs font-medium text-white/80">{kind}</p>
        <h1 className="my-1 truncate text-3xl font-black tracking-tight text-white md:text-4xl">{title}</h1>
        {description && <p className="mb-1 line-clamp-1 text-sm text-neutral-300">{description}</p>}
        <p className="text-sm text-neutral-300">{meta}</p>
      </div>
    </div>
  );
}

/** Панель действий: «играть», «перемешать», доп. кнопки, поиск внутри и сортировка. */
export function ActionBar({ tracks, context, query, setQuery, sort, setSort, children }: {
  tracks: PlayableTrack[]; context: string; query: string; setQuery(v: string): void;
  sort: SortState; setSort(s: SortState): void; children?: ReactNode;
}) {
  const playList = usePlayer((s) => s.playList);
  const toggle = usePlayer((s) => s.toggle);
  const setShuffle = usePlayer((s) => s.setShuffle);
  const shuffle = usePlayer((s) => s.shuffle);
  const here = usePlayer((s) => s.context === context && s.queue.length > 0);
  const playing = usePlayer((s) => s.playing);
  const [searchOpen, setSearchOpen] = useState(!!query);
  const [sortOpen, setSortOpen] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const sortRef = useRef<HTMLDivElement>(null);
  useEffect(() => { if (searchOpen) inputRef.current?.focus(); }, [searchOpen]);
  useEffect(() => {
    if (!sortOpen) return;
    const close = (e: MouseEvent) => { if (!sortRef.current?.contains(e.target as Node)) setSortOpen(false); };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [sortOpen]);

  const onPlay = () => (here ? toggle() : tracks.length && playList(tracks, 0, context));
  const onShuffle = () => {
    const on = !shuffle;
    setShuffle(on);
    if (on && !here && tracks.length) void playList(tracks, Math.floor(Math.random() * tracks.length), context);
  };

  return (
    <div className="mb-3 flex flex-wrap items-center gap-3">
      <button onClick={onPlay} disabled={!tracks.length} aria-label={here && playing ? "Пауза" : "Играть"}
        className="glow-accent flex h-12 w-12 cursor-pointer items-center justify-center rounded-full bg-accent-500 text-on-accent transition-transform hover:scale-105 hover:bg-accent-400 disabled:opacity-40">
        {here && playing
          ? <span className="flex gap-1"><span className="h-4 w-1.5 rounded-sm bg-current" /><span className="h-4 w-1.5 rounded-sm bg-current" /></span>
          : <Play className="h-5 w-5 translate-x-px" fill="currentColor" />}
      </button>
      <button onClick={onShuffle} title="Перемешать" aria-label="Перемешать" aria-pressed={shuffle}
        className={cn("relative cursor-pointer rounded-full p-2 transition-colors", shuffle ? "text-accent-400" : "text-neutral-400 hover:text-white")}>
        <Shuffle className="h-6 w-6" />
        {shuffle && <span className="absolute bottom-0.5 left-1/2 h-1 w-1 -translate-x-1/2 rounded-full bg-accent-400" />}
      </button>
      {children}

      <div className="ml-auto flex items-center gap-1">
        <div className={cn("flex items-center overflow-hidden rounded-md transition-all", searchOpen ? "w-56 bg-white/10" : "w-9")}>
          <button onClick={() => setSearchOpen(true)} className="cursor-pointer p-2 text-neutral-400 hover:text-white" aria-label="Искать в списке" title="Искать в списке"><Search className="h-4 w-4" /></button>
          {searchOpen && (
            <>
              <input ref={inputRef} value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Искать в списке"
                onBlur={() => !query && setSearchOpen(false)} onKeyDown={(e) => e.key === "Escape" && (setQuery(""), setSearchOpen(false))}
                className="w-full bg-transparent pr-1 text-sm text-white outline-none placeholder:text-neutral-500" />
              {query && <button onClick={() => setQuery("")} className="cursor-pointer p-1 text-neutral-400 hover:text-white" aria-label="Очистить"><X className="h-3.5 w-3.5" /></button>}
            </>
          )}
        </div>
        <div className="relative" ref={sortRef}>
          <button onClick={() => setSortOpen(!sortOpen)} className="flex cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-sm text-neutral-400 hover:text-white">
            {sortLabels[sort.key]}<ArrowDownUp className="h-4 w-4" />
          </button>
          {sortOpen && (
            <div className="glass-strong absolute right-0 z-40 mt-1 w-48 overflow-hidden rounded-xl py-1 shadow-xl">
              <p className="px-3 py-1.5 text-xs font-semibold text-neutral-500">Сортировать по</p>
              {(Object.keys(sortLabels) as SortKey[]).map((k) => (
                <button key={k} onClick={() => { setSort({ key: k, dir: sort.key === k ? sort.dir : 1 }); setSortOpen(false); }}
                  className={cn("flex w-full cursor-pointer items-center justify-between px-3 py-2 text-left text-sm hover:bg-white/10", sort.key === k ? "text-accent-400" : "text-neutral-200")}>
                  {sortLabels[k]}{sort.key === k && <Check className="h-4 w-4" />}
                </button>
              ))}
              <div className="my-1 border-t border-white/10" />
              <button onClick={() => { setSort({ ...sort, dir: (sort.dir * -1) as 1 | -1 }); setSortOpen(false); }} className="w-full cursor-pointer px-3 py-2 text-left text-sm text-neutral-200 hover:bg-white/10">
                {sort.dir === 1 ? "По убыванию" : "По возрастанию"}
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
