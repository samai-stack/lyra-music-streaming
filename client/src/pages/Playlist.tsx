// Плейлист (С6): перетаскивание треков, совместный просмотр с обновлением раз в 5 с,
// ссылка «поделиться». Порядок хранится дробными позициями: перемещение — одна
// операция move с after=entry_id соседа, остальные строки не переписываются.
import { closestCenter, DndContext, PointerSensor, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { arrayMove, SortableContext, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { GripVertical, Link2, Lock, Pencil, Trash2, Unlock } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { TrackList } from "../components/TrackList";
import { ActionBar, CollectionHeader, useTrackView } from "../components/TrackTools";
import { Button, Cover, Empty, ErrorBox, Field, Input, Loading, Modal, Textarea } from "../components/ui";
import { api } from "../lib/api";
import { useAuth } from "../lib/auth";
import { longDuration, plural } from "../lib/format";
import { toast, toastError } from "../lib/toast";
import { fromCard, type PlaylistPage as PP } from "../lib/types";

function SortableRow({ id, children }: { id: string; children: ReactNode }) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id });
  return (
    <div ref={setNodeRef} style={{ transform: CSS.Transform.toString(transform), transition }} className={`relative flex items-center ${isDragging ? "z-10 opacity-70" : ""}`}>
      <button className="absolute -left-5 cursor-grab p-1 text-neutral-600 hover:text-white active:cursor-grabbing" {...attributes} {...listeners} aria-label="Перетащить">
        <GripVertical className="h-4 w-4" />
      </button>
      <div className="flex-1">{children}</div>
    </div>
  );
}

function PlaylistView({ data, owner, queryKey }: { data: PP; owner: boolean; queryKey: unknown[] }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [edit, setEdit] = useState(false);
  const [form, setForm] = useState({ title: data.playlist.title, description: data.playlist.description });
  const p = data.playlist;
  const entries = data.tracks.filter((e) => e.track);
  const tracks = entries.map((e) => fromCard(e.track));
  const tv = useTrackView(tracks);
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }));

  const ops = useMutation({
    mutationFn: (o: object[]) => api(`/v1/playlists/${p.id}/tracks`, { method: "PATCH", body: { ops: o } }),
    onError: (e) => { toastError(e); qc.invalidateQueries({ queryKey }); },
    onSettled: () => qc.invalidateQueries({ queryKey }),
  });
  const patch = useMutation({
    mutationFn: (body: object) => api(`/v1/playlists/${p.id}`, { method: "PATCH", body }),
    onSuccess: () => { qc.invalidateQueries({ queryKey }); qc.invalidateQueries({ queryKey: ["my-playlists"] }); },
    onError: toastError,
  });

  const onDragEnd = (e: DragEndEvent) => {
    if (!e.over || e.active.id === e.over.id) return;
    const from = entries.findIndex((x) => x.entry_id === e.active.id);
    const to = entries.findIndex((x) => x.entry_id === e.over!.id);
    const moved = arrayMove(entries, from, to);
    const after = to === 0 ? "" : moved[to - 1].entry_id;
    // оптимистично переставляем у себя, сервер подтвердит
    qc.setQueryData<PP>(queryKey, (old) => (old ? { ...old, tracks: moved } : old));
    ops.mutate([{ op: "move", entry_id: e.active.id, after }]);
  };

  const share = async () => {
    try {
      const r = await api<{ token: string; url: string }>(`/v1/playlists/${p.id}/share-link`, { method: "POST" });
      await navigator.clipboard.writeText(r.url).catch(() => undefined);
      toast(`Ссылка скопирована: ${r.url}`, "success");
    } catch (e) { toastError(e); }
  };
  const remove = async () => {
    if (!confirm(`Удалить плейлист «${p.title}»?`)) return;
    try {
      await api(`/v1/playlists/${p.id}`, { method: "DELETE" });
      await qc.invalidateQueries({ queryKey: ["my-playlists"] });
      navigate("/library");
    } catch (e) { toastError(e); }
  };
  const total = tracks.reduce((s, t) => s + t.durationMs, 0);
  const context = `playlist:${p.id}`;

  const canDrag = owner && tv.pristine;
  const list = (
    <TrackList
      tracks={tv.tracks}
      context={context}
      sort={tv.sort}
      onSort={tv.onSort}
      onRemove={owner ? (i) => ops.mutate([{ op: "remove", entry_id: entries[tv.view[i].i].entry_id }]) : undefined}
      rowWrapper={canDrag ? (i, row) => <SortableRow id={entries[i].entry_id}>{row}</SortableRow> : undefined}
    />
  );

  return (
    <div>
      <CollectionHeader
        cover={<Cover src={p.cover_url || tracks[0]?.cover} alt={p.title} className="h-full w-full rounded-lg" />}
        kind={p.is_public ? "Открытый плейлист" : <><Lock className="h-3 w-3" />Закрытый плейлист</>}
        title={p.title}
        description={p.description}
        meta={<>{p.owner_name && <><span className="font-bold text-white">{p.owner_name}</span> · </>}{tracks.length} {plural(tracks.length, "трек", "трека", "треков")}{total ? `, ${longDuration(total)}` : ""}</>}
      />
      <ActionBar tracks={tv.tracks} context={context} query={tv.query} setQuery={tv.setQuery} sort={tv.sort} setSort={tv.setSort}>
        <Button variant="ghost" size="icon" onClick={share} title="Поделиться" aria-label="Поделиться"><Link2 className="h-5 w-5" /></Button>
        {owner && (
          <>
            <Button variant="ghost" size="icon" onClick={() => setEdit(true)} title="Изменить" aria-label="Изменить"><Pencil className="h-5 w-5" /></Button>
            <Button variant="ghost" size="icon" onClick={() => patch.mutate({ is_public: !p.is_public })} title={p.is_public ? "Сделать закрытым" : "Сделать открытым"} aria-label={p.is_public ? "Сделать закрытым" : "Сделать открытым"}>
              {p.is_public ? <Lock className="h-5 w-5" /> : <Unlock className="h-5 w-5" />}
            </Button>
            <Button variant="ghost" size="icon" onClick={remove} title="Удалить" aria-label="Удалить плейлист"><Trash2 className="h-5 w-5" /></Button>
          </>
        )}
      </ActionBar>
      {tracks.length === 0 ? (
        <Empty title="В плейлисте пока нет треков">Добавляйте треки через меню «…» в любом списке: в поиске, на странице альбома или исполнителя.</Empty>
      ) : tv.tracks.length === 0 ? (
        <p className="px-4 py-8 text-center text-sm text-neutral-400">Ничего не нашлось по запросу «{tv.query}»</p>
      ) : canDrag ? (
        <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
          <SortableContext items={entries.map((e) => e.entry_id)} strategy={verticalListSortingStrategy}>
            <div className="pl-5">{list}</div>
          </SortableContext>
        </DndContext>
      ) : list}

      <Modal open={edit} onClose={() => setEdit(false)} title="Изменить плейлист">
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); patch.mutate(form); setEdit(false); }}>
          <Field label="Название"><Input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} required maxLength={100} /></Field>
          <Field label="Описание"><Textarea rows={3} value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} maxLength={300} /></Field>
          <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={() => setEdit(false)}>Отмена</Button><Button type="submit">Сохранить</Button></div>
        </form>
      </Modal>
    </div>
  );
}

export function PlaylistPage() {
  const { id } = useParams();
  const user = useAuth((s) => s.user);
  const key = ["playlist", id];
  // изменения соавторов и других вкладок видны не позже чем через 5 секунд
  const q = useQuery({ queryKey: key, queryFn: () => api<PP>(`/v1/playlists/${id}?limit=500`), refetchInterval: 5000 });
  if (q.isLoading) return <Loading />;
  if (q.error) return <ErrorBox error={q.error} />;
  return <PlaylistView data={q.data!} owner={q.data!.playlist.owner_id === user?.id} queryKey={key} />;
}

export function SharedPlaylist() {
  const { token } = useParams();
  const key = ["shared", token];
  const q = useQuery({ queryKey: key, queryFn: () => api<PP>(`/v1/shared/${token}?limit=500`), refetchInterval: 5000 });
  if (q.isLoading) return <Loading />;
  if (q.error) return <ErrorBox error={q.error} />;
  return <PlaylistView data={q.data!} owner={false} queryKey={key} />;
}
