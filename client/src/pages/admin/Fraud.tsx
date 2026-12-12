// Антифрод: аккаунты с подозрительными прослушиваниями (отбракованы потоковой обработкой).
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router-dom";
import { Badge, Button, Empty, ErrorBox, Loading, PageHeader, Select } from "../../components/ui";
import { api } from "../../lib/api";
import { plays } from "../../lib/format";

interface Row { user_id: string; events: number; tracks: number; reasons: string[]; devices: string[]; last_ts: string }

const reasonName: Record<string, string> = {
  too_short: "меньше 30 секунд",
  too_many_plays: "больше 100 прослушиваний трека за день",
  shared_device: "одно устройство у многих аккаунтов",
  blocked_account: "аккаунт заблокирован",
};

export function AdminFraud() {
  const [days, setDays] = useState(7);
  const q = useQuery({ queryKey: ["fraud", days], queryFn: () => api<{ items: Row[] }>(`/v1/admin/fraud?days=${days}`) });
  const rows = (q.data?.items ?? []).filter((r) => r.reasons.some((x) => x !== "too_short"));
  return (
    <div className="pt-2">
      <PageHeader title="Подозрительная активность" subtitle="Отбракованные прослушивания не попадают в счётчики, статистику и роялти. Короткие прослушивания (<30 с) — норма и здесь не показаны.">
        <Select value={days} onChange={(e) => setDays(Number(e.target.value))}><option value={1}>Сутки</option><option value={7}>7 дней</option><option value={30}>30 дней</option></Select>
      </PageHeader>
      {q.isLoading && <Loading />}
      {q.error && <ErrorBox error={q.error} />}
      {!q.isLoading && rows.length === 0 && <Empty title="Подозрительной активности нет" />}
      <div className="space-y-2">
        {rows.map((r) => (
          <div key={r.user_id} className="flex flex-wrap items-center gap-4 rounded-lg bg-white/5 px-4 py-3">
            <div className="min-w-0 flex-1">
              <p className="font-mono text-sm text-white">{r.user_id}</p>
              <div className="mt-1 flex flex-wrap gap-1">{r.reasons.filter((x) => x !== "too_short").map((x) => <Badge key={x} tone="red">{reasonName[x] ?? x}</Badge>)}</div>
              <p className="mt-1 text-xs text-neutral-500">устройства: {r.devices.slice(0, 4).join(", ")}{r.devices.length > 4 ? ` и ещё ${r.devices.length - 4}` : ""} · последнее {new Date(r.last_ts).toLocaleString("ru-RU")}</p>
            </div>
            <span className="text-sm text-neutral-300">{plays(r.events)} событий · {r.tracks} треков</span>
            <Link to={`/admin/users?q=${r.user_id}`}><Button size="sm" variant="outline">Открыть аккаунт</Button></Link>
          </div>
        ))}
      </div>
    </div>
  );
}
