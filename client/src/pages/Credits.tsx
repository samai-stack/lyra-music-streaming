import credits from "../credits.json";
import { Empty, PageHeader } from "../components/ui";

interface Credit { title: string; artist: string; license: string; license_url: string; source: string; source_url: string }

/** Свободная музыка требует указать авторов (CC-BY): список формирует сид. */
export function Credits() {
  const items = credits as Credit[];
  return (
    <div className="max-w-4xl pt-2">
      <PageHeader title="Авторы музыки и лицензии" subtitle="Вся музыка в демо-каталоге Lyra распространяется по свободным лицензиям. Спасибо авторам!" />
      {items.length === 0 && <Empty title="Список появится после загрузки демо-каталога">Запустите сид из папки seed/.</Empty>}
      <div className="overflow-hidden rounded-lg ring-1 ring-white/10">
        {items.map((c, i) => (
          <div key={i} className="grid grid-cols-[1fr_1fr_auto] gap-4 border-b border-white/5 px-4 py-3 text-sm last:border-0">
            <span className="text-white">«{c.title}»</span>
            <span className="text-neutral-300">{c.artist}</span>
            <span className="text-right text-neutral-400">
              <a href={c.license_url} target="_blank" rel="noreferrer" className="hover:text-white hover:underline">{c.license}</a>
              {" · "}
              <a href={c.source_url} target="_blank" rel="noreferrer" className="hover:text-white hover:underline">{c.source}</a>
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}
