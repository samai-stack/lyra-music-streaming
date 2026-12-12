// Страница микса из персональных подборок (раздел «Твои миксы» на главной).
import { useQuery } from "@tanstack/react-query";
import { useParams } from "react-router-dom";
import { TrackList } from "../components/TrackList";
import { ActionBar, CollectionHeader, useTrackView } from "../components/TrackTools";
import { Empty, ErrorBox, Loading } from "../components/ui";
import { useAuth } from "../lib/auth";
import { longDuration, plural } from "../lib/format";
import { fromCard } from "../lib/types";
import { homeQuery, MixCover } from "./Home";

export function MixPage() {
  const { id } = useParams();
  const user = useAuth((s) => s.user);
  const home = useQuery(homeQuery(user?.id));
  const section = home.data?.sections.find((s) => s.id === id);
  const tracks = (section?.tracks ?? []).map(fromCard);
  const tv = useTrackView(tracks);
  if (home.isLoading) return <Loading />;
  if (home.error) return <ErrorBox error={home.error} />;
  if (!section) return <Empty title="Микс не найден">Подборки обновляются регулярно — загляните на главную.</Empty>;
  const context = `home:${section.id}`;
  const dur = tracks.reduce((s, t) => s + t.durationMs, 0);
  return (
    <div>
      <CollectionHeader cover={<MixCover tracks={tracks} className="h-full w-full" />} kind="Микс" title={section.title}
        meta={<>Lyra для <span className="font-bold text-white">{user?.display_name}</span> · {tracks.length} {plural(tracks.length, "трек", "трека", "треков")}{dur ? `, ${longDuration(dur)}` : ""}</>} />
      <ActionBar tracks={tv.tracks} context={context} query={tv.query} setQuery={tv.setQuery} sort={tv.sort} setSort={tv.setSort} />
      <TrackList tracks={tv.tracks} context={context} sort={tv.sort} onSort={tv.onSort} />
    </div>
  );
}
