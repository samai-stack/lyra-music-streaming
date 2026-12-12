import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { Button, Cover, Empty, Loading, PageHeader } from "../components/ui";
import { date, duration } from "../lib/format";
import { usePlayer } from "../lib/player";
import { desktop } from "../lib/platform";
import type { PlayableTrack } from "../lib/types";

export function OfflinePage() {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["offline"], queryFn: () => desktop!.offline.list(), enabled: !!desktop });
  const play = usePlayer((s) => s.playList);
  if (!desktop) {
    return (
      <div className="pt-2">
        <PageHeader title="Скачанное" />
        <Empty title="Скачивание работает в приложении Lyra">Установите десктоп-приложение: там треки можно скачать (Premium) и слушать без интернета. Файлы хранятся зашифрованными.</Empty>
      </div>
    );
  }
  if (q.isLoading) return <Loading />;
  const items = q.data ?? [];
  const tracks: PlayableTrack[] = items.map((m) => ({
    id: m.trackId, title: m.title, artists: m.artists.split(", ").map((name) => ({ id: "", name })),
    albumId: "", albumTitle: "", cover: m.cover, durationMs: m.durationMs,
  }));
  return (
    <div className="pt-2">
      <PageHeader title="Скачанное" subtitle="Эти треки играют без сети. Лицензии проверяются при каждом запуске." />
      {items.length === 0 && <Empty title="Скачанных треков нет">Откройте меню «…» у трека и выберите «Скачать для офлайна».</Empty>}
      <div className="space-y-1">
        {items.map((m, i) => (
          <div key={m.trackId} className="group flex items-center gap-4 rounded-md px-4 py-2 hover:bg-white/5" onDoubleClick={() => play(tracks, i, "offline")}>
            <Cover src={m.cover} alt={m.title} className="h-10 w-10" />
            <div className="min-w-0 flex-1"><p className="truncate text-white">{m.title}</p><p className="truncate text-sm text-neutral-400">{m.artists}</p></div>
            <span className="text-xs text-neutral-500">лицензия до {date(m.expiresAt)}</span>
            <span className="w-12 text-right text-sm text-neutral-400">{duration(m.durationMs)}</span>
            <Button variant="ghost" size="icon" onClick={async () => { await desktop!.offline.remove(m.trackId); qc.invalidateQueries({ queryKey: ["offline"] }); }} aria-label="Удалить"><Trash2 className="h-4 w-4" /></Button>
          </div>
        ))}
      </div>
    </div>
  );
}
