// Логотип Lyra: четыре наклонных «звуковых» штриха с изломом-молнией и надпись.
// Цвет знака берётся из темы (--color-brand), поэтому меняется вместе с палитрой.

/** Только знак (для favicon, свёрнутого меню, аватарок). */
export function LogoMark({ className = "h-8 w-auto" }: { className?: string }) {
  // каждый штрих: вверх-вправо → короткий откат вниз → снова вверх-вправо
  const strokes = [
    { x: 4, y0: 52, h: 34 },
    { x: 22, y0: 58, h: 48 },
    { x: 40, y0: 61, h: 57 },
    { x: 58, y0: 54, h: 40 },
  ];
  return (
    <svg viewBox="0 0 90 64" className={className} aria-hidden="true" fill="none">
      {strokes.map((s, i) => {
        const top = s.y0 - s.h;
        const mid = s.y0 - s.h * 0.45;
        return (
          <path
            key={i}
            d={`M${s.x} ${s.y0} L${s.x + 10} ${mid} L${s.x + 14} ${mid + 7} L${s.x + 26} ${top}`}
            stroke="var(--color-brand)"
            strokeWidth="5"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        );
      })}
    </svg>
  );
}

/** Знак + надпись «Lyra». */
export function Logo({ className = "", size = "md" }: { className?: string; size?: "sm" | "md" | "lg" }) {
  const mark = { sm: "h-7", md: "h-9", lg: "h-14" }[size];
  const text = { sm: "text-xl", md: "text-2xl", lg: "text-4xl" }[size];
  return (
    <span className={`inline-flex items-center gap-2 ${className}`}>
      <LogoMark className={`${mark} glow-brand w-auto`} />
      <span className={`${text} font-extrabold tracking-tight text-white`}>Lyra</span>
    </span>
  );
}
