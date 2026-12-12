import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Heart } from "lucide-react";
import { Link } from "react-router-dom";
import { Card, Shelf } from "../components/Cards";
import { TrackList } from "../components/TrackList";
import { Button, Empty, ErrorBox, Loading, PageHeader } from "../components/ui";
import { api } from "../lib/api";
import { longDuration, plural } from "../lib/format";
import { useMyPlaylists } from "../lib/queries";
import { fromCard, type PlayableTrack, type TrackCard } from "../lib/types";
import { ActionBar, CollectionHeader, useTrackView } from "../components/TrackTools";
import type { ReactNode } from "react";

interface LikesPage { items: { liked_at: string; track: TrackCard }[]; total: number; next_cursor: string }

export function LikedPage() {
  // курсорная пагинация (этап 8): следующая страница по next_cursor
  const q = useInfiniteQuery({
    queryKey: ["likes"],
    queryFn: ({ pageParam }) => api<LikesPage>(`/v1/me/likes?limit=50${pageParam ? `&cursor=${encodeURIComponent(pageParam)}` : ""}`),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
  });
  if (q.isLoading) return <Loading />;
  if (q.error) return <ErrorBox error={q.error} />;
  const tracks = q.data!.pages.flatMap((p) => p.items).filter((i) => i.track).map((i) => fromCard(i.track));
  const total = q.data!.pages[0]?.total ?? tracks.length;
  return <LikedView tracks={tracks} total={total} more={q.hasNextPage ? <div className="mt-6 text-center"><Button variant="secondary" onClick={() => q.fetchNextPage()} loading={q.isFetchingNextPage}>Показать ещё</Button></div> : null} />;
}

function LikedView({ tracks, total, more }: { tracks: PlayableTrack[]; total: number; more: ReactNode }) {
  const tv = useTrackView(tracks);
  const dur = tracks.reduce((s, t) => s + t.durationMs, 0);
  return (
    <div>
      <CollectionHeader
        cover={<div className="flex h-full w-full items-center justify-center rounded-lg bg-gradient-to-br from-accent2-600 to-accent-500"><Heart className="h-14 w-14 text-white" fill="white" /></div>}
        kind="Плейлист"
        title="Любимые треки"
        meta={<>{total} {plural(total, "трек", "трека", "треков")}{dur ? `, ${longDuration(dur)}` : ""}</>}
      />
      <ActionBar tracks={tv.tracks} context="liked" query={tv.query} setQuery={tv.setQuery} sort={tv.sort} setSort={tv.setSort} />
      {tracks.length === 0
        ? <Empty title="Здесь появятся треки, которые вам понравились">Нажмите на сердечко рядом с треком.</Empty>
        : tv.tracks.length === 0
          ? <p className="px-4 py-8 text-center text-sm text-neutral-400">Ничего не нашлось по запросу «{tv.query}»</p>
          : <TrackList tracks={tv.tracks} context="liked" sort={tv.sort} onSort={tv.onSort} />}
      {more}
    </div>
  );
}

export function LibraryPage() {
  const playlists = useMyPlaylists();
  const follows = useQuery({
    queryKey: ["follows"],
    queryFn: () => api<{ items: { artist_id: string; artist_name: string; followed_at: string }[] }>("/v1/me/follows"),
  });
  return (
    <div className="pt-2">
      <PageHeader title="Моя медиатека" />
      <Shelf title="Плейлисты">
        <Link to="/liked" className="col-span-2 flex flex-col justify-end rounded-lg bg-gradient-to-br from-indigo-700 to-sky-400 p-5">
          <p className="text-3xl font-bold text-white">Любимые треки</p>
          <p className="text-sm text-white/80">Все треки с сердечком</p>
        </Link>
        {(playlists.data ?? []).map((p) => <Card key={p.id} to={`/playlist/${p.id}`} cover={p.cover_url} title={p.title} subtitle={`${p.owner_name}${p.is_public ? "" : " · закрытый"}`} />)}
      </Shelf>
      <Shelf title="Вы подписаны">
        {(follows.data?.items ?? []).map((a) => <Card key={a.artist_id} to={`/artist/${a.artist_id}`} title={a.artist_name} subtitle="Исполнитель" round />)}
      </Shelf>
      {follows.data?.items.length === 0 && <Empty title="Вы пока ни на кого не подписаны">Подпишитесь на исполнителя на его странице: мы сообщим о новых релизах.</Empty>}
    </div>
  );
}
