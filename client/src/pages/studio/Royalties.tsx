// Отчёты по роялти (И3): ежемесячно, со сверкой сырых событий с агрегатами.
import { useQuery } from "@tanstack/react-query";
import { CheckCircle2, Download, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Empty, ErrorBox, Input, Loading, PageHeader } from "../../components/ui";
import { api } from "../../lib/api";
import { useAuth } from "../../lib/auth";
import { money, plays } from "../../lib/format";

interface Line { track_id: string; title: string; artists: string; isrc: string; plan: string; plays: number; rate: number; amount: number }
interface Statement { id: string; label_name: string; month: string; currency: string; total_plays: number; total_amount: number; raw_plays: number; agg_plays: number; reconciled: boolean; lines: Line[] | null; generated_at: string }

function monthName(m: string) {
  const [y, mm] = m.split("-").map(Number);
  return new Date(y, mm - 1, 1).toLocaleDateString("ru-RU", { month: "long", year: "numeric" });
}

function toCSV(s: Statement) {
  const rows = [["ISRC", "Трек", "Исполнители", "Тариф", "Прослушивания", "Ставка", "Сумма"], ...(s.lines ?? []).map((l) => [l.isrc, l.title, l.artists, l.plan, l.plays, l.rate, l.amount.toFixed(2)])];
  const csv = rows.map((r) => r.map((c) => `"${String(c).replace(/"/g, '""')}"`).join(";")).join("\n");
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob(["﻿" + csv], { type: "text/csv" }));
  a.download = `royalty_${s.month}.csv`;
  a.click();
}

export function Royalties() {
  const user = useAuth((s) => s.user)!;
  const prev = new Date(); prev.setDate(1); prev.setMonth(prev.getMonth() - 1);
  const [month, setMonth] = useState(prev.toISOString().slice(0, 7));
  const list = useQuery({ queryKey: ["statements", user.label_id], queryFn: () => api<{ items: Statement[] }>(`/v1/labels/${user.label_id}/royalty-statements`).then((r) => r.items) });
  const one = useQuery({ queryKey: ["statement", user.label_id, month], queryFn: () => api<Statement>(`/v1/labels/${user.label_id}/royalty-statements?month=${month}`), retry: false });

  const s = one.data;
  return (
    <div className="max-w-5xl pt-2">
      <PageHeader title="Роялти" subtitle={`Отчёты для ${user.label_name}. Формируются 1-го числа за прошлый месяц; прослушивания проверяются по двум источникам.`}>
        <Input type="month" value={month} onChange={(e) => setMonth(e.target.value)} className="w-44" />
      </PageHeader>
      {one.isLoading && <Loading />}
      {one.error && <ErrorBox error={one.error} />}
      {s && (
        <div className="mb-10">
          <div className="mb-4 grid gap-4 sm:grid-cols-3">
            <div className="rounded-lg bg-white/5 p-5"><p className="text-sm text-neutral-400">К выплате за {monthName(s.month)}</p><p className="mt-1 text-3xl font-bold text-white">{money(s.total_amount, s.currency)}</p></div>
            <div className="rounded-lg bg-white/5 p-5"><p className="text-sm text-neutral-400">Засчитанные прослушивания</p><p className="mt-1 text-3xl font-bold text-white">{plays(s.total_plays)}</p></div>
            <div className="rounded-lg bg-white/5 p-5">
              <p className="text-sm text-neutral-400">Сверка</p>
              {s.reconciled
                ? <p className="mt-2 flex items-center gap-2 text-emerald-300"><CheckCircle2 className="h-5 w-5" />сходится</p>
                : <p className="mt-2 flex items-center gap-2 text-accent-300"><TriangleAlert className="h-5 w-5" />расхождение</p>}
              <p className="mt-1 text-xs text-neutral-500">сырые события: {plays(s.raw_plays)} · агрегаты: {plays(s.agg_plays)}</p>
            </div>
          </div>
          {(s.lines ?? []).length === 0 ? <Empty title="В этом месяце прослушиваний не было" /> : (
            <>
              <div className="mb-3 flex justify-end"><Button variant="secondary" size="sm" onClick={() => toCSV(s)}><Download className="h-4 w-4" />Скачать CSV</Button></div>
              <div className="overflow-x-auto rounded-lg ring-1 ring-white/10">
                <table className="w-full text-sm">
                  <thead className="bg-white/5 text-left text-xs uppercase text-neutral-400">
                    <tr><th className="px-4 py-2">Трек</th><th className="px-4 py-2">ISRC</th><th className="px-4 py-2">Тариф</th><th className="px-4 py-2 text-right">Прослушивания</th><th className="px-4 py-2 text-right">Ставка</th><th className="px-4 py-2 text-right">Сумма</th></tr>
                  </thead>
                  <tbody>
                    {s.lines!.map((l) => (
                      <tr key={`${l.track_id}-${l.plan}`} className="border-t border-white/5">
                        <td className="px-4 py-2"><p className="text-white">{l.title}</p><p className="text-xs text-neutral-500">{l.artists}</p></td>
                        <td className="px-4 py-2 font-mono text-xs text-neutral-400">{l.isrc}</td>
                        <td className="px-4 py-2"><Badge tone={l.plan === "premium" ? "amber" : "neutral"}>{l.plan}</Badge></td>
                        <td className="px-4 py-2 text-right tabular-nums">{plays(l.plays)}</td>
                        <td className="px-4 py-2 text-right tabular-nums text-neutral-400">{money(l.rate, s.currency)}</td>
                        <td className="px-4 py-2 text-right tabular-nums text-white">{money(l.amount, s.currency)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </div>
      )}
      <h2 className="mb-3 text-xl font-bold text-white">Все отчёты</h2>
      {list.data?.length === 0 && <p className="text-sm text-neutral-500">Отчётов пока нет.</p>}
      <div className="space-y-2">
        {list.data?.map((st) => (
          <button key={st.id} onClick={() => setMonth(st.month)} className="flex w-full cursor-pointer items-center gap-4 rounded-lg bg-white/5 px-4 py-3 text-left hover:bg-white/10">
            <span className="flex-1 capitalize text-white">{monthName(st.month)}</span>
            <span className="text-sm text-neutral-400">{plays(st.total_plays)} прослушиваний</span>
            <span className="w-32 text-right font-semibold text-white">{money(st.total_amount, st.currency)}</span>
            {st.reconciled ? <CheckCircle2 className="h-4 w-4 text-emerald-400" /> : <TriangleAlert className="h-4 w-4 text-accent-400" />}
          </button>
        ))}
      </div>
    </div>
  );
}
