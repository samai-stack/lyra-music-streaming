// Пользовательские настройки клиента (как «Настройки» в Spotify). Хранятся на устройстве.
import { create } from "zustand";
import { persist } from "zustand/middleware";

export type StreamQuality = "auto" | "low" | "normal" | "high";
export const qualityKbps: Record<Exclude<StreamQuality, "auto">, number> = { low: 96, normal: 160, high: 320 };

interface SettingsState {
  streamQuality: StreamQuality; // «Автоматически» — адаптивный выбор hls.js по скорости сети
  autoplay: boolean;            // когда очередь закончилась — играть похожие треки
  allowExplicit: boolean;       // false — треки с пометкой E пропускаются
  notifyReleases: boolean;      // всплывающие уведомления о новых релизах подписок
  shortcuts: boolean;           // горячие клавиши
  set(p: Partial<Omit<SettingsState, "set">>): void;
}

export const useSettings = create<SettingsState>()(
  persist(
    (set) => ({
      streamQuality: "auto",
      autoplay: true,
      allowExplicit: true,
      notifyReleases: true,
      shortcuts: true,
      set: (p) => set(p),
    }),
    { name: "lyra.settings" },
  ),
);
