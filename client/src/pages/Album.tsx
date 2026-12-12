import { useQuery } from "@tanstack/react-query";
import { Link, useParams } from "react-router-dom";
import { PlayButton } from "../components/Cards";
import { TrackList } from "../components/TrackList";
import { Cover, ErrorBox, Loading } from "../components/ui";
import { api } from "../lib/api";
import { date, longDuration, plural, releaseType } from "../lib/format";
import { usePlayer } from "../lib/player";
import { fromTrack, type Album } from "../lib/types";

export function AlbumPage() {
  const { id } = useParams();
  const q = useQuery({ queryKey: ["album", id], queryFn: () => api<Album>(`/v1/albums/${id}`) });
  const play = usePlayer((s) => s.playList);
  if (q.isLoading) return <Loading />;
  if (q.error) return <ErrorBox error={q.error} />;
  const a = q.data!;
  const tracks = a.tracks.map(fromTrack);
  const year = a.release_date?.slice(0, 4);
  return (
    <div>
      <div className="-mx-6 mb-6 flex items-end gap-6 bg-gradient-to-b from-accent-900/40 to-transparent px-6 pb-6 pt-8">
        <Cover src={a.cover_url} alt={a.title} className="h-48 w-48 shrink-0 shadow-2xl" />
        <div className="min-w-0">
          <p className="text-sm font-medium text-white">{releaseType(a.type)}</p>
          <h1 className="my-2 text-4xl font-black text-white md:text-6xl">{a.title}</h1>
          <p className="text-sm text-neutral-300">
            <Link to={`/artist/${a.artist.id}`} className="font-bold text-white hover:underline">{a.artist.name}</Link>
            {" · "}{year}{" · "}{tracks.length} {plural(tracks.length, "трек", "трека", "треков")}, {longDuration(a.duration_ms)}
          </p>
        </div>
      </div>
      <div className="mb-6 flex items-center gap-6">
        <PlayButton onClick={() => play(tracks, 0, `album:${a.id}`)} />
      </div>
      <TrackList tracks={tracks} context={`album:${a.id}`} showCover={false} showAlbum={false} showPlays />
      <div className="mt-8 text-xs text-neutral-500">
        <p>{date(a.release_date)}</p>
        <p>© {year} {a.label_name}{a.genre ? ` · ${a.genre}` : ""}</p>
      </div>
    </div>
  );
}
