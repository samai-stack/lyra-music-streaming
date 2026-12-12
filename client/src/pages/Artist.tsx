import { useQuery } from "@tanstack/react-query";
import { useParams } from "react-router-dom";
import { Card, PlayButton, Shelf } from "../components/Cards";
import { TrackList } from "../components/TrackList";
import { Button, Cover, ErrorBox, Loading } from "../components/ui";
import { api } from "../lib/api";
import { useAuth } from "../lib/auth";
import { plays, releaseType } from "../lib/format";
import { usePlayer } from "../lib/player";
import { useFollowing, useToggleFollow } from "../lib/queries";
import { fromCard, fromTrack, type ArtistPage as Artist, type TrackCard } from "../lib/types";

export function ArtistPage() {
  const { id } = useParams();
  const user = useAuth((s) => s.user);
  const q = useQuery({ queryKey: ["artist", id], queryFn: () => api<Artist>(`/v1/artists/${id}`) });
  const following = useFollowing(id);
  const toggle = useToggleFollow();
  const play = usePlayer((s) => s.playList);
  const top = q.data?.top_tracks[0]?.id;
  const similar = useQuery({
    queryKey: ["similar", top],
    queryFn: () => api<{ items: TrackCard[] }>(`/v1/tracks/${top}/similar`),
    enabled: !!top,
  });

  if (q.isLoading) return <Loading />;
  if (q.error) return <ErrorBox error={q.error} />;
  const a = q.data!;
  const tracks = a.top_tracks.map(fromTrack);
  const sim = (similar.data?.items ?? []).filter((t) => !t.artist_ids?.includes(a.id)).map(fromCard);
  return (
    <div>
      <div className="-mx-6 mb-6 flex items-end gap-6 bg-gradient-to-b from-sky-900/40 to-transparent px-6 pb-6 pt-10">
        <Cover src={a.image_url} alt={a.name} round className="h-44 w-44 shrink-0 shadow-2xl" />
        <div>
          <p className="text-sm font-medium text-white">Исполнитель</p>
          <h1 className="my-2 text-5xl font-black text-white md:text-7xl">{a.name}</h1>
          <p className="text-sm text-neutral-300">{plays(a.plays)} прослушиваний</p>
        </div>
      </div>
      <div className="mb-6 flex items-center gap-4">
        {tracks.length > 0 && <PlayButton onClick={() => play(tracks, 0, `artist:${a.id}`)} />}
        {user && (
          <Button variant="outline" size="sm" loading={toggle.isPending}
            onClick={() => toggle.mutate({ id: a.id, name: a.name, following: !!following.data })}>
            {following.data ? "Вы подписаны" : "Подписаться"}
          </Button>
        )}
      </div>
      {tracks.length > 0 && (
        <section className="mb-8">
          <h2 className="mb-3 text-2xl font-bold text-white">Популярные треки</h2>
          <TrackList tracks={tracks} context={`artist:${a.id}`} showPlays showAlbum={false} />
        </section>
      )}
      {a.albums.length > 0 && (
        <Shelf title="Дискография">
          {a.albums.map((al) => <Card key={al.id} to={`/album/${al.id}`} cover={al.cover_url} title={al.title} subtitle={`${al.release_date?.slice(0, 4)} · ${releaseType(al.type)}`} />)}
        </Shelf>
      )}
      {sim.length > 0 && (
        <section className="mb-8">
          <h2 className="mb-3 text-2xl font-bold text-white">Похоже на {a.name}</h2>
          <TrackList tracks={sim.slice(0, 8)} context={`similar:${a.id}`} />
        </section>
      )}
      {a.bio && (
        <section className="max-w-3xl rounded-lg bg-white/5 p-6">
          <h2 className="mb-2 text-xl font-bold text-white">Об исполнителе</h2>
          <p className="whitespace-pre-line text-neutral-300">{a.bio}</p>
        </section>
      )}
    </div>
  );
}
