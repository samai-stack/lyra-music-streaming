// Подписка (С10): оплата через заглушку платёжного шлюза. Idempotency-Key создаётся
// один раз на попытку оплаты и повторяется при сбое сети — второго списания не будет.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check } from "lucide-react";
import { useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { Badge, Button, cn, ErrorBox, Loading, Modal, PageHeader } from "../components/ui";
import { api, ApiError, newKey, refreshTokens } from "../lib/api";
import { useAuth } from "../lib/auth";
import { date, money } from "../lib/format";
import { toast, toastError } from "../lib/toast";
import type { Plan, Subscription } from "../lib/types";

interface Payment { id: string; plan_id: string; amount: number; currency: string; status: string; kind: string; error?: string; created_at: string }

export function Plans() {
  const user = useAuth((s) => s.user);
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const qc = useQueryClient();
  const plans = useQuery({ queryKey: ["plans"], queryFn: () => api<{ items: Plan[] }>("/v1/plans").then((r) => r.items) });
  const mine = useQuery({ queryKey: ["my-sub"], queryFn: () => api<{ plan: string; subscription: Subscription | null }>("/v1/me/subscription"), enabled: !!user });
  const payments = useQuery({ queryKey: ["payments"], queryFn: () => api<{ items: Payment[] }>("/v1/me/subscription/payments").then((r) => r.items), enabled: !!user });
  const [checkout, setCheckout] = useState<{ plan: Plan; key: string } | null>(null);
  const [method, setMethod] = useState("mock_ok");

  const pay = useMutation({
    mutationFn: ({ plan, key }: { plan: Plan; key: string }) =>
      api<{ plan: string }>("/v1/subscriptions", { method: "POST", body: { plan_id: plan.id, payment_method: method }, idempotencyKey: key, retry: true }),
    onSuccess: async () => {
      // тариф зашит в access-токен: обновляем пару, чтобы Premium заработал сразу
      await refreshTokens();
      const me = await api<import("../lib/types").User>("/v1/me").catch(() => undefined);
      if (me) useAuth.setState({ user: me });
      setCheckout(null);
      toast("Подписка оформлена. Приятного прослушивания без рекламы!", "success");
      qc.invalidateQueries({ queryKey: ["my-sub"] });
      qc.invalidateQueries({ queryKey: ["payments"] });
    },
    onError: (e) => {
      if (e instanceof ApiError && e.status === 402) toast("Банк отклонил платёж. Попробуйте другой способ оплаты.", "error");
      else toastError(e);
      qc.invalidateQueries({ queryKey: ["payments"] });
    },
  });

  const cancel = useMutation({
    mutationFn: () => api("/v1/me/subscription", { method: "DELETE" }),
    onSuccess: () => { toast("Автопродление отключено. Premium действует до конца оплаченного периода."); qc.invalidateQueries({ queryKey: ["my-sub"] }); },
    onError: toastError,
  });

  if (plans.isLoading) return <Loading />;
  if (plans.error) return <ErrorBox error={plans.error} />;
  const sub = mine.data?.subscription;
  const currentPlan = sub?.plan_id ?? "free";

  return (
    <div className="pt-2">
      <PageHeader title={params.get("welcome") ? "Добро пожаловать в Lyra!" : "Подписка"} subtitle="Выберите тариф. Бесплатный остаётся с вами навсегда." />

      {sub && (
        <div className="mb-8 rounded-lg bg-white/5 p-5">
          <div className="flex flex-wrap items-center gap-3">
            <p className="text-lg font-bold text-white">{sub.plan_name}</p>
            <Badge tone={sub.grace_until ? "amber" : "green"}>{sub.grace_until ? "льготный период" : "активна"}</Badge>
            {sub.cancel_at_period_end && <Badge>автопродление выключено</Badge>}
          </div>
          <p className="mt-1 text-sm text-neutral-400">
            {sub.grace_until ? `Не удалось списать оплату. Доступ сохранится до ${date(sub.grace_until)}.` : `Оплачено до ${date(sub.current_period_end)}`}
          </p>
          {!sub.cancel_at_period_end && <Button className="mt-3" variant="outline" size="sm" onClick={() => cancel.mutate()} loading={cancel.isPending}>Отменить автопродление</Button>}
        </div>
      )}

      <div className="grid gap-4 md:grid-cols-3">
        {plans.data!.filter((p) => p.active).map((p) => {
          const current = p.id === currentPlan;
          return (
            <div key={p.id} className={cn("flex flex-col rounded-xl p-6 ring-1", p.tier === "premium" ? "bg-gradient-to-b from-accent-500/15 to-neutral-900 ring-accent-500/40" : "bg-neutral-900 ring-white/10")}>
              <p className="text-lg font-bold text-white">{p.name}</p>
              <p className="my-3 text-3xl font-black text-white">{p.price ? money(p.price, p.currency) : "0 ₸"}<span className="text-sm font-normal text-neutral-400">{p.period_days ? ` / ${p.period_days} дней` : ""}</span></p>
              <ul className="mb-6 flex-1 space-y-2">
                {p.features.map((f) => <li key={f} className="flex gap-2 text-sm text-neutral-300"><Check className="h-4 w-4 shrink-0 text-accent-400" />{f}</li>)}
              </ul>
              {current ? (
                <Button variant="secondary" disabled>Текущий тариф</Button>
              ) : p.tier === "premium" ? (
                <Button onClick={() => (user ? setCheckout({ plan: p, key: newKey() }) : navigate("/register"))}>Оформить</Button>
              ) : (
                <Button variant="outline" onClick={() => navigate("/")}>Слушать бесплатно</Button>
              )}
            </div>
          );
        })}
      </div>

      {(payments.data?.length ?? 0) > 0 && (
        <section className="mt-10">
          <h2 className="mb-3 text-xl font-bold text-white">История платежей</h2>
          <div className="overflow-hidden rounded-lg ring-1 ring-white/10">
            {payments.data!.map((p) => (
              <div key={p.id} className="flex items-center gap-4 border-b border-white/5 px-4 py-3 text-sm last:border-0">
                <span className="w-40 text-neutral-400">{new Date(p.created_at).toLocaleString("ru-RU")}</span>
                <span className="flex-1 text-white">{p.plan_id} · {p.kind === "renewal" ? "продление" : "оформление"}</span>
                <span className="text-white">{money(p.amount, p.currency)}</span>
                <Badge tone={p.status === "succeeded" ? "green" : "red"}>{p.status === "succeeded" ? "оплачено" : p.error ?? "отклонено"}</Badge>
              </div>
            ))}
          </div>
        </section>
      )}

      <Modal open={!!checkout} onClose={() => setCheckout(null)} title={`Оформление: ${checkout?.plan.name ?? ""}`}>
        {checkout && (
          <div className="flex flex-col gap-4">
            <p className="text-sm text-neutral-300">К оплате {money(checkout.plan.price, checkout.plan.currency)} за {checkout.plan.period_days} дней. Подписка продлевается автоматически, отменить можно в любой момент.</p>
            <div className="rounded-md bg-accent-500/10 p-3 text-xs text-accent-200">Учебный проект: настоящий платёжный шлюз не подключён, данные карты не запрашиваются. Выберите тестовый способ оплаты.</div>
            {[["mock_ok", "Тестовая карта: оплата пройдёт"], ["mock_decline", "Тестовая карта: банк откажет"]].map(([v, l]) => (
              <label key={v} className={cn("flex cursor-pointer items-center gap-3 rounded-md border p-3 text-sm", method === v ? "border-accent-500 text-white" : "border-white/10 text-neutral-300")}>
                <input type="radio" name="pm" checked={method === v} onChange={() => setMethod(v)} />{l}
              </label>
            ))}
            <p className="text-[11px] text-neutral-500">Ключ идемпотентности: {checkout.key}</p>
            <div className="flex justify-end gap-2">
              <Button variant="ghost" onClick={() => setCheckout(null)}>Отмена</Button>
              <Button loading={pay.isPending} onClick={() => pay.mutate(checkout)}>Оплатить</Button>
            </div>
          </div>
        )}
      </Modal>
    </div>
  );
}
