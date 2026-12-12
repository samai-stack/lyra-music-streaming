import { useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { Card, Shelf } from "../components/Cards";
import { TrackList } from "../components/TrackList";
import { Empty, ErrorBox, Loading, Tabs } from "../components/ui";
import { api } from "../lib/api";
import { releaseType } from "../lib/format";
import type { PlayableTrack } from "../lib/types";

interface SearchTrack { id: string; title: string; artist_ids: string[]; artist_names: string[]; album_id: string; album_title: string; cover_url: string; duration_ms: number; explicit: boolean }
interface SearchAlbum { id: string; title: string; type: string; artist_name: string; cover_url: string; release_date: string }
interface SearchArtist { id: string; name: string; image_url: string }
interface SearchResp { query: string; variants: string[]; tracks?: SearchTrack[]; albums?: SearchAlbum[]; artists?: SearchArtist[] }

const toPlayable = (t: SearchTrack): PlayableTrack => ({
  id: t.id, title: t.title, artists: (t.artist_names ?? []).map((name, i) => ({ id: t.artist_ids?.[i] ?? "", name })),
  albumId: t.album_id, albumTitle: t.album_title, cover: t.cover_url, durationMs: t.duration_ms, explicit: t.explicit,
});

type Kind = "all" | "tracks" | "albums" | "artists";

export function SearchPage() {
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const kind = (params.get("type") as Kind) ?? "all";
  const genres = useQuery({ queryKey: ["genres"], queryFn: () => api<{ items: { name: string; albums: number }[] }>("/v1/genres") });
  // С1: поиск с опечатками, латиницей и в неправильной раскладке
  const res = useQuery({
    queryKey: ["search", q, kind],
    queryFn: () => api<SearchResp>(`/v1/search?q=${encodeURIComponent(q)}${kind !== "all" ? `&type=${kind}` : ""}&limit=${kind === "all" ? 12 : 50}`),
    enabled: q.length > 0,
  });

  if (!q) {
    const colors = ["from-rose-600", "from-sky-600", "from-emerald-600", "from-violet-600", "from-accent-600", "from-teal-600", "from-fuchsia-600", "from-accent2-600"];
    return (
      <div className="pt-2">
        <h1 className="mb-6 text-2xl font-bold text-white">Жанры</h1>
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5">
          {(genres.data?.items ?? []).map((g, i) => (
            <button key={g.name} onClick={() => setParams({ q: g.name })}
              className={`h-28 cursor-pointer overflow-hidden rounded-lg bg-gradient-to-br ${colors[i % colors.length]} to-neutral-900 p-4 text-left text-xl font-bold text-white hover:brightness-110`}>
              {g.name}<span className="block text-xs font-normal text-white/70">{g.albums} релизов</span>
            </button>
          ))}
        </div>
        {genres.data?.items.length === 0 && <Empty title="Каталог пока пуст">Загрузите музыку через кабинет исполнителя или запустите сид.</Empty>}
      </div>
    );
  }

  const d = res.data;
  const tracks = (d?.tracks ?? []).map(toPlayable);
  const nothing = d && tracks.length === 0 && !d.albums?.length && !d.artists?.length;
  return (
    <div className="pt-2">
      <Tabs<Kind> value={kind} onChange={(v) => setParams(v === "all" ? { q } : { q, type: v })}
        items={[{ value: "all", label: "Все" }, { value: "tracks", label: "Треки" }, { value: "albums", label: "Альбомы" }, { value: "artists", label: "Исполнители" }]} />
      {res.isLoading && <Loading />}
      {res.error && <ErrorBox error={res.error} />}
      {nothing && <Empty title={`Ничего не нашлось по запросу «${q}»`}>Проверьте написание или попробуйте другие слова. Мы уже искали варианты: {d.variants.join(", ")}.</Empty>}
      {tracks.length > 0 && (
        <section className="mb-8">
          <h2 className="mb-3 text-2xl font-bold text-white">Треки</h2>
          <TrackList tracks={kind === "all" ? tracks.slice(0, 6) : tracks} context={`search:${q}`} />
        </section>
      )}
      {(d?.artists?.length ?? 0) > 0 && (
        <Shelf title="Исполнители">
          {d!.artists!.map((a) => <Card key={a.id} to={`/artist/${a.id}`} cover={a.image_url} title={a.name} subtitle="Исполнитель" round />)}
        </Shelf>
      )}
      {(d?.albums?.length ?? 0) > 0 && (
        <Shelf title="Альбомы">
          {d!.albums!.map((a) => <Card key={a.id} to={`/album/${a.id}`} cover={a.cover_url} title={a.title} subtitle={`${releaseType(a.type)} · ${a.artist_name}`} />)}
        </Shelf>
      )}
    </div>
  );
}
