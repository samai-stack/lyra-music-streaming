import { create } from "zustand";
import { persist } from "zustand/middleware";
import type { User } from "./types";

interface AuthState {
  access?: string;
  refresh?: string;
  user?: User;
  setSession(s: { access_token: string; refresh_token: string; user: User }): void;
  logout(): void;
}

export const useAuth = create<AuthState>()(
  persist(
    (set) => ({
      setSession: (s) => set({ access: s.access_token, refresh: s.refresh_token, user: s.user }),
      logout: () => set({ access: undefined, refresh: undefined, user: undefined }),
    }),
    { name: "lyra.auth" },
  ),
);

export const isPremium = (u?: User) => u?.plan === "premium";
