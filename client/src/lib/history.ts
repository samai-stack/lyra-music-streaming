// «Недавно прослушанное»: последние треки и контексты на этом устройстве.
import { create } from "zustand";
import { persist } from "zustand/middleware";
import type { PlayableTrack } from "./types";

interface HistoryState {
  tracks: (PlayableTrack & { playedAt: number })[];
  push(t: PlayableTrack): void;
}

export const useHistory = create<HistoryState>()(
  persist(
    (set, get) => ({
      tracks: [],
      push: (t) => set({ tracks: [{ ...t, playedAt: Date.now() }, ...get().tracks.filter((x) => x.id !== t.id)].slice(0, 30) }),
    }),
    { name: "lyra.history" },
  ),
);
