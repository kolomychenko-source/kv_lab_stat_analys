import { t } from '../i18n';

export const fmt = (v: number | null | undefined, d = 2) =>
  v == null || Number.isNaN(v) ? '—' : Number(v).toLocaleString('ru-RU', { maximumFractionDigits: d, minimumFractionDigits: 0 });

export const fmtSigned = (v: number | null | undefined, d = 1) => (v == null ? '—' : (v > 0 ? '+' : '') + fmt(v, d));

export const fmtP = (p: number | null | undefined) => (p == null ? '—' : p < 0.001 ? '<0.001' : fmt(p, 3));

/** ISO YYYY-MM-DD → dd.MM.yyyy */
export const fmtDate = (s?: string | null) => {
  if (!s) return '—';
  const d = s.slice(0, 10).split('-');
  return d.length === 3 ? `${d[2]}.${d[1]}.${d[0]}` : s;
};

export const fmtDateTime = (s?: string | null) => (s ? new Date(s).toLocaleString('ru-RU') : '—');

export const sexLabel = (s: number) => t(`sex.${s}`);

export const isoDate = (d: Date) => {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
};
