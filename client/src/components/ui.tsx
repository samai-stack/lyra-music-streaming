// Базовые элементы интерфейса в духе shadcn/ui: cva-варианты + tailwind-merge.
import { cva, type VariantProps } from "class-variance-authority";
import { clsx, type ClassValue } from "clsx";
import { Loader2 } from "lucide-react";
import { forwardRef, useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes, type TextareaHTMLAttributes } from "react";
import { twMerge } from "tailwind-merge";

export const cn = (...v: ClassValue[]) => twMerge(clsx(v));

const button = cva(
  "inline-flex items-center justify-center gap-2 rounded-full font-semibold transition-colors disabled:opacity-50 disabled:pointer-events-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-400 cursor-pointer",
  {
    variants: {
      variant: {
        primary: "bg-accent-500 text-on-accent hover:bg-accent-400",
        secondary: "bg-white/10 text-white hover:bg-white/15",
        outline: "border border-white/25 text-white hover:border-white",
        ghost: "text-neutral-300 hover:text-white hover:bg-white/5",
        danger: "bg-red-600 text-white hover:bg-red-500",
      },
      size: { sm: "h-8 px-3 text-sm", md: "h-10 px-5 text-sm", lg: "h-12 px-7 text-base", icon: "h-9 w-9" },
    },
    defaultVariants: { variant: "primary", size: "md" },
  },
);

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement>, VariantProps<typeof button> { loading?: boolean }

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(({ className, variant, size, loading, children, disabled, ...p }, ref) => (
  <button ref={ref} className={cn(button({ variant, size }), className)} disabled={disabled || loading} {...p}>
    {loading && <Loader2 className="h-4 w-4 animate-spin" />}
    {children}
  </button>
));

export const Input = forwardRef<HTMLInputElement, InputHTMLAttributes<HTMLInputElement>>(({ className, ...p }, ref) => (
  <input
    ref={ref}
    className={cn("h-10 w-full rounded-md border border-white/10 bg-neutral-800 px-3 text-sm text-white placeholder:text-neutral-500 outline-none focus:border-accent-500", className)}
    {...p}
  />
));

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaHTMLAttributes<HTMLTextAreaElement>>(({ className, ...p }, ref) => (
  <textarea
    ref={ref}
    className={cn("w-full rounded-md border border-white/10 bg-neutral-800 px-3 py-2 text-sm text-white placeholder:text-neutral-500 outline-none focus:border-accent-500", className)}
    {...p}
  />
));

export const Select = forwardRef<HTMLSelectElement, SelectHTMLAttributes<HTMLSelectElement>>(({ className, ...p }, ref) => (
  <select ref={ref} className={cn("h-10 rounded-md border border-white/10 bg-neutral-800 px-3 text-sm text-white outline-none focus:border-accent-500", className)} {...p} />
));

export function Label({ children, hint }: { children: ReactNode; hint?: string }) {
  return (
    <span className="mb-1 block text-sm font-medium text-neutral-300">
      {children}
      {hint && <span className="ml-2 font-normal text-neutral-500">{hint}</span>}
    </span>
  );
}

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="block">
      <Label hint={hint}>{label}</Label>
      {children}
    </label>
  );
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cn("h-6 w-6 animate-spin text-neutral-400", className)} />;
}

export function Loading() {
  return <div className="flex h-64 items-center justify-center"><Spinner /></div>;
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-white/10 py-14 text-center">
      <p className="font-semibold text-white">{title}</p>
      {children && <div className="max-w-md text-sm text-neutral-400">{children}</div>}
    </div>
  );
}

export function ErrorBox({ error }: { error: unknown }) {
  const msg = error instanceof Error ? error.message : String(error);
  return <div className="rounded-md border border-red-500/30 bg-red-500/10 px-4 py-3 text-sm text-red-300">{msg}</div>;
}

/** Обложка с запасным градиентом, если картинки нет или она не загрузилась. */
export function Cover({ src, alt, className, round }: { src?: string; alt: string; className?: string; round?: boolean }) {
  const [broken, setBroken] = useState(false);
  const shape = round ? "rounded-full" : "rounded-md";
  if (!src || broken) {
    return (
      <div className={cn("cover-fallback flex items-center justify-center font-bold text-black/70", shape, className)} aria-label={alt}>
        {alt.slice(0, 1).toUpperCase()}
      </div>
    );
  }
  return <img src={src} alt={alt} className={cn("object-cover", shape, className)} onError={() => setBroken(true)} loading="lazy" />;
}

export function Badge({ children, tone = "neutral" }: { children: ReactNode; tone?: "neutral" | "amber" | "green" | "red" | "blue" }) {
  const tones = {
    neutral: "bg-white/10 text-neutral-300",
    amber: "bg-amber-500/15 text-amber-300",
    green: "bg-emerald-500/15 text-emerald-300",
    red: "bg-red-500/15 text-red-300",
    blue: "bg-sky-500/15 text-sky-300",
  };
  return <span className={cn("inline-flex items-center rounded px-2 py-0.5 text-xs font-medium", tones[tone])}>{children}</span>;
}

export function Modal({ open, onClose, title, children }: { open: boolean; onClose(): void; title: string; children: ReactNode }) {
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4" onMouseDown={onClose}>
      <div className="w-full max-w-md rounded-xl bg-neutral-900 p-6 shadow-2xl ring-1 ring-white/10" onMouseDown={(e) => e.stopPropagation()} role="dialog" aria-label={title}>
        <h2 className="mb-4 text-lg font-bold text-white">{title}</h2>
        {children}
      </div>
    </div>
  );
}

export function PageHeader({ title, subtitle, children }: { title: string; subtitle?: ReactNode; children?: ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 className="text-3xl font-bold text-white">{title}</h1>
        {subtitle && <p className="mt-1 text-sm text-neutral-400">{subtitle}</p>}
      </div>
      {children && <div className="flex items-center gap-2">{children}</div>}
    </div>
  );
}

export function Tabs<T extends string>({ value, onChange, items }: { value: T; onChange(v: T): void; items: { value: T; label: string }[] }) {
  return (
    <div className="mb-6 flex gap-2">
      {items.map((i) => (
        <button
          key={i.value}
          onClick={() => onChange(i.value)}
          className={cn("rounded-full px-4 py-1.5 text-sm font-medium transition-colors cursor-pointer", value === i.value ? "bg-white text-black" : "bg-white/10 text-white hover:bg-white/15")}
        >
          {i.label}
        </button>
      ))}
    </div>
  );
}
