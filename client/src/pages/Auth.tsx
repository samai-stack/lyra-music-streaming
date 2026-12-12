import { useState, type FormEvent, type ReactNode } from "react";
import { Logo } from "../components/Logo";
import { Link, useNavigate } from "react-router-dom";
import { Button, ErrorBox, Field, Input, Select } from "../components/ui";
import { api } from "../lib/api";
import { useAuth } from "../lib/auth";
import type { User } from "../lib/types";

interface TokenResp { access_token: string; refresh_token: string; user: User }

function Shell({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex min-h-full items-start justify-center overflow-y-auto bg-gradient-to-b from-neutral-800 to-black px-4 py-12">
      <div className="w-full max-w-md rounded-xl bg-black/70 p-8 ring-1 ring-white/10">
        <Link to="/" className="mb-6 flex justify-center" aria-label="Lyra — на главную"><Logo size="lg" /></Link>
        <h1 className="mb-6 text-center text-2xl font-bold text-white">{title}</h1>
        {children}
      </div>
    </div>
  );
}

export function Login() {
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [err, setErr] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const navigate = useNavigate();
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(undefined);
    try {
      const r = await api<TokenResp>("/v1/auth/token", { method: "POST", body: { grant_type: "password", login, password } });
      useAuth.getState().setSession(r);
      navigate(r.user.role === "admin" ? "/admin" : r.user.role === "listener" ? "/" : "/studio");
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };
  return (
    <Shell title="Вход в Lyra">
      <form onSubmit={submit} className="flex flex-col gap-4">
        {err !== undefined && <ErrorBox error={err} />}
        <Field label="Email или телефон"><Input value={login} onChange={(e) => setLogin(e.target.value)} autoComplete="username" required /></Field>
        <Field label="Пароль"><Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" required /></Field>
        <Button type="submit" size="lg" loading={busy}>Войти</Button>
        <p className="text-center text-sm text-neutral-400">Нет аккаунта? <Link to="/register" className="text-white underline">Зарегистрироваться</Link></p>
      </form>
    </Shell>
  );
}

const countries = [["KZ", "Казахстан"], ["RU", "Россия"], ["UZ", "Узбекистан"], ["KG", "Кыргызстан"], ["US", "США"], ["DE", "Германия"]];

export function Register() {
  const [f, setF] = useState({ email: "", phone: "", password: "", display_name: "", country: "KZ", role: "listener", artist_name: "", label_name: "" });
  const [err, setErr] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const navigate = useNavigate();
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(undefined);
    try {
      const r = await api<TokenResp>("/v1/auth/register", { method: "POST", body: f });
      useAuth.getState().setSession(r);
      navigate(f.role === "listener" ? "/plans?welcome=1" : "/studio/releases");
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };
  return (
    <Shell title="Регистрация">
      <form onSubmit={submit} className="flex flex-col gap-4">
        {err !== undefined && <ErrorBox error={err} />}
        <div className="grid grid-cols-3 gap-2">
          {([["listener", "Слушатель"], ["artist", "Исполнитель"], ["label", "Лейбл"]] as const).map(([v, l]) => (
            <button type="button" key={v} onClick={() => setF({ ...f, role: v })}
              className={`cursor-pointer rounded-md border px-2 py-2 text-sm font-medium ${f.role === v ? "border-accent-500 bg-accent-500/10 text-white" : "border-white/10 text-neutral-400 hover:text-white"}`}>{l}</button>
          ))}
        </div>
        <Field label="Имя"><Input value={f.display_name} onChange={set("display_name")} required /></Field>
        <Field label="Email" hint="или телефон"><Input type="email" value={f.email} onChange={set("email")} autoComplete="email" /></Field>
        <Field label="Телефон"><Input value={f.phone} onChange={set("phone")} placeholder="+7…" autoComplete="tel" /></Field>
        <Field label="Пароль" hint="не короче 8 символов"><Input type="password" value={f.password} onChange={set("password")} minLength={8} autoComplete="new-password" required /></Field>
        <Field label="Страна" hint="от неё зависит доступность треков">
          <Select value={f.country} onChange={set("country")} className="w-full">
            {countries.map(([c, n]) => <option key={c} value={c}>{n}</option>)}
          </Select>
        </Field>
        {f.role === "artist" && <Field label="Сценическое имя"><Input value={f.artist_name} onChange={set("artist_name")} required /></Field>}
        {f.role === "label" && <Field label="Название лейбла"><Input value={f.label_name} onChange={set("label_name")} required /></Field>}
        <Button type="submit" size="lg" loading={busy}>Создать аккаунт</Button>
        <p className="text-center text-sm text-neutral-400">Уже есть аккаунт? <Link to="/login" className="text-white underline">Войти</Link></p>
      </form>
    </Shell>
  );
}
