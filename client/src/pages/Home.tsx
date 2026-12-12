// Главная (С2): фильтры-таблетки, быстрый доступ 2×3, горизонтальные полки.
import { useQuery } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Heart, Play } from "lucide-react";
import { useRef, useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Card, TrackCardTile } from "../components/Cards";
import { Button, cn, Cover, Empty, ErrorBox, Loading } from "../components/ui";
import { api } from "../lib/api";
import { useAuth } from "../lib/auth";
import { useHistory } from "../lib/history";
import { usePlayer } from "../lib/player";
import { useMyPlaylists } from "../lib/queries";
import { toastError } from "../lib/toast";
import { fromCard, type HomeSection, type PlayableTrack, type PlaylistPage, type TrackCard } from "../lib/types";
import { OfflinePage } from "./Offline";

function greeting() {
  const h = new Date().getHours();
  return h < 5 ? "Доброй ночи" : h < 12 ? "Доброе утро" : h < 18 ? "Добрый день" : "Добрый вечер";
}

export const homeQuery = (userId?: string) => ({
  queryKey: ["home", userId],
  queryFn: () => api<{ sections: HomeSection[]; generated_at: string }>("/v1/me/home"),
  enabled: !!userId,
});

/** Горизонтальная полка со стрелками прокрутки, как в Spotify. */
export function Row({ title, subtitle, children, to }: { title: string; subtitle?: string; children: ReactNode; to?: string }) {
  const ref = useRef<HTMLDivElement>(null);
  const scroll = (d: number) => ref.current?.scrollBy({ left: d * (ref.current.clientWidth - 120), behavior: "smooth" });
  return (
    <section className="group/row mb-8">
      <div className="mb-3 flex items-end justify-between gap-4">
        <div>
          {subtitle && <p className="text-xs font-medium text-neutral-400">{subtitle}</p>}
          <h2 className="text-xl font-bold text-white">{to ? <Link to={to} className="hover:underline">{title}</Link> : title}</h2>
        </div>
        <div className="flex items-center gap-1 opacity-0 transition-opacity group-hover/row:opacity-100">
          <button onClick={() => scroll(-1)} className="cursor-pointer rounded-full bg-white/10 p-1 text-neutral-300 hover:text-white" aria-label="Прокрутить влево"><ChevronLeft className="h-4 w-4" /></button>
          <button onClick={() => scroll(1)} className="cursor-pointer rounded-full bg-white/10 p-1 text-neutral-300 hover:text-white" aria-label="Прокрутить вправо"><ChevronRight className="h-4 w-4" /></button>
        </div>
      </div>
      <div ref={ref} className="-mx-1 flex snap-x gap-3 overflow-x-auto px-1 pb-2 [scrollbar-width:none] [&>*]:w-44 [&>*]:shrink-0 [&>*]:snap-start">
        {children}
      </div>
    </section>
  );
}

/** Плитка быстрого доступа: обложка слева, название, всплывающая кнопка «играть». */
function QuickTile({ to, title, cover, icon, active, onPlay }: { to: string; title: string; cover?: ReactNode; icon?: ReactNode; active?: boolean; onPlay(): void }) {
  return (
    <Link to={to} className="group flex h-14 items-center gap-3 overflow-hidden rounded-lg bg-white/[0.06] pr-2 ring-1 ring-white/5 transition-colors hover:bg-white/[0.12]">
      {icon ?? cover}
      <span className={cn("min-w-0 flex-1 truncate text-sm font-bold", active ? "text-accent-400" : "text-white")}>{title}</span>
      {active ? (
        <span className="mr-2 flex h-4 items-end gap-0.5" aria-label="Играет">{[3, 5, 2].map((h, i) => <span key={i} className="w-1 animate-pulse rounded-sm bg-accent-500" style={{ height: h * 3, animationDelay: `${i * 150}ms` }} />)}</span>
      ) : (
        <button onClick={(e) => { e.preventDefault(); e.stopPropagation(); onPlay(); }} aria-label={`Играть ${title}`}
          className="glow-accent flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-full bg-accent-500 text-on-accent opacity-0 transition-all group-hover:opacity-100 hover:scale-105">
          <Play className="h-4 w-4 translate-x-px" fill="currentColor" />
        </button>
      )}
    </Link>
  );
}

/** Обложка микса: коллаж из четырёх обложек его треков. */
export function MixCover({ tracks, className }: { tracks: PlayableTrack[]; className?: string }) {
  const covers = [...new Set(tracks.map((t) => t.cover).filter(Boolean))].slice(0, 4);
  if (covers.length < 4) return <Cover src={covers[0]} alt="Микс" className={className} />;
  return (
    <div className={cn("grid grid-cols-2 overflow-hidden rounded-lg", className)}>
      {covers.map((c) => <img key={c} src={c} alt="" className="aspect-square h-full w-full object-cover" />)}
    </div>
  );
}

const artistsLine = (tracks: PlayableTrack[]) => {
  const names = [...new Set(tracks.flatMap((t) => t.artists.map((a) => a.name)))];
  return names.length > 3 ? `${names.slice(0, 3).join(", ")} и другие` : names.join(", ");
};

type Filter = "all" | "music" | "local";

export function Home() {
  const user = useAuth((s) => s.user);
  const [filter, setFilter] = useState<Filter>("all");
  const playlists = useMyPlaylists();
  const history = useHistory((s) => s.tracks);
  const play = usePlayer((s) => s.playList);
  const ctx = usePlayer((s) => (s.playing ? s.context : ""));
  const navigate = useNavigate();
  const home = useQuery(homeQuery(user?.id));
  const artists = useQuery({
    queryKey: ["artists"],
    queryFn: () => api<{ items: { id: string; name: string; image_url: string }[] }>("/v1/artists?limit=12"),
  });

  const sections = (home.data?.sections ?? []).map((s) => ({ ...s, list: s.tracks.map(fromCard) }));
  // «Сделано для тебя»: треки всех персональных подборок без повторов
  const seen = new Set<string>();
  const madeForYou = sections.flatMap((s) => s.list).filter((t) => (seen.has(t.id) ? false : (seen.add(t.id), true)));

  const playPlaylist = async (id: string) => {
    try {
      const p = await api<PlaylistPage>(`/v1/playlists/${id}?limit=500`);
      const tracks = p.tracks.filter((e) => e.track).map((e) => fromCard(e.track));
      if (tracks.length) await play(tracks, 0, `playlist:${id}`);
      else navigate(`/playlist/${id}`);
    } catch (e) { toastError(e); }
  };
  const playLiked = async () => {
    try {
      const r = await api<{ items: { track: TrackCard }[] }>("/v1/me/likes?limit=50");
      const tracks = r.items.filter((i) => i.track).map((i) => fromCard(i.track));
      if (tracks.length) await play(tracks, 0, "liked");
      else navigate("/liked");
    } catch (e) { toastError(e); }
  };

  // Быстрый доступ 2×3: любимые, плейлисты, затем миксы — всего шесть плиток
  const tiles: ReactNode[] = [];
  if (user) {
    tiles.push(<QuickTile key="liked" to="/liked" title="Любимые треки" active={ctx === "liked"} onPlay={playLiked}
      icon={<span className="flex h-14 w-14 shrink-0 items-center justify-center bg-gradient-to-br from-accent2-600 to-accent-500"><Heart className="h-5 w-5 text-white" fill="white" /></span>} />);
    for (const p of playlists.data ?? []) {
      tiles.push(<QuickTile key={p.id} to={`/playlist/${p.id}`} title={p.title} active={ctx === `playlist:${p.id}`} onPlay={() => playPlaylist(p.id)}
        cover={<Cover src={p.cover_url} alt={p.title} className="h-14 w-14 shrink-0 rounded-none" />} />);
    }
    for (const s of sections) {
      tiles.push(<QuickTile key={s.id} to={`/mix/${s.id}`} title={s.title} active={ctx === `home:${s.id}`} onPlay={() => play(s.list, 0, `home:${s.id}`)}
        cover={<MixCover tracks={s.list} className="h-14 w-14 shrink-0 rounded-none" />} />);
    }
  }

  const pills: { v: Filter; label: string }[] = [{ v: "all", label: "Все" }, { v: "music", label: "Музыка" }, { v: "local", label: "Локальное" }];

  return (
    <div>
      {user && (
        <div className="mb-5 flex gap-2">
          {pills.map((p) => (
            <button key={p.v} onClick={() => setFilter(p.v)}
              className={cn("cursor-pointer rounded-full px-4 py-1.5 text-sm font-medium transition-colors", filter === p.v ? "bg-accent-500 text-on-accent" : "bg-white/10 text-white hover:bg-white/15")}>
              {p.label}
            </button>
          ))}
        </div>
      )}

      {filter === "local" ? <OfflinePage /> : (
        <>
          <h1 className="mb-4 text-2xl font-bold text-white">{user ? `${greeting()}, ${user.display_name}` : "Слушайте музыку в Lyra"}</h1>

          {!user && (
            <div className="mb-8 rounded-2xl bg-gradient-to-br from-accent2-700 via-accent2-800 to-accent-800 p-8 ring-1 ring-white/10">
              <h2 className="text-2xl font-bold text-white">Миллионы треков? Пока несколько десятков, но все свободные</h2>
              <p className="mt-2 max-w-xl text-white/80">Зарегистрируйтесь, чтобы получить персональные подборки, сохранять любимые треки, собирать плейлисты и подписываться на исполнителей.</p>
              <div className="mt-5 flex gap-3">
                <Link to="/register"><Button>Зарегистрироваться бесплатно</Button></Link>
                <Link to="/login"><Button variant="outline">Войти</Button></Link>
              </div>
            </div>
          )}

          {tiles.length > 0 && <div className="mb-8 grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-3">{tiles.slice(0, 6)}</div>}

          {home.isLoading && <Loading />}
          {home.error && <ErrorBox error={home.error} />}

          {madeForYou.length > 0 && (
            <Row title="Сделано для тебя" subtitle={user ? `Для ${user.display_name}` : undefined}>
              {madeForYou.slice(0, 20).map((t, i) => <TrackCardTile key={t.id} tracks={madeForYou} index={i} context="home:made-for-you" />)}
            </Row>
          )}

          {history.length > 0 && (
            <Row title="Недавно прослушанное">
              {history.slice(0, 20).map((t, i) => <TrackCardTile key={t.id} tracks={history} index={i} context="history" />)}
            </Row>
          )}

          {sections.length > 0 && (
            <Row title="Твои миксы">
              {sections.map((s) => (
                <Card key={s.id} to={`/mix/${s.id}`} title={s.title} subtitle={artistsLine(s.list)}
                  coverNode={<MixCover tracks={s.list} className="aspect-square w-full shadow-lg" />}
                  onPlay={() => play(s.list, 0, `home:${s.id}`)} />
              ))}
            </Row>
          )}

          {user && home.data && sections.length === 0 && (
            <Empty title="Подборки ещё готовятся">Послушайте несколько треков: рекомендации пересчитываются регулярно и учитывают, что вы слушаете и на кого подписаны.</Empty>
          )}

          {filter === "all" && (artists.data?.items.length ?? 0) > 0 && (
            <Row title="Исполнители">
              {artists.data!.items.map((a) => <Card key={a.id} to={`/artist/${a.id}`} cover={a.image_url} title={a.name} subtitle="Исполнитель" round />)}
            </Row>
          )}
        </>
      )}
    </div>
  );
}
