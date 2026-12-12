import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./api";
import { useAuth } from "./auth";
import { toast, toastError } from "./toast";
import type { Playlist } from "./types";

/** Какие из треков лайкнуты (GET /v1/me/likes/contains). */
export function useLiked(ids: string[]) {
  const authed = !!useAuth((s) => s.access);
  const key = [...new Set(ids)].sort().join(",");
  return useQuery({
    queryKey: ["likes-contains", key],
    queryFn: () => api<Record<string, boolean>>(`/v1/me/likes/contains?ids=${encodeURIComponent(key)}`),
    enabled: authed && key.length > 0,
    staleTime: 30_000,
  });
}

export function useToggleLike() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, liked }: { id: string; liked: boolean }) =>
      api(`/v1/me/likes/${id}`, { method: liked ? "DELETE" : "PUT" }),
    onMutate: ({ id, liked }) => {
      qc.setQueriesData<Record<string, boolean>>({ queryKey: ["likes-contains"] }, (old) =>
        old && id in old ? { ...old, [id]: !liked } : old,
      );
    },
    onSuccess: (_d, { liked }) => toast(liked ? "Удалено из любимых" : "Добавлено в любимые", "success"),
    onError: toastError,
    onSettled: () => {
      qc.invalidateQueries({ queryKey: ["likes-contains"] });
      qc.invalidateQueries({ queryKey: ["likes"] });
    },
  });
}

export function useFollowing(artistId?: string) {
  const authed = !!useAuth((s) => s.access);
  return useQuery({
    queryKey: ["follows-contains", artistId],
    queryFn: () => api<Record<string, boolean>>(`/v1/me/follows/contains?ids=${artistId}`).then((m) => !!m[artistId!]),
    enabled: authed && !!artistId,
  });
}

export function useToggleFollow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, name, following }: { id: string; name: string; following: boolean }) =>
      api(`/v1/me/follows/${id}`, following ? { method: "DELETE" } : { method: "PUT", body: { artist_name: name } }),
    onSuccess: (_d, v) => {
      toast(v.following ? `Вы отписались от ${v.name}` : `Вы подписаны на ${v.name}: сообщим о новых релизах`, "success");
      qc.invalidateQueries({ queryKey: ["follows-contains", v.id] });
      qc.invalidateQueries({ queryKey: ["follows"] });
    },
    onError: toastError,
  });
}

export function useMyPlaylists() {
  const authed = !!useAuth((s) => s.access);
  return useQuery({
    queryKey: ["my-playlists"],
    queryFn: () => api<{ items: Playlist[] }>("/v1/me/playlists").then((r) => r.items),
    enabled: authed,
  });
}

export function useAddToPlaylist() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ playlistId, trackId }: { playlistId: string; trackId: string; title: string }) =>
      api(`/v1/playlists/${playlistId}/tracks`, { method: "PATCH", body: { ops: [{ op: "add", track_id: trackId }] } }),
    onSuccess: (_d, v) => {
      toast(`Добавлено в «${v.title}»`, "success");
      qc.invalidateQueries({ queryKey: ["playlist", v.playlistId] });
    },
    onError: toastError,
  });
}
