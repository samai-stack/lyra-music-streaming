import { isDesktop } from "./platform";

/** Устойчивый идентификатор устройства (для сессий воспроизведения, офлайн-ключей и «продолжить на другом устройстве»). */
export function deviceId(): string {
  let id = localStorage.getItem("lyra.device");
  if (!id) {
    id = `dev_${isDesktop ? "desktop" : "web"}_${crypto.randomUUID().slice(0, 8)}`;
    localStorage.setItem("lyra.device", id);
  }
  return id;
}

export function deviceName(): string {
  const ua = navigator.userAgent;
  const os = /Windows/.test(ua) ? "Windows" : /Mac/.test(ua) ? "macOS" : /Android/.test(ua) ? "Android" : /iPhone|iPad/.test(ua) ? "iOS" : "Linux";
  return isDesktop ? `Приложение Lyra (${os})` : `Браузер (${os})`;
}

export function networkType(): "wifi" | "cellular" | "unknown" {
  const c = (navigator as Navigator & { connection?: { type?: string; effectiveType?: string } }).connection;
  if (!c) return "unknown";
  if (c.type === "cellular" || c.effectiveType === "3g" || c.effectiveType === "2g") return "cellular";
  return c.type === "wifi" ? "wifi" : "unknown";
}
