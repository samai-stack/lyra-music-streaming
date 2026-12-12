// Модерация (А1) и управление треками (А2): прослушать до публикации, одобрить
// или отклонить релиз, задать территории, снять трек с публикации.
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { useShallow } from "zustand/react/shallow";
import { Ban, Check, Globe, Pause, Play, X } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Cover, Empty, ErrorBox, Field, Input, Loading, Modal, PageHeader, Tabs, Textarea } from "../../components/ui";
import { api } from "../../lib/api";
import { date, duration, releaseType } from "../../lib/format";
import { usePlayer } from "../../lib/player";
import { toast, toastError } from "../../lib/toast";
import { fromTrack, type Album, type Track } from "../../lib/types";

type Status = "pending" | "approved" | "published" | "rejected" | "removed";
interface Item extends Album { reject_reason?: string; submitted_at: string; moderated_at?: string; media_errors: string[] }

export function AdminModeration() {
  const qc = useQueryClient();
  const [status, setStatus] = useState<Status>("pending");
  const q = useInfiniteQuery({
    queryKey: ["moderation", status],
    queryFn: ({ pageParam }) => api<{ items: Item[]; next_cursor: string }>(`/v1/admin/moderation/releases?status=${status}&limit=20${pageParam ? `&cursor=${pageParam}` : ""}`),
    initialPageParam: "",
    getNextPageParam: (l) => l.next_cursor || undefined,
    refetchInterval: 15_000,
  });
  const [reject, setReject] = useState<Item | null>(null);
  const [reason, setReason] = useState("");
  const [terr, setTerr] = useState<Track | null>(null);
  const [countries, setCountries] = useState("");
  const [removing, setRemoving] = useState<Track | null>(null);
  const player = usePlayer(useShallow((s) => ({ queue: s.queue, index: s.index, playing: s.playing, toggle: s.toggle, playList: s.playList })));

  const refresh = () => qc.invalidateQueries({ queryKey: ["moderation"] });
  const decide = useMutation({
    mutationFn: ({ id, decision, reason }: { id: string; decision: "approve" | "reject"; reason?: string }) =>
      api(`/v1/admin/releases/${id}/decision`, { method: "POST", body: { decision, reason } }),
    onSuccess: (_d, v) => { toast(v.decision === "approve" ? "Релиз одобрен: выйдет в дату релиза" : "Релиз отклонён, автор увидит причину", "success"); setReject(null); setReason(""); refresh(); },
    onError: toastError,
  });
  const saveTerr = useMutation({
    mutationFn: () => api(`/v1/admin/tracks/${terr!.id}/territories`, { method: "PUT", body: { countries: countries.split(",").map((c) => c.trim().toUpperCase()).filter(Boolean) } }),
    onSuccess: () => { toast("Территории обновлены", "success"); setTerr(null); refresh(); },
    onError: toastError,
  });
  const removeTrack = useMutation({
    mutationFn: () => api(`/v1/admin/tracks/${removing!.id}`, { method: "DELETE", body: { reason } }),
    onSuccess: () => { toast("Трек снят с публикации и удалён из плейлистов", "success"); setRemoving(null); setReason(""); refresh(); },
    onError: toastError,
  });

  const items = q.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <div className="pt-2">
      <PageHeader title="Модерация релизов" subtitle="Прослушайте треки, проверьте метаданные и права. Одобренный релиз опубликуется в дату выхода." />
      <Tabs<Status> value={status} onChange={setStatus} items={[
        { value: "pending", label: "Ожидают" }, { value: "approved", label: "Одобрены" }, { value: "published", label: "Опубликованы" },
        { value: "rejected", label: "Отклонены" }, { value: "removed", label: "Сняты" },
      ]} />
      {q.isLoading && <Loading />}
      {q.error && <ErrorBox error={q.error} />}
      {!q.isLoading && items.length === 0 && <Empty title="Очередь пуста" />}
      <div className="space-y-4">
        {items.map((a) => {
          const tracks = a.tracks.map(fromTrack);
          return (
            <div key={a.id} className="rounded-xl bg-white/5 p-5">
              <div className="flex flex-wrap items-start gap-4">
                <Cover src={a.cover_url} alt={a.title} className="h-24 w-24" />
                <div className="min-w-0 flex-1">
                  <p className="text-xl font-bold text-white">{a.title}</p>
                  <p className="text-sm text-neutral-400">{releaseType(a.type)} · {a.artist.name} · {a.label_name} · {a.genre}</p>
                  <p className="text-sm text-neutral-400">Дата выхода: {date(a.release_date)} · отправлен {new Date(a.submitted_at).toLocaleString("ru-RU")}</p>
                  {a.reject_reason && <p className="mt-1 text-sm text-red-300">Причина отказа: {a.reject_reason}</p>}
                  {a.media_errors.map((e) => <p key={e} className="mt-1 text-sm text-accent-300">⚠ {e}</p>)}
                </div>
                {status === "pending" && (
                  <div className="flex gap-2">
                    <Button variant="danger" size="sm" onClick={() => setReject(a)}><X className="h-4 w-4" />Отклонить</Button>
                    <Button size="sm" onClick={() => decide.mutate({ id: a.id, decision: "approve" })} disabled={a.media_errors.length > 0} loading={decide.isPending}><Check className="h-4 w-4" />Одобрить</Button>
                  </div>
                )}
              </div>
              <div className="mt-4 divide-y divide-white/5">
                {a.tracks.map((t, i) => {
                  const active = player.queue[player.index]?.id === t.id;
                  return (
                    <div key={t.id} className="flex items-center gap-3 py-2 text-sm">
                      <button className="cursor-pointer rounded-full bg-white/10 p-1.5 text-white hover:bg-white/20 disabled:opacity-30" disabled={!t.media_ready}
                        onClick={() => (active ? player.toggle() : player.playList(tracks, i, `moderation:${a.id}`))} aria-label="Прослушать">
                        {active && player.playing ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
                      </button>
                      <span className="w-6 text-neutral-500">{t.position}</span>
                      <span className="flex-1 text-white">{t.title}{t.explicit && <Badge>E</Badge>}<span className="ml-2 text-neutral-500">{t.artists.map((x) => x.name).join(", ")}</span></span>
                      <span className="font-mono text-xs text-neutral-500">{t.isrc}</span>
                      <span className="text-xs text-neutral-400">{t.countries?.length ? t.countries.join(", ") : "все страны"}</span>
                      <span className="w-12 text-right text-neutral-400">{duration(t.duration_ms)}</span>
                      <Button variant="ghost" size="sm" onClick={() => { setTerr(t); setCountries((t.countries ?? []).join(", ")); }}><Globe className="h-4 w-4" /></Button>
                      {status === "published" && <Button variant="ghost" size="sm" onClick={() => setRemoving(t)}><Ban className="h-4 w-4 text-red-400" /></Button>}
                    </div>
                  );
                })}
              </div>
            </div>
          );
        })}
      </div>
      {q.hasNextPage && <div className="mt-6 text-center"><Button variant="secondary" onClick={() => q.fetchNextPage()}>Ещё</Button></div>}

      <Modal open={!!reject} onClose={() => setReject(null)} title={`Отклонить «${reject?.title ?? ""}»`}>
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); decide.mutate({ id: reject!.id, decision: "reject", reason }); }}>
          <Field label="Причина" hint="её увидит исполнитель"><Textarea rows={3} value={reason} onChange={(e) => setReason(e.target.value)} required /></Field>
          <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={() => setReject(null)}>Отмена</Button><Button variant="danger" type="submit" loading={decide.isPending}>Отклонить</Button></div>
        </form>
      </Modal>
      <Modal open={!!terr} onClose={() => setTerr(null)} title={`Территории: «${terr?.title ?? ""}»`}>
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); saveTerr.mutate(); }}>
          <Field label="Коды стран через запятую" hint="пусто — доступен везде"><Input value={countries} onChange={(e) => setCountries(e.target.value)} placeholder="KZ, UZ, KG" /></Field>
          <p className="text-xs text-neutral-500">Слушатели из других стран получат «недоступно в вашей стране», плеер перейдёт к следующему треку.</p>
          <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={() => setTerr(null)}>Отмена</Button><Button type="submit" loading={saveTerr.isPending}>Сохранить</Button></div>
        </form>
      </Modal>
      <Modal open={!!removing} onClose={() => setRemoving(null)} title={`Снять с публикации «${removing?.title ?? ""}»`}>
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); removeTrack.mutate(); }}>
          <Field label="Причина" hint="жалоба правообладателя, нарушение правил…"><Textarea rows={3} value={reason} onChange={(e) => setReason(e.target.value)} required /></Field>
          <p className="text-xs text-neutral-500">Трек пропадёт из поиска, плейлистов и любимых, офлайн-копии удалятся при следующей проверке лицензий.</p>
          <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={() => setRemoving(null)}>Отмена</Button><Button variant="danger" type="submit" loading={removeTrack.isPending}>Снять</Button></div>
        </form>
      </Modal>
    </div>
  );
}
