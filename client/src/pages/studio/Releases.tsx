import { useMutation, useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Badge, Button, Cover, Empty, ErrorBox, Field, Input, Loading, Modal, PageHeader, Select } from "../../components/ui";
import { api, newKey } from "../../lib/api";
import { useAuth } from "../../lib/auth";
import { date, releaseType } from "../../lib/format";
import { toastError } from "../../lib/toast";
import type { Release } from "../../lib/types";

export const statusBadge: Record<Release["status"], { text: string; tone: "neutral" | "amber" | "green" | "red" | "blue" }> = {
  draft: { text: "черновик", tone: "neutral" },
  moderation: { text: "на модерации", tone: "amber" },
  approved: { text: "одобрен, ждёт даты выхода", tone: "blue" },
  rejected: { text: "отклонён", tone: "red" },
  published: { text: "опубликован", tone: "green" },
};

export const genres = ["Электроника", "Эмбиент", "Поп", "Рок", "Хип-хоп", "Рэп", "Джаз", "Классика", "Фолк", "Лоу-фай", "Саундтрек"];

export function Releases() {
  const user = useAuth((s) => s.user)!;
  const navigate = useNavigate();
  const q = useQuery({ queryKey: ["releases"], queryFn: () => api<{ items: Release[] }>("/v1/releases?limit=100").then((r) => r.items) });
  const [open, setOpen] = useState(false);
  const tomorrow = new Date(Date.now() + 86400_000).toISOString().slice(0, 10);
  const [f, setF] = useState({ title: "", type: "single", release_date: tomorrow, genre: genres[0], artist_name: "" });
  // ключ создаётся при открытии формы: двойной клик по «Создать» не создаст два черновика
  const [key, setKey] = useState(newKey());
  const create = useMutation({
    mutationFn: () => api<Release>("/v1/releases", { method: "POST", body: { ...f, tracks: [] }, idempotencyKey: key }),
    onSuccess: (r) => navigate(`/studio/releases/${r.id}`),
    onError: toastError,
  });

  return (
    <div className="pt-2">
      <PageHeader title="Релизы" subtitle="Загрузите аудио и обложку, укажите дату выхода и отправьте на модерацию. Релиз появится в каталоге в полночь даты выхода.">
        <Button onClick={() => { setKey(newKey()); setOpen(true); }}><Plus className="h-4 w-4" />Новый релиз</Button>
      </PageHeader>
      {q.isLoading && <Loading />}
      {q.error && <ErrorBox error={q.error} />}
      {q.data?.length === 0 && <Empty title="Релизов пока нет">Создайте первый: сингл, EP или альбом.</Empty>}
      <div className="space-y-2">
        {q.data?.map((r) => (
          <Link key={r.id} to={`/studio/releases/${r.id}`} className="flex items-center gap-4 rounded-lg bg-white/5 p-3 hover:bg-white/10">
            <Cover src={r.cover_url} alt={r.title} className="h-14 w-14" />
            <div className="min-w-0 flex-1">
              <p className="truncate font-semibold text-white">{r.title}</p>
              <p className="text-sm text-neutral-400">{releaseType(r.type)} · {r.artist_name} · выход {date(r.release_date)} · треков: {r.tracks.length}</p>
              {r.status === "rejected" && r.reject_reason && <p className="text-sm text-red-300">Причина: {r.reject_reason}</p>}
            </div>
            <Badge tone={statusBadge[r.status].tone}>{statusBadge[r.status].text}</Badge>
          </Link>
        ))}
      </div>

      <Modal open={open} onClose={() => setOpen(false)} title="Новый релиз">
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); create.mutate(); }}>
          <Field label="Название"><Input value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} required /></Field>
          {user.role === "label" && <Field label="Исполнитель"><Input value={f.artist_name} onChange={(e) => setF({ ...f, artist_name: e.target.value })} required /></Field>}
          <div className="grid grid-cols-2 gap-3">
            <Field label="Тип">
              <Select value={f.type} onChange={(e) => setF({ ...f, type: e.target.value })} className="w-full">
                <option value="single">Сингл</option><option value="ep">EP</option><option value="album">Альбом</option>
              </Select>
            </Field>
            <Field label="Жанр">
              <Select value={f.genre} onChange={(e) => setF({ ...f, genre: e.target.value })} className="w-full">{genres.map((g) => <option key={g}>{g}</option>)}</Select>
            </Field>
          </div>
          <Field label="Дата выхода" hint="публикация в 00:00 по Алматы"><Input type="date" value={f.release_date} onChange={(e) => setF({ ...f, release_date: e.target.value })} required /></Field>
          <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={() => setOpen(false)}>Отмена</Button><Button type="submit" loading={create.isPending}>Создать</Button></div>
        </form>
      </Modal>
    </div>
  );
}
