// Тарифы (А3), ручной запуск отчётов по роялти и пересчёта рекомендаций.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button, ErrorBox, Field, Input, Loading, PageHeader, Textarea } from "../../components/ui";
import { api } from "../../lib/api";
import { toast, toastError } from "../../lib/toast";
import type { Plan } from "../../lib/types";

function PlanForm({ plan }: { plan: Plan }) {
  const qc = useQueryClient();
  const [f, setF] = useState({ name: plan.name, price: String(plan.price), period_days: String(plan.period_days), features: plan.features.join("\n"), active: plan.active });
  const save = useMutation({
    mutationFn: () => api(`/v1/admin/plans/${plan.id}`, {
      method: "PUT",
      body: { name: f.name, price: Number(f.price), period_days: Number(f.period_days), features: f.features.split("\n").map((s) => s.trim()).filter(Boolean), active: f.active },
    }),
    onSuccess: () => { toast(`Тариф «${f.name}» сохранён`, "success"); qc.invalidateQueries({ queryKey: ["plans"] }); },
    onError: toastError,
  });
  return (
    <form className="rounded-xl bg-white/5 p-5" onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
      <p className="mb-3 font-mono text-xs text-neutral-500">{plan.id} · {plan.tier}</p>
      <div className="grid gap-3 sm:grid-cols-3">
        <Field label="Название"><Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
        <Field label={`Цена, ${plan.currency}`}><Input type="number" min={0} step="0.01" value={f.price} onChange={(e) => setF({ ...f, price: e.target.value })} disabled={plan.tier === "free"} /></Field>
        <Field label="Период, дней"><Input type="number" min={0} value={f.period_days} onChange={(e) => setF({ ...f, period_days: e.target.value })} disabled={plan.tier === "free"} /></Field>
      </div>
      <div className="mt-3"><Field label="Возможности" hint="по одной в строке"><Textarea rows={3} value={f.features} onChange={(e) => setF({ ...f, features: e.target.value })} /></Field></div>
      <div className="mt-3 flex items-center justify-between">
        <label className="flex items-center gap-2 text-sm text-neutral-300"><input type="checkbox" checked={f.active} onChange={(e) => setF({ ...f, active: e.target.checked })} />Доступен для оформления</label>
        <Button type="submit" size="sm" loading={save.isPending}>Сохранить</Button>
      </div>
      <p className="mt-2 text-xs text-neutral-500">Новая цена применяется к новым подпискам и следующим продлениям.</p>
    </form>
  );
}

export function AdminPlans() {
  const plans = useQuery({ queryKey: ["plans"], queryFn: () => api<{ items: Plan[] }>("/v1/plans").then((r) => r.items) });
  const prev = new Date(); prev.setDate(1); prev.setMonth(prev.getMonth() - 1);
  const [month, setMonth] = useState(prev.toISOString().slice(0, 7));
  const gen = useMutation({
    mutationFn: () => api<{ month: string; statements: number }>(`/v1/admin/royalties/generate?month=${month}`, { method: "POST" }),
    onSuccess: (r) => toast(`Отчёты за ${r.month}: сформировано ${r.statements}`, "success"),
    onError: toastError,
  });
  const recs = useMutation({
    mutationFn: () => api("/v1/admin/recommendations/rebuild", { method: "POST" }),
    onSuccess: () => toast("Пересчёт рекомендаций запущен", "success"),
    onError: toastError,
  });
  return (
    <div className="max-w-4xl pt-2">
      <PageHeader title="Тарифы" subtitle="Цены и состав тарифов. Ставки роялти: Premium 2 ₸, бесплатный 0,8 ₸ за засчитанное прослушивание." />
      {plans.isLoading && <Loading />}
      {plans.error && <ErrorBox error={plans.error} />}
      <div className="space-y-4">{plans.data?.map((p) => <PlanForm key={p.id} plan={p} />)}</div>
      <h2 className="mb-3 mt-10 text-xl font-bold text-white">Фоновые задачи</h2>
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="rounded-xl bg-white/5 p-5">
          <p className="font-semibold text-white">Отчёты по роялти</p>
          <p className="mb-3 text-sm text-neutral-400">Обычно формируются автоматически 1-го числа. Здесь можно пересчитать месяц вручную.</p>
          <div className="flex gap-2"><Input type="month" value={month} onChange={(e) => setMonth(e.target.value)} /><Button onClick={() => gen.mutate()} loading={gen.isPending}>Сформировать</Button></div>
        </div>
        <div className="rounded-xl bg-white/5 p-5">
          <p className="font-semibold text-white">Рекомендации</p>
          <p className="mb-3 text-sm text-neutral-400">Батч пересчитывает «Мой микс», похожие треки и новинки для всех слушателей.</p>
          <Button variant="secondary" onClick={() => recs.mutate()} loading={recs.isPending}>Пересчитать сейчас</Button>
        </div>
      </div>
    </div>
  );
}
