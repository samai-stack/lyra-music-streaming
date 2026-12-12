import { useQuery } from "@tanstack/react-query";
import { Laptop, Monitor, Smartphone } from "lucide-react";
import { Link } from "react-router-dom";
import { Badge, Button, Loading, PageHeader } from "../components/ui";
import { api } from "../lib/api";
import { useAuth } from "../lib/auth";
import { deviceId } from "../lib/device";
import { pendingCount } from "../lib/eventBuffer";

interface Device { device_id: string; platform: string; name: string; last_seen?: string; registered_at?: string }

export function Account() {
  const user = useAuth((s) => s.user)!;
  const devices = useQuery({ queryKey: ["devices"], queryFn: () => api<{ items: Device[] }>("/v1/me/devices").then((r) => r.items) });
  const rows: [string, string][] = [
    ["Имя", user.display_name],
    ["Email", user.email ?? "—"],
    ["Телефон", user.phone ?? "—"],
    ["Страна", user.country],
    ["Роль", { listener: "Слушатель", artist: "Исполнитель", label: "Лейбл", admin: "Администратор" }[user.role]],
    ["Тариф", user.plan === "premium" ? "Premium" : "Бесплатный"],
  ];
  if (user.artist_name) rows.push(["Исполнитель", user.artist_name]);
  if (user.label_name) rows.push(["Лейбл", user.label_name]);
  return (
    <div className="max-w-3xl pt-2">
      <PageHeader title="Аккаунт" />
      <div className="mb-8 overflow-hidden rounded-lg ring-1 ring-white/10">
        {rows.map(([k, v]) => (
          <div key={k} className="flex border-b border-white/5 px-4 py-3 text-sm last:border-0">
            <span className="w-40 text-neutral-400">{k}</span><span className="text-white">{v}</span>
          </div>
        ))}
      </div>
      <div className="mb-8 flex gap-3">
        <Link to="/plans"><Button variant="secondary">Управлять подпиской</Button></Link>
      </div>
      <h2 className="mb-3 text-xl font-bold text-white">Устройства</h2>
      <p className="mb-4 text-sm text-neutral-400">Здесь видно, с каких устройств вы слушаете. Воспроизведение можно продолжить на любом из них с того же места.</p>
      {devices.isLoading ? <Loading /> : (
        <div className="space-y-2">
          {(devices.data ?? []).map((d) => {
            const Icon = d.platform === "desktop" ? Monitor : d.platform === "web" ? Laptop : Smartphone;
            return (
              <div key={d.device_id} className="flex items-center gap-4 rounded-lg bg-white/5 px-4 py-3">
                <Icon className="h-5 w-5 text-neutral-400" />
                <div className="flex-1"><p className="text-sm text-white">{d.name || d.device_id}</p><p className="text-xs text-neutral-500">{d.device_id}</p></div>
                {d.device_id === deviceId() && <Badge tone="amber">это устройство</Badge>}
              </div>
            );
          })}
        </div>
      )}
      <p className="mt-6 text-xs text-neutral-500">Неотправленных событий прослушивания в буфере: {pendingCount()}</p>
    </div>
  );
}
