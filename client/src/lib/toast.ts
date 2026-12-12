import { create } from "zustand";

export interface Toast { id: number; text: string; kind: "info" | "error" | "success" }

interface ToastState {
  items: Toast[];
  push(text: string, kind?: Toast["kind"]): void;
  dismiss(id: number): void;
}

let seq = 0;
export const useToasts = create<ToastState>((set, get) => ({
  items: [],
  push: (text, kind = "info") => {
    const id = ++seq;
    set({ items: [...get().items, { id, text, kind }] });
    setTimeout(() => get().dismiss(id), 4500);
  },
  dismiss: (id) => set({ items: get().items.filter((t) => t.id !== id) }),
}));

export const toast = (text: string, kind?: Toast["kind"]) => useToasts.getState().push(text, kind);
export const toastError = (e: unknown) => toast(e instanceof Error ? e.message : String(e), "error");
