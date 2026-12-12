import { lazy, useEffect, type ReactNode } from "react";
import { createHashRouter, Navigate, RouterProvider } from "react-router-dom";
import { Layout } from "./components/Layout";
import { api } from "./lib/api";
import { useAuth } from "./lib/auth";
import { deviceId, deviceName } from "./lib/device";
import { startEventLoop } from "./lib/eventBuffer";
import { checkOfflineLicenses } from "./lib/offline";
import { checkResume, startPlayerSync } from "./lib/player";
import { isDesktop } from "./lib/platform";
import type { Role, User } from "./lib/types";
import { AlbumPage } from "./pages/Album";
import { ArtistPage } from "./pages/Artist";
import { Home } from "./pages/Home";
import { LibraryPage, LikedPage } from "./pages/Library";
import { MixPage } from "./pages/Mix";
import { OfflinePage } from "./pages/Offline";
import { Login, Register } from "./pages/Auth";
import { PlaylistPage, SharedPlaylist } from "./pages/Playlist";
import { SearchPage } from "./pages/Search";
import { TrackPage } from "./pages/Track";

// Кабинеты студии и админки, настройки и тарифы грузятся отдельными чанками только
// при переходе: слушателю не нужно скачивать графики и формы, которыми он не пользуется.
const AdminFraud = lazy(() => import("./pages/admin/Fraud").then((m) => ({ default: m.AdminFraud })));
const AdminModeration = lazy(() => import("./pages/admin/Moderation").then((m) => ({ default: m.AdminModeration })));
const AdminPlans = lazy(() => import("./pages/admin/Plans").then((m) => ({ default: m.AdminPlans })));
const AdminUsers = lazy(() => import("./pages/admin/Users").then((m) => ({ default: m.AdminUsers })));
const Account = lazy(() => import("./pages/Account").then((m) => ({ default: m.Account })));
const Credits = lazy(() => import("./pages/Credits").then((m) => ({ default: m.Credits })));
const Plans = lazy(() => import("./pages/Plans").then((m) => ({ default: m.Plans })));
const SettingsPage = lazy(() => import("./pages/Settings").then((m) => ({ default: m.SettingsPage })));
const ReleaseEditor = lazy(() => import("./pages/studio/ReleaseEditor").then((m) => ({ default: m.ReleaseEditor })));
const Releases = lazy(() => import("./pages/studio/Releases").then((m) => ({ default: m.Releases })));
const Royalties = lazy(() => import("./pages/studio/Royalties").then((m) => ({ default: m.Royalties })));
const Stats = lazy(() => import("./pages/studio/Stats").then((m) => ({ default: m.Stats })));

function RequireRole({ roles, children }: { roles?: Role[]; children: ReactNode }) {
  const user = useAuth((s) => s.user);
  if (!user) return <Navigate to="/login" replace />;
  if (roles && !roles.includes(user.role)) return <Navigate to="/" replace />;
  return <>{children}</>;
}

const studio: Role[] = ["artist", "label"];

// HashRouter: одинаково работает и на сайте, и в Electron (file://).
const router = createHashRouter([
  { path: "/login", element: <Login /> },
  { path: "/register", element: <Register /> },
  {
    element: <Layout />,
    children: [
      { path: "/", element: <Home /> },
      { path: "/search", element: <SearchPage /> },
      { path: "/album/:id", element: <AlbumPage /> },
      { path: "/artist/:id", element: <ArtistPage /> },
      { path: "/track/:id", element: <TrackPage /> },
      { path: "/playlist/:id", element: <PlaylistPage /> },
      { path: "/shared/:token", element: <SharedPlaylist /> },
      { path: "/credits", element: <Credits /> },
      { path: "/plans", element: <Plans /> },
      { path: "/library", element: <RequireRole><LibraryPage /></RequireRole> },
      { path: "/mix/:id", element: <RequireRole><MixPage /></RequireRole> },
      { path: "/liked", element: <RequireRole><LikedPage /></RequireRole> },
      { path: "/account", element: <RequireRole><Account /></RequireRole> },
      { path: "/settings", element: <SettingsPage /> },
      { path: "/offline", element: <RequireRole><OfflinePage /></RequireRole> },
      { path: "/studio", element: <RequireRole roles={studio}><Stats /></RequireRole> },
      { path: "/studio/releases", element: <RequireRole roles={studio}><Releases /></RequireRole> },
      { path: "/studio/releases/:id", element: <RequireRole roles={studio}><ReleaseEditor /></RequireRole> },
      { path: "/studio/royalties", element: <RequireRole roles={studio}><Royalties /></RequireRole> },
      { path: "/admin", element: <RequireRole roles={["admin"]}><AdminModeration /></RequireRole> },
      { path: "/admin/users", element: <RequireRole roles={["admin"]}><AdminUsers /></RequireRole> },
      { path: "/admin/plans", element: <RequireRole roles={["admin"]}><AdminPlans /></RequireRole> },
      { path: "/admin/fraud", element: <RequireRole roles={["admin"]}><AdminFraud /></RequireRole> },
      { path: "*", element: <Navigate to="/" replace /> },
    ],
  },
]);

export function App() {
  const access = useAuth((s) => s.access);

  useEffect(() => {
    startEventLoop();
    startPlayerSync();
  }, []);

  useEffect(() => {
    if (!access) return;
    // свежий профиль (тариф мог смениться), регистрация устройства, проверки при запуске
    api<User>("/v1/me").then((u) => useAuth.setState({ user: u })).catch(() => undefined);
    api("/v1/me/devices", { method: "POST", body: { device_id: deviceId(), platform: isDesktop ? "desktop" : "web", name: deviceName(), push_token: "" }, retry: false }).catch(() => undefined);
    void checkResume();
    void checkOfflineLicenses();
  }, [access]);

  return <RouterProvider router={router} />;
}
