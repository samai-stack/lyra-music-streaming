// Статистика исполнителя (И2): прослушивания по дням, странам и трекам из ClickHouse.
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Area, AreaChart, Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { ErrorBox, Loading, PageHeader, Select, Tabs } from "../../components/ui";
import { api } from "../../lib/api";
import { useAuth } from "../../lib/auth";
import { plays } from "../../lib/format";

interface Point { key: string; label?: string; plays: number }
interface ArtistStats { total_plays: number; listeners: number; series: Point[] }
interface LabelStats { total_plays: number; series: Point[] }

const countryNames: Record<string, string> = { KZ: "Казахстан", RU: "Россия", UZ: "Узбекистан", KG: "Кыргызстан", US: "США", DE: "Германия" };

function iso(d: Date) { return d.toISOString().slice(0, 10); }

function Kpi({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg bg-white/5 p-5">
      <p className="text-sm text-neutral-400">{label}</p>
      <p className="mt-1 text-3xl font-bold tabular-nums text-white">{value}</p>
    </div>
  );
}

const tooltip = { contentStyle: { background: "#171717", border: "1px solid #333", borderRadius: 8 }, labelStyle: { color: "#a3a3a3" }, itemStyle: { color: "#fbbf24" } };

export function Stats() {
  const user = useAuth((s) => s.user)!;
  const [days, setDays] = useState(30);
  const [group, setGroup] = useState<"day" | "country" | "track">("day");
  const to = new Date();
  const from = new Date(Date.now() - (days - 1) * 86400_000);
  const range = `from=${iso(from)}&to=${iso(to)}`;
  const isArtist = user.role === "artist" && !!user.artist_id;

  const artist = useQuery({
    queryKey: ["artist-stats", user.artist_id, days, group],
    queryFn: () => api<ArtistStats>(`/v1/artists/${user.artist_id}/stats?${range}&group_by=${group}`),
    enabled: isArtist,
    refetchInterval: 30_000,
  });
  const label = useQuery({
    queryKey: ["label-stats", user.label_id, days],
    queryFn: () => api<LabelStats>(`/v1/labels/${user.label_id}/stats?${range}`),
    enabled: !!user.label_id,
    refetchInterval: 30_000,
  });

  const q = isArtist ? artist : label;
  const series = (isArtist ? artist.data?.series : label.data?.series) ?? [];
  const named = series.map((p) => ({
    ...p,
    name: group === "country" && isArtist ? countryNames[p.key] ?? p.key : group === "track" && isArtist ? p.label || p.key : p.key.slice(5).split("-").reverse().join("."),
  }));

  return (
    <div className="pt-2">
      <PageHeader title={isArtist ? `Статистика · ${user.artist_name}` : `Статистика лейбла · ${user.label_name}`} subtitle="Засчитанные прослушивания (от 30 секунд, без накруток). Данные обновляются в течение минуты.">
        <Select value={days} onChange={(e) => setDays(Number(e.target.value))}>
          <option value={7}>7 дней</option><option value={30}>30 дней</option><option value={90}>90 дней</option>
        </Select>
      </PageHeader>
      {q.error && <ErrorBox error={q.error} />}
      <div className="mb-6 grid gap-4 sm:grid-cols-3">
        <Kpi label="Прослушивания" value={plays(q.data?.total_plays ?? 0)} />
        {isArtist && <Kpi label="Слушатели" value={plays(artist.data?.listeners ?? 0)} />}
        {isArtist && label.data && <Kpi label="Все релизы лейбла" value={plays(label.data.total_plays)} />}
      </div>
      {isArtist && (
        <Tabs<"day" | "country" | "track"> value={group} onChange={setGroup} items={[{ value: "day", label: "По дням" }, { value: "country", label: "По странам" }, { value: "track", label: "По трекам" }]} />
      )}
      <div className="h-80 rounded-lg bg-white/5 p-4">
        {q.isLoading ? <Loading /> : (
          <ResponsiveContainer width="100%" height="100%">
            {group === "day" || !isArtist ? (
              <AreaChart data={named}>
                <defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stopColor="var(--color-accent)" stopOpacity={0.5} /><stop offset="100%" stopColor="var(--color-accent)" stopOpacity={0} /></linearGradient></defs>
                <CartesianGrid stroke="#262626" vertical={false} />
                <XAxis dataKey="name" stroke="#737373" fontSize={12} tickLine={false} />
                <YAxis stroke="#737373" fontSize={12} allowDecimals={false} tickLine={false} axisLine={false} />
                <Tooltip {...tooltip} formatter={(v: number) => [plays(v), "Прослушивания"]} />
                <Area type="monotone" dataKey="plays" stroke="var(--color-accent)" strokeWidth={2} fill="url(#g)" />
              </AreaChart>
            ) : (
              <BarChart data={named} layout="vertical" margin={{ left: 40 }}>
                <CartesianGrid stroke="#262626" horizontal={false} />
                <XAxis type="number" stroke="#737373" fontSize={12} allowDecimals={false} />
                <YAxis type="category" dataKey="name" stroke="#a3a3a3" fontSize={12} width={160} />
                <Tooltip {...tooltip} formatter={(v: number) => [plays(v), "Прослушивания"]} cursor={{ fill: "#ffffff08" }} />
                <Bar dataKey="plays" fill="var(--color-accent)" radius={[0, 4, 4, 0]} />
              </BarChart>
            )}
          </ResponsiveContainer>
        )}
      </div>
      {!q.isLoading && series.every((p) => p.plays === 0) && <p className="mt-3 text-sm text-neutral-500">За выбранный период засчитанных прослушиваний нет.</p>}
    </div>
  );
}
