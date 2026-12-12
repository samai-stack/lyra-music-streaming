// Пользователи (А4): поиск, блокировка с причиной (действует сразу: шлюз сверяет
// токен со списком заблокированных) и разблокировка.
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Badge, Button, ErrorBox, Field, Input, Loading, Modal, PageHeader, Textarea } from "../../components/ui";
import { api } from "../../lib/api";
import { date } from "../../lib/format";
import { toast, toastError } from "../../lib/toast";
import type { User } from "../../lib/types";

const roleName = { listener: "слушатель", artist: "исполнитель", label: "лейбл", admin: "админ" };

export function AdminUsers() {
  const qc = useQueryClient();
  const [input, setInput] = useState(new URLSearchParams(location.hash.split("?")[1]).get("q") ?? "");
  const [search, setSearch] = useState(input);
  useEffect(() => { const t = setTimeout(() => setSearch(input), 300); return () => clearTimeout(t); }, [input]);
  const q = useInfiniteQuery({
    queryKey: ["admin-users", search],
    queryFn: ({ pageParam }) => api<{ items: User[]; next_cursor: string }>(`/v1/admin/users?limit=50&q=${encodeURIComponent(search)}${pageParam ? `&cursor=${encodeURIComponent(pageParam)}` : ""}`),
    initialPageParam: "",
    getNextPageParam: (l) => l.next_cursor || undefined,
  });
  const [blocking, setBlocking] = useState<User | null>(null);
  const [reason, setReason] = useState("");
  const done = () => qc.invalidateQueries({ queryKey: ["admin-users"] });
  const block = useMutation({
    mutationFn: () => api(`/v1/admin/users/${blocking!.id}/block`, { method: "POST", body: { reason } }),
    onSuccess: () => { toast("Аккаунт заблокирован", "success"); setBlocking(null); setReason(""); done(); },
    onError: toastError,
  });
  const unblock = useMutation({
    mutationFn: (id: string) => api(`/v1/admin/users/${id}/block`, { method: "DELETE" }),
    onSuccess: () => { toast("Аккаунт разблокирован", "success"); done(); },
    onError: toastError,
  });

  const items = q.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <div className="pt-2">
      <PageHeader title="Пользователи" />
      <Input value={input} onChange={(e) => setInput(e.target.value)} placeholder="Поиск по имени, email, телефону или id" className="mb-4 max-w-md" />
      {q.isLoading && <Loading />}
      {q.error && <ErrorBox error={q.error} />}
      <div className="overflow-x-auto rounded-lg ring-1 ring-white/10">
        <table className="w-full text-sm">
          <thead className="bg-white/5 text-left text-xs uppercase text-neutral-400">
            <tr><th className="px-4 py-2">Пользователь</th><th className="px-4 py-2">Роль</th><th className="px-4 py-2">Страна</th><th className="px-4 py-2">Регистрация</th><th className="px-4 py-2">Статус</th><th /></tr>
          </thead>
          <tbody>
            {items.map((u) => (
              <tr key={u.id} className="border-t border-white/5">
                <td className="px-4 py-2"><p className="text-white">{u.display_name}</p><p className="text-xs text-neutral-500">{u.email ?? u.phone} · {u.id}</p></td>
                <td className="px-4 py-2">{roleName[u.role]}{u.artist_name ? ` · ${u.artist_name}` : ""}{u.label_name && u.role === "label" ? ` · ${u.label_name}` : ""}</td>
                <td className="px-4 py-2">{u.country}</td>
                <td className="px-4 py-2 text-neutral-400">{date(u.created_at)}</td>
                <td className="px-4 py-2">{u.blocked ? <span title={u.blocked_reason}><Badge tone="red">заблокирован</Badge></span> : <Badge tone="green">активен</Badge>}</td>
                <td className="px-4 py-2 text-right">
                  {u.role !== "admin" && (u.blocked
                    ? <Button size="sm" variant="outline" onClick={() => unblock.mutate(u.id)}>Разблокировать</Button>
                    : <Button size="sm" variant="ghost" className="text-red-300" onClick={() => setBlocking(u)}>Заблокировать</Button>)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {q.hasNextPage && <div className="mt-4 text-center"><Button variant="secondary" onClick={() => q.fetchNextPage()}>Ещё</Button></div>}
      <Modal open={!!blocking} onClose={() => setBlocking(null)} title={`Заблокировать ${blocking?.display_name ?? ""}`}>
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); block.mutate(); }}>
          <Field label="Причина"><Textarea rows={3} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="накрутка прослушиваний, нарушение правил…" required /></Field>
          <p className="text-xs text-neutral-500">Все сессии прервутся сразу, новые прослушивания аккаунта не будут засчитываться.</p>
          <div className="flex justify-end gap-2"><Button type="button" variant="ghost" onClick={() => setBlocking(null)}>Отмена</Button><Button variant="danger" type="submit" loading={block.isPending}>Заблокировать</Button></div>
        </form>
      </Modal>
    </div>
  );
}
