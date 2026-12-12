// Горячие клавиши плеера (включаются в «Настройках»). Не срабатывают, пока вы печатаете.
import { usePlayer } from "./player";
import { useSettings } from "./settings";
import { useUi } from "./ui";

export const SHORTCUTS: [string, string][] = [
  ["Пробел", "Играть / пауза"],
  ["→ / ←", "Перемотка на 10 секунд вперёд / назад"],
  ["Shift + → / ←", "Следующий / предыдущий трек"],
  ["↑ / ↓", "Громче / тише"],
  ["M", "Выключить / включить звук"],
  ["S", "Перемешивание"],
  ["R", "Режим повтора"],
  ["F", "Полноэкранный плеер"],
  ["/", "Перейти к поиску"],
  ["Esc", "Закрыть полноэкранный режим"],
];

let lastVolume = 0.8;

export function installShortcuts(): () => void {
  const onKey = (e: KeyboardEvent) => {
    if (!useSettings.getState().shortcuts || e.ctrlKey || e.metaKey || e.altKey) return;
    const el = e.target as HTMLElement;
    if (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName)) return;
    const p = usePlayer.getState();
    const has = p.queue.length > 0;
    switch (e.key) {
      case " ":
        if (el.tagName === "BUTTON") return; // пробел на кнопке нажимает саму кнопку
        if (has) { e.preventDefault(); p.toggle(); }
        break;
      case "ArrowRight":
        if (!has) return;
        e.preventDefault();
        if (e.shiftKey) p.next(); else p.seek(Math.min(p.duration, p.position + 10_000));
        break;
      case "ArrowLeft":
        if (!has) return;
        e.preventDefault();
        if (e.shiftKey) p.prev(); else p.seek(Math.max(0, p.position - 10_000));
        break;
      case "ArrowUp": e.preventDefault(); p.setVolume(Math.min(1, p.volume + 0.1)); break;
      case "ArrowDown": e.preventDefault(); p.setVolume(Math.max(0, p.volume - 0.1)); break;
      case "m": case "M": case "ь": case "Ь":
        if (p.volume > 0) { lastVolume = p.volume; p.setVolume(0); } else p.setVolume(lastVolume || 0.8);
        break;
      case "s": case "S": case "ы": case "Ы": p.setShuffle(!p.shuffle); break;
      case "r": case "R": case "к": case "К": p.cycleRepeat(); break;
      case "f": case "F": case "а": case "А": if (has) useUi.getState().setFullscreen(!useUi.getState().fullscreen); break;
      case "/": case ".": {
        const input = document.querySelector<HTMLInputElement>('input[aria-label="Поиск"]');
        if (input) { e.preventDefault(); input.focus(); }
        break;
      }
    }
  };
  window.addEventListener("keydown", onKey);
  return () => window.removeEventListener("keydown", onKey);
}
