import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Maximize2, Pencil } from "lucide-react";
import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { PlayButton } from "../components/Cards";
import { ArtistLinks, LikeButton, TrackList } from "../components/TrackList";
import { Button, cn, Cover, ErrorBox, Loading, Textarea } from "../components/ui";
import { useAuth } from "../lib/auth";
import { currentLine, useLyrics, type Lyrics } from "../lib/lyrics";
import { toast, toastError } from "../lib/toast";
import { useUi } from "../lib/ui";
import { api } from "../lib/api";
import { duration, plays } from "../lib/format";
import { usePlayer } from "../lib/player";
import { useLiked } from "../lib/queries";
import { fromCard, fromTrack, type Track, type TrackCard } from "../lib/types";

/** Блок текста песни на странице трека; правообладатель может добавить или изменить текст. */
function LyricsSection({ trackId, isCurrent }: { trackId: string; isCurrent: boolean }) {
  const user = useAuth((s) => s.user);
  const lyrics = useLyrics(trackId);
  const setOpen = useUi((s) => s.setLyricsOpen);
  const qc = useQueryClient();
  const [edit, setEdit] = useState(false);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const canEdit = user?.role === "artist" || user?.role === "label" || user?.role === "admin";
  const l = lyrics.data;
  const cur = usePlayer((s) => (isCurrent ? currentLine(l, s.position) : -1));
  const toSource = (x: Lyrics) => x.lines.map((ln) => {
    if (ln.t_ms < 0) return ln.text;
    const m = Math.floor(ln.t_ms / 60000), s = Math.floor((ln.t_ms % 60000) / 1000), cs = Math.floor((ln.t_ms % 1000) / 10);
    return `[${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}.${String(cs).padStart(2, "0")}] ${ln.text}`;
  }).join("\n");
  const save = async () => {
    setBusy(true);
    try {
      const r = await api<Lyrics | undefined>(`/v1/tracks/${trackId}/lyrics`, { method: "PUT", body: { text } });
      qc.setQueryData(["lyrics", trackId], text.trim() ? r : null);
      toast(text.trim() ? "Текст сохранён" : "Текст удалён", "success");
      setEdit(false);
    } catch (e) { toastError(e); } finally { setBusy(false); }
  };
  if (!l && !canEdit) return null;
  return (
    <section className="mb-8 max-w-2xl">
      <div className="mb-3 flex items-center gap-3">
        <h2 className="text-xl font-bold text-white">Текст песни</h2>
        {l?.synced && <span className="rounded bg-accent-500/15 px-2 py-0.5 text-xs font-medium text-accent-300">синхронизирован</span>}
        <div className="ml-auto flex gap-1">
          {l && isCurrent && <Button variant="ghost" size="sm" onClick={() => setOpen(true)}><Maximize2 className="h-4 w-4" />На весь экран</Button>}
          {canEdit && !edit && <Button variant="ghost" size="sm" onClick={() => { setText(l ? toSource(l) : ""); setEdit(true); }}><Pencil className="h-4 w-4" />{l ? "Изменить" : "Добавить текст"}</Button>}
        </div>
      </div>
      {edit ? (
        <div className="space-y-3">
          <Textarea rows={12} value={text} onChange={(e) => setText(e.target.value)} className="font-mono text-[13px]"
            placeholder={"Обычный текст построчно или формат LRC с метками времени:\n[00:12.40] первая строка\n[00:16.10] вторая строка"} />
          <p className="text-xs text-neutral-500">С метками [мм:сс.xx] строка подсвечивается во время воспроизведения. Пустое поле удаляет текст. Добавляйте только текст, на который у вас есть права.</p>
          <div className="flex justify-end gap-2"><Button variant="ghost" onClick={() => setEdit(false)}>Отмена</Button><Button onClick={save} loading={busy}>Сохранить</Button></div>
        </div>
      ) : l ? (
        <div className="space-y-1">
          {l.lines.map((x, i) => (
            <p key={i} className={cn("text-lg font-bold leading-relaxed transition-colors", i === cur ? "text-accent-400" : l.synced && isCurrent && i < cur ? "text-white/40" : "text-white/80")}>{x.text || "♪"}</p>
          ))}
        </div>
      ) : (
        <p className="text-sm text-neutral-400">Текста пока нет. Как исполнитель или лейбл трека вы можете его добавить.</p>
      )}
    </section>
  );
}

export function TrackPage() {
  const { id } = useParams();
  const q = useQuery({ queryKey: ["track", id], queryFn: () => api<Track>(`/v1/tracks/${id}`) });
  const similar = useQuery({ queryKey: ["similar", id], queryFn: () => api<{ items: TrackCard[] }>(`/v1/tracks/${id}/similar`) });
  const liked = useLiked(id ? [id] : []);
  const play = usePlayer((s) => s.playList);
  const isCurrent = usePlayer((s) => s.queue[s.index]?.id === id);
  if (q.isLoading) return <Loading />;
  if (q.error) return <ErrorBox error={q.error} />;
  const t = fromTrack(q.data!);
  const sim = (similar.data?.items ?? []).map(fromCard);
  return (
    <div>
      <div className="-mx-6 -mt-5 mb-6 flex items-end gap-6 bg-gradient-to-b from-accent2-800/50 to-transparent px-6 pb-5 pt-6">
        <Cover src={t.cover} alt={t.title} className="h-36 w-36 shrink-0 rounded-lg shadow-2xl" />
        <div>
          <p className="text-sm font-medium text-white">Трек</p>
          <h1 className="my-1 text-3xl font-black text-white md:text-5xl">{t.title}</h1>
          <p className="text-sm text-neutral-300">
            <ArtistLinks artists={t.artists} className="font-bold text-white" />{" · "}
            <Link to={`/album/${t.albumId}`} className="hover:underline">{t.albumTitle}</Link>{" · "}{duration(t.durationMs)}{" · "}{plays(t.plays)} прослушиваний
          </p>
        </div>
      </div>
      <div className="mb-8 flex items-center gap-4">
        <PlayButton onClick={() => play([t, ...sim], 0, `track:${t.id}`)} />
        <LikeButton id={t.id} liked={liked.data?.[t.id]} className="[&_svg]:h-7 [&_svg]:w-7" />
      </div>
      {q.data!.available === false && <p className="mb-6 text-sm text-red-300">Этот трек недоступен в вашей стране.</p>}
      <LyricsSection trackId={t.id} isCurrent={isCurrent} />
      {sim.length > 0 && (
        <section>
          <h2 className="mb-3 text-2xl font-bold text-white">Похожие треки</h2>
          <TrackList tracks={sim} context={`similar:${t.id}`} />
        </section>
      )}
    </div>
  );
}
