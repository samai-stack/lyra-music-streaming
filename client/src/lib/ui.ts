import { create } from "zustand";
import { persist } from "zustand/middleware";

/** Состояние раскладки интерфейса, которое помним между запусками. */
interface UiState {
  nowPlayingOpen: boolean;
  libraryFilter: "all" | "playlists" | "artists";
  libraryCollapsed: boolean;
  fullscreen: boolean;
  lyricsOpen: boolean;
  setLyricsOpen(v: boolean): void;
  librarySort: "recent" | "alpha";
  setLibrarySort(v: "recent" | "alpha"): void;
  toggleLibrary(): void;
  setFullscreen(v: boolean): void;
  toggleNowPlaying(): void;
  setLibraryFilter(f: UiState["libraryFilter"]): void;
}

export const useUi = create<UiState>()(
  persist(
    (set) => ({
      nowPlayingOpen: true,
      libraryFilter: "all",
      libraryCollapsed: false,
      fullscreen: false,
      lyricsOpen: false,
      setLyricsOpen: (lyricsOpen) => set({ lyricsOpen }),
      librarySort: "recent",
      setLibrarySort: (librarySort) => set({ librarySort }),
      toggleLibrary: () => set((s) => ({ libraryCollapsed: !s.libraryCollapsed })),
      setFullscreen: (fullscreen) => set({ fullscreen }),
      toggleNowPlaying: () => set((s) => ({ nowPlayingOpen: !s.nowPlayingOpen })),
      setLibraryFilter: (libraryFilter) => set({ libraryFilter }),
    }),
    { name: "lyra.ui", partialize: (s) => ({ nowPlayingOpen: s.nowPlayingOpen, libraryFilter: s.libraryFilter, libraryCollapsed: s.libraryCollapsed, librarySort: s.librarySort }) },
  ),
);
