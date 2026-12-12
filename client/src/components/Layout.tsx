import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Logo } from "./Logo";
import { BarChart3, Bell, ChevronLeft, ChevronRight, Disc3, Heart, Home, Library, LogOut, PanelLeftClose, Plus, Search, Settings, Shield, Upload, User as UserIcon, Users, ArrowDownUp } from "lucide-react";
import { Suspense, useEffect, useRef, useState } from "react";
import { Link, NavLink, Outlet, useNavigate } from "react-router-dom";
import { api, API } from "../lib/api";
import { useAuth } from "../lib/auth";
import { usePlayer } from "../lib/player";
import { useMyPlaylists } from "../lib/queries";
import { toast, toastError } from "../lib/toast";
import type { Notification } from "../lib/types";
import { useToasts } from "../lib/toast";
import { useUi } from "../lib/ui";
import { useSettings } from "../lib/settings";
import { installShortcuts } from "../lib/shortcuts";
import { LyricsOverlay, NowPlayingPanel } from "./NowPlaying";
import { FullscreenPlayer, PlayerBar, ResumeBanner } from "./PlayerBar";
import { Button, cn, Cover } from "./ui";

/** Пока грузится чанк страницы — лёгкий скелет вместо пустого экрана. */
function PageFallback() {
  return (
    <div className="space-y-4" aria-busy="true">
      <div className="h-8 w-56 animate-pulse rounded-lg bg-white/10" />
      <div className="h-40 animate-pulse rounded-xl bg-white/[0.06]" />
    </div>
  );
}

function NavItem({ to, icon: Icon, children, end }: { to: string; icon: typeof Home; children: string; end?: boolean }) {
  return (
    <NavLink to={to} end={end} className={({ isActive }) => cn("flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium transition-colors", isActive ? "bg-white/10 text-white" : "text-neutral-400 hover:bg-white/5 hover:text-white")}>
      <Icon className="h-4 w-4" />{children}
    </NavLink>
  );
}

const rowCls = ({ isActive }: { isActive: boolean }) =>
  cn("group flex items-center gap-3 rounded-xl p-2 transition-colors", isActive ? "bg-white/10" : "hover:bg-white/5");

/** Левая панель: кабинеты (для артиста и админа) и медиатека с фильтрами. */
function LibraryPanel() {
  const user = useAuth((s) => s.user);
  const playlists = useMyPlaylists();
  const filter = useUi((s) => s.libraryFilter);
  const setFilter = useUi((s) => s.setLibraryFilter);
  const follows = useQuery({
    queryKey: ["follows"],
    queryFn: () => api<{ items: { artist_id: string; artist_name: string }[] }>("/v1/me/follows"),
    enabled: !!user && user.role === "listener",
  });
  const playingCtx = usePlayer((s) => (s.playing ? s.context : ""));
  const navigate = useNavigate();
  const qc = useQueryClient();
  const create = async () => {
    try {
      const p = await api<{ id: string }>("/v1/playlists", { method: "POST", body: { title: `Мой плейлист №${(playlists.data?.length ?? 0) + 1}`, description: "", is_public: false } });
      await qc.invalidateQueries({ queryKey: ["my-playlists"] });
      navigate(`/playlist/${p.id}`);
    } catch (e) { toastError(e); }
  };
  const isArtist = user?.role === "artist" || user?.role === "label";
  const showPl = filter !== "artists";
  const showAr = filter !== "playlists";
  const sort = useUi((s) => s.librarySort);
  const setSort = useUi((s) => s.setLibrarySort);
  const [libQ, setLibQ] = useState("");
  const [libSearch, setLibSearch] = useState(false);
  const match = (...v: (string | undefined)[]) => !libQ.trim() || v.some((x) => x?.toLowerCase().includes(libQ.trim().toLowerCase()));
  const byName = <T,>(list: T[], name: (x: T) => string) => (sort === "alpha" ? [...list].sort((a, b) => name(a).localeCompare(name(b), "ru")) : list);
  const pls = byName((playlists.data ?? []).filter((p) => match(p.title, p.owner_name)), (p) => p.title);
  const ars = byName((follows.data?.items ?? []).filter((a) => match(a.artist_name)), (a) => a.artist_name);
  const compact = useUi((s) => s.libraryCollapsed);
  const toggleLibrary = useUi((s) => s.toggleLibrary);

  if (compact) {
    // Вариант Б: узкая медиатека — только обложки, подписи во всплывающих подсказках.
    const rail = ({ isActive }: { isActive: boolean }) => cn("flex items-center justify-center rounded-xl p-1.5 transition-colors", isActive ? "bg-white/10" : "hover:bg-white/5");
    const studio = isArtist
      ? [["/studio", BarChart3, "Статистика"], ["/studio/releases", Upload, "Релизы"], ["/studio/royalties", Disc3, "Роялти"]] as const
      : user?.role === "admin"
        ? [["/admin", Shield, "Модерация"], ["/admin/users", Users, "Пользователи"], ["/admin/plans", Settings, "Тарифы и роялти"], ["/admin/fraud", BarChart3, "Антифрод"]] as const
        : [];
    return (
      <aside className="hidden w-[76px] shrink-0 flex-col gap-3 md:flex">
        {studio.length > 0 && (
          <nav className="glass flex flex-col gap-1 rounded-2xl p-2">
            {studio.map(([to, Icon, label]) => (
              <NavLink key={to} to={to} end={to === "/studio" || to === "/admin"} title={label} aria-label={label}
                className={({ isActive }) => cn("flex h-11 items-center justify-center rounded-xl transition-colors", isActive ? "bg-white/10 text-white" : "text-neutral-400 hover:bg-white/5 hover:text-white")}>
                <Icon className="h-5 w-5" />
              </NavLink>
            ))}
          </nav>
        )}
        <div className="glass flex min-h-0 flex-1 flex-col items-stretch gap-1 rounded-2xl p-2">
          <button onClick={toggleLibrary} title="Развернуть медиатеку" aria-label="Развернуть медиатеку" className="flex h-11 cursor-pointer items-center justify-center rounded-xl text-neutral-400 hover:bg-white/5 hover:text-white"><Library className="h-5 w-5" /></button>
          {user && <button onClick={create} title="Создать плейлист" aria-label="Создать плейлист" className="flex h-11 cursor-pointer items-center justify-center rounded-xl text-neutral-400 hover:bg-white/5 hover:text-white"><Plus className="h-5 w-5" /></button>}
          <div className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1">
            {user && (
              <NavLink to="/liked" className={rail} title="Любимые треки" aria-label="Любимые треки">
                <span className="flex h-12 w-12 items-center justify-center rounded-lg bg-gradient-to-br from-accent2-600 to-accent-500"><Heart className="h-5 w-5 text-white" fill="white" /></span>
              </NavLink>
            )}
            {(playlists.data ?? []).map((p) => (
              <NavLink key={p.id} to={`/playlist/${p.id}`} className={rail} title={p.title} aria-label={p.title}>
                <span className="relative">
                  <Cover src={p.cover_url} alt={p.title} className={cn("h-12 w-12 rounded-lg", playingCtx === `playlist:${p.id}` && "ring-2 ring-accent-500")} />
                  {playingCtx === `playlist:${p.id}` && <span className="glow-accent absolute -right-0.5 -top-0.5 h-2.5 w-2.5 rounded-full bg-accent-500" />}
                </span>
              </NavLink>
            ))}
            {(follows.data?.items ?? []).map((a) => (
              <NavLink key={a.artist_id} to={`/artist/${a.artist_id}`} className={rail} title={a.artist_name} aria-label={a.artist_name}>
                <Cover alt={a.artist_name} className="h-12 w-12" round />
              </NavLink>
            ))}
          </div>
        </div>
      </aside>
    );
  }

  return (
    <aside className="hidden w-72 shrink-0 flex-col gap-3 md:flex">
      {isArtist && (
        <div className="glass rounded-2xl p-3">
          <p className="mb-2 px-3 text-xs font-semibold uppercase tracking-wider text-neutral-500">{user.role === "label" ? "Кабинет лейбла" : "Кабинет артиста"}</p>
          <nav className="flex flex-col gap-0.5">
            <NavItem to="/studio" icon={BarChart3} end>Статистика</NavItem>
            <NavItem to="/studio/releases" icon={Upload}>Релизы</NavItem>
            <NavItem to="/studio/royalties" icon={Disc3}>Роялти</NavItem>
          </nav>
        </div>
      )}
      {user?.role === "admin" && (
        <div className="glass rounded-2xl p-3">
          <p className="mb-2 px-3 text-xs font-semibold uppercase tracking-wider text-neutral-500">Администрирование</p>
          <nav className="flex flex-col gap-0.5">
            <NavItem to="/admin" icon={Shield} end>Модерация</NavItem>
            <NavItem to="/admin/users" icon={Users}>Пользователи</NavItem>
            <NavItem to="/admin/plans" icon={Settings}>Тарифы и роялти</NavItem>
            <NavItem to="/admin/fraud" icon={BarChart3}>Антифрод</NavItem>
          </nav>
        </div>
      )}
      <div className="glass flex min-h-0 flex-1 flex-col rounded-2xl p-3">
        <div className="mb-3 flex items-center justify-between px-2 pt-1">
          <div className="flex items-center gap-1">
            <button onClick={toggleLibrary} title="Свернуть медиатеку" aria-label="Свернуть медиатеку" className="cursor-pointer rounded-full p-1.5 text-neutral-400 hover:bg-white/10 hover:text-white"><PanelLeftClose className="h-5 w-5" /></button>
            <Link to="/library" className="text-lg font-bold text-white hover:underline">Моя медиатека</Link>
          </div>
          {user && <button onClick={create} className="cursor-pointer rounded-full p-1.5 text-neutral-400 hover:bg-white/10 hover:text-white" aria-label="Создать плейлист"><Plus className="h-5 w-5" /></button>}
        </div>
        {user && (
          <div className="mb-3 flex gap-2 px-1">
            {([["all", "Всё"], ["playlists", "Плейлисты"], ["artists", "Исполнители"]] as const).map(([v, l]) => (
              <button key={v} onClick={() => setFilter(v)}
                className={cn("cursor-pointer rounded-full px-3 py-1 text-sm transition-colors", filter === v ? "bg-white text-black" : "bg-white/10 text-white hover:bg-white/15")}>{l}</button>
            ))}
          </div>
        )}
        {user && (
          <div className="mb-2 flex items-center gap-1 px-1">
            <div className={cn("flex items-center overflow-hidden rounded-md transition-all", libSearch ? "flex-1 bg-white/10" : "w-8")}>
              <button onClick={() => setLibSearch(true)} className="cursor-pointer p-2 text-neutral-400 hover:text-white" aria-label="Искать в медиатеке" title="Искать в медиатеке"><Search className="h-4 w-4" /></button>
              {libSearch && (
                <input autoFocus value={libQ} onChange={(e) => setLibQ(e.target.value)} placeholder="Искать в медиатеке"
                  onBlur={() => !libQ && setLibSearch(false)} onKeyDown={(e) => e.key === "Escape" && (setLibQ(""), setLibSearch(false))}
                  className="w-full bg-transparent pr-2 text-sm text-white outline-none placeholder:text-neutral-500" />
              )}
            </div>
            <button onClick={() => setSort(sort === "recent" ? "alpha" : "recent")} title="Сортировка" className="ml-auto flex shrink-0 cursor-pointer items-center gap-1.5 rounded-md px-2 py-1.5 text-sm text-neutral-400 hover:text-white">
              {sort === "recent" ? "Недавние" : "По алфавиту"}<ArrowDownUp className="h-3.5 w-3.5" />
            </button>
          </div>
        )}
        <div className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1">
          {user && showPl && match("Любимые треки") && (
            <NavLink to="/liked" className={rowCls}>
              <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-lg bg-gradient-to-br from-accent2-600 to-accent-500"><Heart className="h-5 w-5 text-white" fill="white" /></span>
              <span className="min-w-0"><span className="block truncate text-sm font-medium text-white">Любимые треки</span><span className="block truncate text-xs text-neutral-400">Плейлист</span></span>
            </NavLink>
          )}
          {showPl && pls.map((p) => {
            const playing = playingCtx === `playlist:${p.id}`;
            return (
              <NavLink key={p.id} to={`/playlist/${p.id}`} className={rowCls}>
                <Cover src={p.cover_url} alt={p.title} className="h-12 w-12 shrink-0 rounded-lg" />
                <span className="min-w-0 flex-1">
                  <span className={cn("block truncate text-sm font-medium", playing ? "text-accent-400" : "text-white")}>{p.title}</span>
                  <span className="block truncate text-xs text-neutral-400">Плейлист{p.owner_name ? ` · ${p.owner_name}` : ""}</span>
                </span>
                {playing && <span className="mr-1 h-2 w-2 rounded-full bg-accent-500 glow-accent" aria-label="Играет" />}
              </NavLink>
            );
          })}
          {showAr && ars.map((a) => (
            <NavLink key={a.artist_id} to={`/artist/${a.artist_id}`} className={rowCls}>
              <Cover alt={a.artist_name} className="h-12 w-12 shrink-0" round />
              <span className="min-w-0"><span className="block truncate text-sm font-medium text-white">{a.artist_name}</span><span className="block text-xs text-neutral-400">Исполнитель</span></span>
            </NavLink>
          ))}
          {user && libQ.trim() && pls.length === 0 && ars.length === 0 && !match("Любимые треки") && <p className="px-2 py-4 text-center text-sm text-neutral-400">Ничего не нашлось</p>}
          {!user && <p className="px-2 text-sm text-neutral-400">Войдите, чтобы создавать плейлисты и сохранять любимые треки.</p>}
        </div>
        <Link to="/credits" className="mt-2 px-2 text-xs text-neutral-500 hover:text-neutral-300">Авторы музыки и лицензии</Link>
      </div>
    </aside>
  );
}

interface Suggest { type: string; id: string; text: string; subtitle?: string; cover_url?: string }

function SearchBox() {
  const [q, setQ] = useState("");
  const [items, setItems] = useState<Suggest[]>([]);
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (q.trim().length < 2) { setItems([]); return; }
    const t = setTimeout(() => {
      api<{ items: Suggest[] }>(`/v1/search/suggest?q=${encodeURIComponent(q.trim())}`, { retry: false })
        .then((r) => setItems(r.items)).catch(() => setItems([]));
    }, 200); // подсказки не чаще чем раз в 200 мс; сервер всё равно ограничит 10/с
    return () => clearTimeout(t);
  }, [q]);

  useEffect(() => {
    const close = (e: MouseEvent) => { if (!ref.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, []);

  const go = (s: Suggest) => {
    setOpen(false);
    navigate(s.type === "artist" ? `/artist/${s.id}` : s.type === "album" ? `/album/${s.id}` : `/track/${s.id}`);
  };
  const label = { track: "Трек", album: "Альбом", artist: "Исполнитель" } as Record<string, string>;

  return (
    <div className="relative w-full max-w-lg" ref={ref}>
      <form onSubmit={(e) => { e.preventDefault(); setOpen(false); if (q.trim()) navigate(`/search?q=${encodeURIComponent(q.trim())}`); }}>
        <Search className="pointer-events-none absolute left-4 top-1/2 h-4 w-4 -translate-y-1/2 text-neutral-400" />
        <input
          value={q} onChange={(e) => { setQ(e.target.value); setOpen(true); }} onFocus={() => setOpen(true)}
          placeholder="Что хотите послушать?"
          className="h-11 w-full rounded-full bg-white/5 pl-11 pr-4 text-sm text-white ring-1 ring-white/10 placeholder:text-neutral-500 outline-none hover:bg-white/10 focus:ring-2 focus:ring-accent-500/60"
          aria-label="Поиск"
        />
      </form>
      {open && items.length > 0 && (
        <div className="absolute z-40 mt-2 w-full overflow-hidden rounded-lg glass-strong py-1 shadow-2xl ring-1 ring-white/10">
          {items.map((s) => (
            <button key={`${s.type}-${s.id}`} onClick={() => go(s)} className="flex w-full cursor-pointer items-center gap-3 px-3 py-2 text-left hover:bg-white/10">
              <Cover src={s.cover_url} alt={s.text} className="h-9 w-9" round={s.type === "artist"} />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm text-white">{s.text}</span>
                <span className="block truncate text-xs text-neutral-400">{label[s.type] ?? s.type}{s.subtitle ? ` · ${s.subtitle}` : ""}</span>
              </span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** Колокольчик: список уведомлений + SSE-поток новых (С8). */
function Notifications() {
  const access = useAuth((s) => s.access);
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();
  const q = useQuery({
    queryKey: ["notifications"],
    queryFn: () => api<{ items: (Notification & { read: boolean })[]; unread: number }>("/v1/me/notifications"),
    enabled: !!access,
    refetchInterval: 60_000,
  });

  useEffect(() => {
    if (!access) return;
    const es = new EventSource(`${API}/v1/me/notifications/stream?access_token=${encodeURIComponent(access)}`);
    es.addEventListener("notification", (e) => {
      try {
        const n = JSON.parse((e as MessageEvent).data) as Notification;
        if (useSettings.getState().notifyReleases) toast(`${n.title}: ${n.body}`, "success");
      } catch { /* пропускаем */ }
      qc.invalidateQueries({ queryKey: ["notifications"] });
    });
    return () => es.close();
  }, [access, qc]);

  if (!access) return null;
  const markRead = async () => {
    await api("/v1/me/notifications/read", { method: "POST", body: {} }).catch(() => undefined);
    qc.invalidateQueries({ queryKey: ["notifications"] });
  };
  return (
    <div className="relative">
      <button className="relative cursor-pointer rounded-full bg-white/5 p-2 text-neutral-300 ring-1 ring-white/10 hover:text-white" onClick={() => { setOpen(!open); if (!open && q.data?.unread) void markRead(); }} aria-label="Уведомления">
        <Bell className="h-5 w-5" />
        {!!q.data?.unread && <span className="absolute -right-0.5 -top-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-accent-500 px-1 text-[10px] font-bold text-on-accent">{q.data.unread}</span>}
      </button>
      {open && (
        <div className="absolute right-0 z-40 mt-2 max-h-[28rem] w-80 overflow-y-auto rounded-xl glass-strong p-2 shadow-2xl ring-1 ring-white/10">
          <p className="px-2 py-1 text-sm font-bold text-white">Уведомления</p>
          {(q.data?.items ?? []).length === 0 && <p className="px-2 py-4 text-sm text-neutral-400">Пока пусто. Подпишитесь на исполнителей, и мы сообщим о новых релизах.</p>}
          {(q.data?.items ?? []).map((n) => (
            <button key={n.id} className={cn("flex w-full cursor-pointer gap-3 rounded p-2 text-left hover:bg-white/5", !n.read && "bg-accent-500/5")}
              onClick={() => { setOpen(false); if (n.album_id) navigate(`/album/${n.album_id}`); }}>
              <Cover src={n.cover_url} alt={n.title} className="h-10 w-10 shrink-0" />
              <span className="min-w-0"><span className="block text-sm font-medium text-white">{n.title}</span><span className="block text-xs text-neutral-400">{n.body}</span></span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function UserMenu() {
  const { user, logout, refresh } = useAuth();
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();
  const qc = useQueryClient();
  if (!user) {
    return (
      <div className="flex items-center gap-2">
        <Button variant="ghost" onClick={() => navigate("/register")}>Регистрация</Button>
        <Button variant="secondary" className="bg-white text-black hover:bg-neutral-200" onClick={() => navigate("/login")}>Войти</Button>
      </div>
    );
  }
  const signOut = async () => {
    await api("/v1/auth/logout", { method: "POST", body: { refresh_token: refresh } }).catch(() => undefined);
    logout();
    qc.clear();
    navigate("/");
  };
  return (
    <div className="relative">
      <button className="flex cursor-pointer items-center gap-2 rounded-full bg-white/5 p-1 pr-3 ring-1 ring-white/10 text-sm font-semibold text-white hover:bg-white/10" onClick={() => setOpen(!open)}>
        <span className="flex h-7 w-7 items-center justify-center rounded-full bg-accent-500 text-on-accent"><UserIcon className="h-4 w-4" /></span>
        <span className="hidden max-w-32 truncate sm:inline">{user.display_name}</span>
        {user.plan === "premium" && <span className="rounded bg-accent-500/20 px-1.5 text-[10px] font-bold text-accent-300">PREMIUM</span>}
      </button>
      {open && (
        <div className="absolute right-0 z-40 mt-2 w-56 overflow-hidden rounded-xl glass-strong py-1 shadow-xl ring-1 ring-white/10" onClick={() => setOpen(false)}>
          <Link to="/account" className="block px-3 py-2 text-sm text-neutral-200 hover:bg-white/10">Аккаунт и устройства</Link>
          <Link to="/plans" className="block px-3 py-2 text-sm text-neutral-200 hover:bg-white/10">Подписка</Link>
          <Link to="/offline" className="block px-3 py-2 text-sm text-neutral-200 hover:bg-white/10">Скачанное</Link>
          <Link to="/settings" className="block px-3 py-2 text-sm text-neutral-200 hover:bg-white/10">Настройки</Link>
          <button onClick={signOut} className="flex w-full cursor-pointer items-center gap-2 border-t border-white/10 px-3 py-2 text-left text-sm text-neutral-200 hover:bg-white/10"><LogOut className="h-4 w-4" />Выйти</button>
        </div>
      )}
    </div>
  );
}

function Toasts() {
  const items = useToasts((s) => s.items);
  return (
    <div className="pointer-events-none fixed bottom-28 left-1/2 z-[60] flex -translate-x-1/2 flex-col items-center gap-2">
      {items.map((t) => (
        <div key={t.id} className={cn("pointer-events-auto rounded-md px-4 py-2 text-sm font-medium shadow-lg", t.kind === "error" ? "bg-red-600 text-white" : t.kind === "success" ? "bg-emerald-600 text-white" : "bg-sky-600 text-white")}>
          {t.text}
        </div>
      ))}
    </div>
  );
}

export function Layout() {
  const navigate = useNavigate();
  useEffect(() => installShortcuts(), []);
  return (
    <div className="app-backdrop flex h-full flex-col text-neutral-200">
      <ResumeBanner />
      <header className="flex items-center gap-3 px-4 py-2.5">
        <Link to="/" className="flex w-64 shrink-0 items-center px-2" aria-label="Lyra — на главную"><Logo size="md" /></Link>
        <div className="flex gap-1.5">
          <button onClick={() => navigate(-1)} className="cursor-pointer rounded-full bg-white/5 p-1.5 text-neutral-300 ring-1 ring-white/10 hover:text-white" aria-label="Назад"><ChevronLeft className="h-5 w-5" /></button>
          <button onClick={() => navigate(1)} className="cursor-pointer rounded-full bg-white/5 p-1.5 text-neutral-300 ring-1 ring-white/10 hover:text-white" aria-label="Вперёд"><ChevronRight className="h-5 w-5" /></button>
        </div>
        <div className="flex flex-1 items-center justify-center gap-2">
          <NavLink to="/" end className={({ isActive }) => cn("flex h-11 w-11 shrink-0 items-center justify-center rounded-full ring-1 ring-white/10 transition-colors", isActive ? "bg-white text-black" : "bg-white/5 text-neutral-300 hover:text-white")} aria-label="Главная"><Home className="h-5 w-5" /></NavLink>
          <SearchBox />
        </div>
        <div className="flex items-center gap-3">
          <Notifications />
          <UserMenu />
        </div>
      </header>
      <div className="flex min-h-0 flex-1 gap-3 px-3">
        <LibraryPanel />
        <main className="glass flex min-w-0 flex-1 flex-col overflow-hidden rounded-2xl">
          <div className="min-h-0 flex-1 overflow-y-auto px-6 pb-10 pt-5">
            <Suspense fallback={<PageFallback />}><Outlet /></Suspense>
          </div>
        </main>
        <NowPlayingPanel />
      </div>
      <PlayerBar />
      <FullscreenPlayer />
      <LyricsOverlay />
      <Toasts />
    </div>
  );
}
