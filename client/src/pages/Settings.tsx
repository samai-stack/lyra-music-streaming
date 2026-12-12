// «Настройки» в духе Spotify: разделы со строками «описание — переключатель»,
// поиск по настройкам. Всё хранится на устройстве (lib/settings.ts, lib/ui.ts).
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Search } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { Button, cn, Select } from "../components/ui";
import { useAuth } from "../lib/auth";
import { deviceId, deviceName } from "../lib/device";
import { useHistory } from "../lib/history";
import { usePlayer } from "../lib/player";
import { desktop, isDesktop } from "../lib/platform";
import { useSettings, type StreamQuality } from "../lib/settings";
import { SHORTCUTS } from "../lib/shortcuts";
import { toast } from "../lib/toast";
import { useUi } from "../lib/ui";

function Toggle({ on, onChange, label }: { on: boolean; onChange(v: boolean): void; label: string }) {
  return (
    <button role="switch" aria-checked={on} aria-label={label} onClick={() => onChange(!on)}
      className={cn("relative h-6 w-11 shrink-0 cursor-pointer rounded-full transition-colors", on ? "bg-accent-500" : "bg-white/20 hover:bg-white/30")}>
      <span className={cn("absolute top-0.5 h-5 w-5 rounded-full bg-white shadow transition-all", on ? "left-[22px]" : "left-0.5")} />
    </button>
  );
}

interface RowDef { id: string; title: string; hint?: ReactNode; control: ReactNode; keywords?: string }

function Section({ title, rows, q }: { title: string; rows: RowDef[]; q: string }) {
  const needle = q.trim().toLowerCase();
  const shown = needle ? rows.filter((r) => `${title} ${r.title} ${typeof r.hint === "string" ? r.hint : ""} ${r.keywords ?? ""}`.toLowerCase().includes(needle)) : rows;
  if (shown.length === 0) return null;
  return (
    <section className="mb-8">
      <h2 className="mb-2 text-lg font-bold text-white">{title}</h2>
      <div className="divide-y divide-white/5 rounded-xl bg-white/[0.03] ring-1 ring-white/5">
        {shown.map((r) => (
          <div key={r.id} className="flex items-center gap-6 px-4 py-3">
            <div className="min-w-0 flex-1">
              <p className="text-sm text-white">{r.title}</p>
              {r.hint && <p className="mt-0.5 text-xs text-neutral-400">{r.hint}</p>}
            </div>
            <div className="shrink-0">{r.control}</div>
          </div>
        ))}
      </div>
    </section>
  );
}

export function SettingsPage() {
  const user = useAuth((s) => s.user);
  const st = useSettings();
  const ui = useUi();
  const quality = usePlayer((s) => s.quality);
  const history = useHistory((s) => s.tracks);
  const qc = useQueryClient();
  const [q, setQ] = useState("");
  const offline = useQuery({ queryKey: ["offline"], queryFn: () => desktop!.offline.list(), enabled: isDesktop });
  const premium = user?.plan === "premium";

  const account: RowDef[] = user ? [
    { id: "acc", title: user.display_name, hint: `${user.email || user.phone || ""} · ${premium ? "Lyra Premium" : "Бесплатный тариф"}`, keywords: "аккаунт профиль",
      control: <Link to="/account"><Button variant="outline" size="sm">Аккаунт и устройства</Button></Link> },
    { id: "plan", title: "Подписка", hint: premium ? "Без рекламы, 320 кбит/с, скачивание" : "Оформите Premium: без рекламы и в высоком качестве", keywords: "premium тариф оплата",
      control: <Link to="/plans"><Button variant={premium ? "outline" : "primary"} size="sm">{premium ? "Управлять" : "Оформить Premium"}</Button></Link> },
  ] : [];

  const audio: RowDef[] = [
    { id: "q", title: "Качество при потоковом воспроизведении", keywords: "звук битрейт кбит",
      hint: <>{quality ? `Сейчас поток ${quality} кбит/с.` : "Сейчас ничего не играет."} {premium ? "" : "Без Premium максимум 160 кбит/с."}</>,
      control: (
        <Select value={st.streamQuality} onChange={(e) => st.set({ streamQuality: e.target.value as StreamQuality })} className="h-9 w-52">
          <option value="auto">Автоматически</option>
          <option value="low">Низкое (96 кбит/с)</option>
          <option value="normal">Обычное (160 кбит/с)</option>
          <option value="high" disabled={!premium}>Высокое (320 кбит/с){premium ? "" : " — Premium"}</option>
        </Select>
      ) },
  ];

  const playback: RowDef[] = [
    { id: "autoplay", title: "Автовоспроизведение", hint: "Когда очередь закончится, включать похожие треки", keywords: "похожие продолжение",
      control: <Toggle label="Автовоспроизведение" on={st.autoplay} onChange={(v) => st.set({ autoplay: v })} /> },
    { id: "explicit", title: "Разрешить откровенный контент", hint: "Треки с пометкой E будут пропускаться, если выключить", keywords: "explicit e фильтр",
      control: <Toggle label="Разрешить откровенный контент" on={st.allowExplicit} onChange={(v) => st.set({ allowExplicit: v })} /> },
  ];

  const display: RowDef[] = [
    { id: "np", title: "Показывать панель «Сейчас играет»", hint: "Обложка, текст песни, очередь и исполнитель справа", keywords: "правая панель",
      control: <Toggle label="Панель «Сейчас играет»" on={ui.nowPlayingOpen} onChange={() => ui.toggleNowPlaying()} /> },
    { id: "lib", title: "Компактная медиатека", hint: "Только обложки в левой панели — больше места для главного экрана", keywords: "свернуть левая панель",
      control: <Toggle label="Компактная медиатека" on={ui.libraryCollapsed} onChange={() => ui.toggleLibrary()} /> },
  ];

  const social: RowDef[] = [
    { id: "notify", title: "Уведомления о новых релизах", hint: "Всплывающее сообщение, когда выходит релиз исполнителя, на которого вы подписаны", keywords: "оповещения подписки",
      control: <Toggle label="Уведомления о новых релизах" on={st.notifyReleases} onChange={(v) => st.set({ notifyReleases: v })} /> },
  ];

  const storage: RowDef[] = [
    ...(isDesktop ? [{ id: "offline", title: "Скачанные треки", hint: `${offline.data?.length ?? 0} шт. · хранятся зашифрованными`, keywords: "офлайн загрузки",
      control: <Link to="/offline"><Button variant="outline" size="sm">Открыть</Button></Link> }] : [{ id: "offline", title: "Скачивание для офлайна",
      hint: "Доступно в десктоп-приложении Lyra", keywords: "офлайн загрузки", control: <span className="text-xs text-neutral-500">недоступно в браузере</span> }]),
    { id: "history", title: "История прослушиваний на этом устройстве", hint: `${history.length} треков в «Недавно прослушанном»`, keywords: "очистить недавние",
      control: <Button variant="outline" size="sm" onClick={() => { useHistory.setState({ tracks: [] }); toast("История очищена", "success"); }}>Очистить</Button> },
    { id: "cache", title: "Кэш данных", hint: "Сбросить сохранённые ответы сервера: подборки, плейлисты, поиск", keywords: "очистить кэш",
      control: <Button variant="outline" size="sm" onClick={() => { qc.clear(); toast("Кэш очищен", "success"); }}>Очистить</Button> },
  ];

  const keys: RowDef[] = [
    { id: "keys", title: "Горячие клавиши", hint: "Работают, когда курсор не в поле ввода", keywords: "клавиатура сочетания",
      control: <Toggle label="Горячие клавиши" on={st.shortcuts} onChange={(v) => st.set({ shortcuts: v })} /> },
    ...SHORTCUTS.map(([k, d]) => ({ id: k, title: d, keywords: "клавиши", control: <kbd className="rounded-md bg-white/10 px-2 py-1 font-mono text-xs text-neutral-200 ring-1 ring-white/10">{k}</kbd> })),
  ];

  const about: RowDef[] = [
    { id: "dev", title: "Это устройство", hint: `${deviceName()} · ${deviceId()}`, keywords: "устройство",
      control: <span className="text-xs text-neutral-500">{isDesktop ? "приложение" : "веб"}</span> },
    { id: "ver", title: "Версия Lyra", hint: "Учебный проект: архитектура музыкального стримингового сервиса", keywords: "о приложении",
      control: <span className="text-sm text-neutral-400">1.0.0</span> },
    { id: "credits", title: "Авторы музыки и лицензии", keywords: "лицензии",
      control: <Link to="/credits"><Button variant="ghost" size="sm">Открыть</Button></Link> },
  ];

  const sections: [string, RowDef[]][] = [
    ["Аккаунт", account], ["Качество звука", audio], ["Воспроизведение", playback], ["Отображение", display],
    ["Уведомления", social], ["Хранилище", storage], ["Горячие клавиши", keys], ["О приложении", about],
  ];
  const anything = sections.some(([t, rows]) => rows.some((r) => `${t} ${r.title} ${typeof r.hint === "string" ? r.hint : ""} ${r.keywords ?? ""}`.toLowerCase().includes(q.trim().toLowerCase())));

  return (
    <div className="mx-auto max-w-3xl pt-2">
      <div className="mb-6 flex flex-wrap items-center justify-between gap-4">
        <h1 className="text-3xl font-black text-white">Настройки</h1>
        <div className="relative w-64">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-neutral-400" />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Поиск по настройкам" aria-label="Поиск по настройкам"
            className="h-9 w-full rounded-full bg-white/10 pl-9 pr-3 text-sm text-white outline-none ring-1 ring-white/10 placeholder:text-neutral-500 focus:ring-accent-500/60" />
        </div>
      </div>
      {sections.map(([t, rows]) => <Section key={t} title={t} rows={rows} q={q} />)}
      {!anything && <p className="py-10 text-center text-sm text-neutral-400">Ничего не нашлось по запросу «{q}»</p>}
    </div>
  );
}
