// Мастер релиза (И1): метаданные → треки → загрузка аудио и обложки напрямую в
// хранилище по presigned-ссылке → отправка на модерацию. Перекодирование в HLS
// идёт в фоне, статус каждого трека обновляется сам.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, CheckCircle2, FileText, ImagePlus, Loader2, Plus, Send, Trash2, Upload, XCircle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { Badge, Button, Cover, ErrorBox, Field, Input, Loading, Modal, PageHeader, Select, Textarea } from "../../components/ui";
import { api, ApiError } from "../../lib/api";
import { useLyrics, type Lyrics } from "../../lib/lyrics";
import { date, duration, releaseType } from "../../lib/format";
import { toast, toastError } from "../../lib/toast";
import type { Release, ReleaseTrack } from "../../lib/types";
import { genres, statusBadge } from "./Releases";

interface Draft { track_id?: string; title: string; isrc: string; explicit: boolean; countries: string; feat: string }

const toDraft = (t: ReleaseTrack): Draft => ({ track_id: t.track_id, title: t.title, isrc: t.isrc, explicit: t.explicit, countries: t.countries.join(", "), feat: t.feat.join(", ") });
const list = (s: string) => s.split(",").map((x) => x.trim()).filter(Boolean);
const toIn = (d: Draft) => ({ track_id: d.track_id, title: d.title, isrc: d.isrc, explicit: d.explicit, countries: list(d.countries).map((c) => c.toUpperCase()), feat: list(d.feat) });

/** PUT файла по presigned-ссылке с прогрессом. */
function putFile(url: string, file: File, onProgress: (p: number) => void): Promise<void> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest();
    x.open("PUT", url);
    x.upload.onprogress = (e) => e.lengthComputable && onProgress(Math.round((e.loaded / e.total) * 100));
    x.onload = () => (x.status < 300 ? resolve() : reject(new Error(`Хранилище ответило ${x.status}`)));
    x.onerror = () => reject(new Error("Сбой сети при загрузке файла"));
    x.send(file);
  });
}

function MediaStatus({ t, progress }: { t?: ReleaseTrack; progress?: number }) {
  if (progress !== undefined && progress < 100) return <span className="text-xs text-sky-300">загрузка {progress}%</span>;
  if (!t || t.media_status === "none") return <span className="text-xs text-neutral-500">нет аудио</span>;
  if (t.media_status === "uploaded") return <span className="flex items-center gap-1 text-xs text-accent-300"><Loader2 className="h-3 w-3 animate-spin" />перекодируется</span>;
  if (t.media_status === "ready") return <span className="flex items-center gap-1 text-xs text-emerald-300"><CheckCircle2 className="h-3 w-3" />готово · {duration(t.duration_ms ?? 0)}</span>;
  return <span className="flex items-center gap-1 text-xs text-red-300" title={t.media_error}><XCircle className="h-3 w-3" />ошибка: {t.media_error}</span>;
}

/** Текст из ответа API обратно в LRC, чтобы его можно было править. */
function toLrc(l: Lyrics): string {
  if (!l.synced) return l.lines.map((x) => x.text).join("\n");
  const ts = (ms: number) => {
    const m = Math.floor(ms / 60000), s = Math.floor((ms % 60000) / 1000), cs = Math.floor((ms % 1000) / 10);
    return `[${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}.${String(cs).padStart(2, "0")}]`;
  };
  return l.lines.map((x) => (x.t_ms >= 0 ? ts(x.t_ms) + " " : "") + x.text).join("\n");
}

/** Окно «Текст песни»: обычный текст или LRC с метками [мм:сс.xx] для подсветки строк. */
function LyricsDialog({ trackId, title, onClose }: { trackId: string; title: string; onClose(): void }) {
  const qc = useQueryClient();
  const cur = useLyrics(trackId);
  const [text, setText] = useState<string>();
  useEffect(() => { if (text === undefined && !cur.isLoading) setText(cur.data ? toLrc(cur.data) : ""); }, [cur.isLoading, cur.data, text]);
  const save = useMutation({
    mutationFn: () => api<Lyrics | undefined>(`/v1/tracks/${trackId}/lyrics`, { method: "PUT", body: { text: text ?? "" } }),
    onSuccess: (r) => {
      qc.setQueryData(["lyrics", trackId], r ?? null);
      toast(text?.trim() ? (r?.synced ? "Текст сохранён, строки будут подсвечиваться" : "Текст сохранён") : "Текст удалён", "success");
      onClose();
    },
    onError: (e) => {
      if (e instanceof ApiError && e.status === 404) toast("Трек ещё не в каталоге: текст можно добавить после модерации", "error");
      else toastError(e);
    },
  });
  return (
    <Modal open onClose={onClose} title={`Текст песни · ${title}`}>
      <p className="mb-2 text-xs text-neutral-400">
        Обычный текст или LRC: метка времени перед строкой, например <code>[00:12.50] Первая строка</code>. С метками слушатель увидит, какая строка звучит сейчас.
      </p>
      {text === undefined ? <Loading /> : (
        <Textarea value={text} onChange={(e) => setText(e.target.value)} rows={14} className="w-full font-mono text-sm" placeholder={"[00:05.00] Первая строка\n[00:09.20] Вторая строка"} />
      )}
      <div className="mt-4 flex justify-end gap-3">
        <Button variant="ghost" onClick={onClose}>Отмена</Button>
        <Button onClick={() => save.mutate()} loading={save.isPending} disabled={text === undefined}>Сохранить</Button>
      </div>
    </Modal>
  );
}

export function ReleaseEditor() {
  const { id } = useParams();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const key = ["release", id];
  const q = useQuery({
    queryKey: key,
    queryFn: () => api<Release>(`/v1/releases/${id}`),
    // пока что-то перекодируется — опрашиваем статус
    refetchInterval: (query) => (query.state.data?.tracks.some((t) => t.media_status === "uploaded") ? 3000 : false),
  });
  const [meta, setMeta] = useState({ title: "", type: "single", release_date: "", genre: "" });
  const [tracks, setTracks] = useState<Draft[]>([]);
  const [progress, setProgress] = useState<Record<string, number>>({});
  const [coverProgress, setCoverProgress] = useState<number>();
  const [lyricsFor, setLyricsFor] = useState<{ id: string; title: string }>();
  const loaded = useRef(false);

  useEffect(() => {
    if (!q.data || loaded.current) return;
    loaded.current = true;
    setMeta({ title: q.data.title, type: q.data.type, release_date: q.data.release_date.slice(0, 10), genre: q.data.genre });
    setTracks(q.data.tracks.map(toDraft));
  }, [q.data]);

  const save = useMutation({
    mutationFn: (t: Draft[] = tracks) => api<Release>(`/v1/releases/${id}`, { method: "PATCH", body: { ...meta, tracks: t.map(toIn) } }),
    onSuccess: (r) => { qc.setQueryData(key, r); setTracks(r.tracks.map(toDraft)); },
    onError: toastError,
  });
  const submit = useMutation({
    mutationFn: async () => { await save.mutateAsync(tracks); return api<Release>(`/v1/releases/${id}/submit`, { method: "POST" }); },
    onSuccess: (r) => { qc.setQueryData(key, r); toast("Релиз отправлен на модерацию", "success"); },
    onError: toastError,
  });
  const del = useMutation({
    mutationFn: () => api(`/v1/releases/${id}`, { method: "DELETE" }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ["releases"] }); navigate("/studio/releases"); },
    onError: toastError,
  });

  if (q.isLoading) return <Loading />;
  if (q.error) return <ErrorBox error={q.error} />;
  const r = q.data!;
  const editable = r.status === "draft" || r.status === "rejected";
  const byId = new Map(r.tracks.map((t) => [t.track_id, t]));

  const uploadAudio = async (i: number, file: File) => {
    try {
      let trackId = tracks[i].track_id;
      if (!trackId) {
        // новый трек сначала сохраняем, чтобы у него появился id
        const saved = await save.mutateAsync(tracks);
        trackId = saved.tracks[i]?.track_id;
        if (!trackId) throw new Error("Не удалось сохранить трек");
      }
      const u = await api<{ upload_url: string }>(`/v1/releases/${id}/files`, { method: "POST", body: { kind: "audio", track_id: trackId, filename: file.name } });
      await putFile(u.upload_url, file, (p) => setProgress((s) => ({ ...s, [trackId!]: p })));
      // основной путь — уведомление хранилища через брокер; complete — подстраховка
      await api(`/v1/releases/${id}/files/complete`, { method: "POST", body: { track_id: trackId } }).catch(() => undefined);
      toast(`«${file.name}» загружен, начато перекодирование`, "success");
      qc.invalidateQueries({ queryKey: key });
    } catch (e) { toastError(e); }
  };
  const uploadCover = async (file: File) => {
    try {
      const u = await api<{ upload_url: string }>(`/v1/releases/${id}/files`, { method: "POST", body: { kind: "cover", filename: file.name } });
      await putFile(u.upload_url, file, setCoverProgress);
      setTimeout(() => qc.invalidateQueries({ queryKey: key }), 1500);
      toast("Обложка загружена", "success");
    } catch (e) { toastError(e); } finally { setCoverProgress(undefined); }
  };
  const setT = (i: number, patch: Partial<Draft>) => setTracks(tracks.map((t, j) => (j === i ? { ...t, ...patch } : t)));
  const move = (i: number, d: -1 | 1) => {
    const n = [...tracks];
    [n[i], n[i + d]] = [n[i + d], n[i]];
    setTracks(n);
  };

  return (
    <div className="max-w-5xl pt-2">
      <Link to="/studio/releases" className="text-sm text-neutral-400 hover:text-white">← Все релизы</Link>
      <PageHeader title={r.title} subtitle={<>{releaseType(r.type)} · {r.artist_name} · {r.label_name} · выход {date(r.release_date)}</>}>
        <Badge tone={statusBadge[r.status].tone}>{statusBadge[r.status].text}</Badge>
      </PageHeader>
      {r.status === "rejected" && r.reject_reason && <div className="mb-6"><ErrorBox error={`Модератор отклонил релиз: ${r.reject_reason}. Исправьте и отправьте снова.`} /></div>}
      {r.status === "moderation" && <p className="mb-6 rounded-md bg-accent-500/10 p-3 text-sm text-accent-200">Релиз на модерации. Обычно проверка занимает до суток.</p>}
      {r.status === "approved" && <p className="mb-6 rounded-md bg-sky-500/10 p-3 text-sm text-sky-200">Релиз одобрен и выйдет {date(r.release_date)} в 00:00. Подписчики получат уведомление.</p>}

      <div className="mb-8 grid gap-6 md:grid-cols-[200px_1fr]">
        <div>
          <Cover src={r.cover_url} alt={r.title} className="aspect-square w-full" />
          {editable && (
            <label className="mt-2 flex cursor-pointer items-center justify-center gap-2 rounded-md bg-white/10 py-2 text-sm text-white hover:bg-white/15">
              <ImagePlus className="h-4 w-4" />{coverProgress !== undefined ? `${coverProgress}%` : "Загрузить обложку"}
              <input type="file" accept="image/jpeg,image/png,image/webp" className="hidden" onChange={(e) => e.target.files?.[0] && uploadCover(e.target.files[0])} />
            </label>
          )}
          <p className="mt-1 text-xs text-neutral-500">Квадрат, JPG/PNG, от 1000×1000</p>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Название"><Input value={meta.title} disabled={!editable} onChange={(e) => setMeta({ ...meta, title: e.target.value })} /></Field>
          <Field label="Дата выхода"><Input type="date" value={meta.release_date} disabled={!editable} onChange={(e) => setMeta({ ...meta, release_date: e.target.value })} /></Field>
          <Field label="Тип">
            <Select value={meta.type} disabled={!editable} onChange={(e) => setMeta({ ...meta, type: e.target.value })} className="w-full">
              <option value="single">Сингл</option><option value="ep">EP</option><option value="album">Альбом</option>
            </Select>
          </Field>
          <Field label="Жанр">
            <Select value={meta.genre} disabled={!editable} onChange={(e) => setMeta({ ...meta, genre: e.target.value })} className="w-full">
              {[...new Set([meta.genre, ...genres])].filter(Boolean).map((g) => <option key={g}>{g}</option>)}
            </Select>
          </Field>
        </div>
      </div>

      <h2 className="mb-3 text-xl font-bold text-white">Треки</h2>
      <div className="space-y-3">
        {tracks.map((t, i) => {
          const server = t.track_id ? byId.get(t.track_id) : undefined;
          return (
            <div key={t.track_id ?? `new-${i}`} className="rounded-lg bg-white/5 p-4">
              <div className="mb-3 flex items-center gap-3">
                <span className="w-6 text-center font-bold text-neutral-400">{i + 1}</span>
                <Input value={t.title} disabled={!editable} onChange={(e) => setT(i, { title: e.target.value })} placeholder="Название трека" className="flex-1" />
                <MediaStatus t={server} progress={t.track_id ? progress[t.track_id] : undefined} />
                {t.track_id && (
                  <button type="button" onClick={() => setLyricsFor({ id: t.track_id!, title: t.title })}
                    className="flex items-center gap-1 rounded-full bg-white/10 px-3 py-1.5 text-xs font-semibold text-white hover:bg-white/15">
                    <FileText className="h-3.5 w-3.5" />Текст
                  </button>
                )}
                {editable && (
                  <>
                    <label className="flex cursor-pointer items-center gap-1 rounded-full bg-white/10 px-3 py-1.5 text-xs font-semibold text-white hover:bg-white/15">
                      <Upload className="h-3.5 w-3.5" />{server?.media_status === "ready" ? "Заменить" : "Аудио"}
                      <input type="file" accept="audio/*,.flac,.wav,.mp3,.ogg" className="hidden" onChange={(e) => e.target.files?.[0] && uploadAudio(i, e.target.files[0])} />
                    </label>
                    <Button variant="ghost" size="icon" disabled={i === 0} onClick={() => move(i, -1)} aria-label="Выше"><ArrowUp className="h-4 w-4" /></Button>
                    <Button variant="ghost" size="icon" disabled={i === tracks.length - 1} onClick={() => move(i, 1)} aria-label="Ниже"><ArrowDown className="h-4 w-4" /></Button>
                    <Button variant="ghost" size="icon" onClick={() => setTracks(tracks.filter((_, j) => j !== i))} aria-label="Удалить"><Trash2 className="h-4 w-4" /></Button>
                  </>
                )}
              </div>
              <div className="grid gap-3 pl-9 sm:grid-cols-[1fr_1fr_1fr_auto]">
                <Field label="ISRC" hint="пусто — присвоим"><Input value={t.isrc} disabled={!editable} onChange={(e) => setT(i, { isrc: e.target.value })} placeholder="KZLYR2600001" /></Field>
                <Field label="При участии"><Input value={t.feat} disabled={!editable} onChange={(e) => setT(i, { feat: e.target.value })} placeholder="через запятую" /></Field>
                <Field label="Страны" hint="пусто — везде"><Input value={t.countries} disabled={!editable} onChange={(e) => setT(i, { countries: e.target.value })} placeholder="KZ, RU" /></Field>
                <label className="flex items-end gap-2 pb-2 text-sm text-neutral-300"><input type="checkbox" checked={t.explicit} disabled={!editable} onChange={(e) => setT(i, { explicit: e.target.checked })} />Explicit</label>
              </div>
            </div>
          );
        })}
      </div>
      {editable && (
        <div className="mt-4 flex flex-wrap gap-3">
          <Button variant="secondary" onClick={() => setTracks([...tracks, { title: `Трек ${tracks.length + 1}`, isrc: "", explicit: false, countries: "", feat: "" }])}><Plus className="h-4 w-4" />Добавить трек</Button>
          <div className="flex-1" />
          <Button variant="ghost" onClick={() => confirm("Удалить черновик?") && del.mutate()}>Удалить</Button>
          <Button variant="outline" onClick={() => save.mutate(tracks)} loading={save.isPending && !submit.isPending}>Сохранить</Button>
          <Button onClick={() => submit.mutate()} loading={submit.isPending}><Send className="h-4 w-4" />Отправить на модерацию</Button>
        </div>
      )}
      {lyricsFor && <LyricsDialog trackId={lyricsFor.id} title={lyricsFor.title} onClose={() => setLyricsFor(undefined)} />}
    </div>
  );
}
