import { Play } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { usePlayer } from "../lib/player";
import type { PlayableTrack } from "../lib/types";
import { Cover } from "./ui";

export function Shelf({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
  return (
    <section className="mb-8">
      <div className="mb-3 flex items-end justify-between">
        <h2 className="text-xl font-bold text-white">{title}</h2>
        {action}
      </div>
      <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-6">{children}</div>
    </section>
  );
}

export function Card({ to, cover, coverNode, title, subtitle, round, onPlay }: { to: string; cover?: string; coverNode?: ReactNode; title: string; subtitle?: string; round?: boolean; onPlay?(): void }) {
  return (
    <Link to={to} className="group relative rounded-xl bg-white/[0.04] p-3 ring-1 ring-white/5 transition-colors hover:bg-white/[0.09] hover:ring-white/10">
      <div className="relative mb-3">
        {coverNode ?? <Cover src={cover} alt={title} round={round} className={`aspect-square w-full shadow-lg ${round ? "" : "rounded-lg"}`} />}
        {onPlay && (
          <button
            onClick={(e) => { e.preventDefault(); e.stopPropagation(); onPlay(); }}
            className="absolute bottom-2 right-2 flex h-11 w-11 translate-y-2 cursor-pointer items-center justify-center glow-accent rounded-full bg-accent-500 text-on-accent opacity-0 shadow-xl transition-all group-hover:translate-y-0 group-hover:opacity-100 hover:scale-105"
            aria-label={`Играть ${title}`}
          >
            <Play className="h-5 w-5 translate-x-px" fill="currentColor" />
          </button>
        )}
      </div>
      <p className="truncate font-semibold text-white">{title}</p>
      {subtitle && <p className="mt-1 line-clamp-2 text-sm text-neutral-400">{subtitle}</p>}
    </Link>
  );
}

/** Карточка трека: клик по кнопке играет всю полку начиная с этого трека. */
export function TrackCardTile({ tracks, index, context }: { tracks: PlayableTrack[]; index: number; context: string }) {
  const t = tracks[index];
  const play = usePlayer((s) => s.playList);
  return (
    <Card to={`/album/${t.albumId}`} cover={t.cover} title={t.title} subtitle={t.artists.map((a) => a.name).join(", ")} onPlay={() => play(tracks, index, context)} />
  );
}

export function PlayButton({ onClick, size = "lg" }: { onClick(): void; size?: "lg" | "md" }) {
  const cls = size === "lg" ? "h-14 w-14" : "h-11 w-11";
  return (
    <button onClick={onClick} className={`${cls} flex cursor-pointer items-center justify-center rounded-full bg-accent-500 text-on-accent shadow-lg hover:scale-105 hover:bg-accent-400`} aria-label="Играть">
      <Play className="h-6 w-6 translate-x-px" fill="currentColor" />
    </button>
  );
}
