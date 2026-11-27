import type { Flag } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtP } from '../lib/format';

const levelCls: Record<string, string> = { alert: 'tag-high', warn: 'tag-low', info: 'tag-info' };

function flagText(f: Flag) {
  const p: Record<string, string> = {};
  for (const [k, v] of Object.entries(f.params ?? {})) p[k] = k === 'pValue' ? fmtP(v) : fmt(v, 2);
  const code = f.code === 'INSUFFICIENT_N' && f.params && 'nA' in f.params ? 'INSUFFICIENT_N_PAIR' : f.code;
  return t(`flag.${code}`, p);
}

/** Список флагов (сигналов) анализа. */
export default function Flags({ flags, emptyOk = true }: { flags: Flag[] | null | undefined; emptyOk?: boolean }) {
  const list = Array.isArray(flags) ? flags : [];
  if (list.length === 0) return emptyOk ? <span className="tag-ok">{t('flags.none')}</span> : null;
  const order: Record<string, number> = { alert: 0, warn: 1, info: 2 };
  const sorted = [...list].sort((a, b) => (order[a.level] ?? 3) - (order[b.level] ?? 3));
  return (
    <ul className="grid gap-2 m-0 p-0 list-none">
      {sorted.map((f, i) => (
        <li key={i} className="flex items-start gap-2 text-[0.9286rem]">
          <span className={levelCls[f.level] ?? 'tag-muted'}>{t(`flagLevel.${f.level}`)}</span>
          <span>
            {f.scope && <b className="mr-1">[{f.scope}]</b>}
            {flagText(f)}
          </span>
        </li>
      ))}
    </ul>
  );
}
