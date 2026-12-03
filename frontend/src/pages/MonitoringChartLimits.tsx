import { useEffect, useState, type ReactNode } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ReferenceLine } from 'recharts';
import { Save, X } from 'lucide-react';
import { api } from '../lib/api';
import type { ChartLimit, ChartLimitKind, MonitoringConfig } from '../lib/types';
import { t } from '../i18n';
import { fmt } from '../lib/format';
import { ErrorBox } from '../components/ui';

/** Цвет пользовательских границ «мин–макс» на графиках мониторинга. */
export const LIMIT_COLOR = '#039855';

/** Сохранённая граница графика для пола (null — не задана). */
export function limitOf(cfg: MonitoringConfig, kind: ChartLimitKind, sex: string): ChartLimit | null {
  const l = cfg.chartLimits?.[kind]?.[sex as 'M' | 'F'];
  return l && (l.min != null || l.max != null) ? l : null;
}

/** Значения границы — для расчёта диапазона оси Y (масштаб/прокрутка). */
export const limitValues = (l: ChartLimit | null): number[] => (l ? [l.min, l.max].filter((v): v is number => v != null) : []);

/** Линии границ «мин–макс» для recharts (вызывать функцией внутри графика). */
export function limitLines(l: ChartLimit | null): ReactNode[] {
  if (!l) return [];
  const line = (key: string, y: number, label: string, position: 'insideTopLeft' | 'insideBottomLeft') => (
    <ReferenceLine key={key} y={y} stroke={LIMIT_COLOR} strokeWidth={1.5} strokeDasharray="8 3" ifOverflow="extendDomain"
      label={{ value: `${label} ${fmt(y, 3)}`, position, fontSize: 10, fill: LIMIT_COLOR }} />
  );
  return [
    ...(l.max != null ? [line('lim-max', l.max, t('monitoring.limitMax'), 'insideTopLeft')] : []),
    ...(l.min != null ? [line('lim-min', l.min, t('monitoring.limitMin'), 'insideBottomLeft')] : []),
  ];
}

type Draft = Record<string, { min: string; max: string }>;
const toStr = (v: number | null | undefined) => (v == null ? '' : String(v));
const toNum = (s: string): number | null => {
  const v = s.trim().replace(',', '.');
  return v === '' ? null : Number(v);
};

/**
 * Панель произвольных границ «мин–макс» графика по полу (сравнение анализаторов / карта медианы).
 * Значения хранятся в конфигурации (видны всем пользователям); изменять может администратор.
 */
export default function ChartLimitsEditor({ cfg, kind, sexes, canEdit }: {
  cfg: MonitoringConfig; kind: ChartLimitKind; sexes: string[]; canEdit: boolean;
}) {
  const qc = useQueryClient();
  const saved = (): Draft => Object.fromEntries(sexes.map((s) => {
    const l = limitOf(cfg, kind, s);
    return [s, { min: toStr(l?.min), max: toStr(l?.max) }];
  }));
  const [draft, setDraft] = useState<Draft>(saved);
  const savedKey = JSON.stringify(saved());
  useEffect(() => { setDraft(JSON.parse(savedKey)); }, [savedKey]);

  const parsed = Object.fromEntries(sexes.map((s) => [s, { min: toNum(draft[s]?.min ?? ''), max: toNum(draft[s]?.max ?? '') }]));
  const badSex = sexes.find((s) => {
    const { min, max } = parsed[s];
    return (min != null && !Number.isFinite(min)) || (max != null && !Number.isFinite(max)) || (min != null && max != null && min > max);
  });
  const dirty = JSON.stringify(draft) !== savedKey;

  const save = useMutation({
    mutationFn: async (next: Record<string, ChartLimit>) => {
      const body = { ...(cfg.chartLimits ?? {}), [kind]: next };
      return (await api.put<MonitoringConfig>(`/monitoring/configs/${cfg.id}/chart-limits`, body)).data;
    },
    onSuccess: (c) => {
      qc.setQueryData<MonitoringConfig[]>(['monitoring-configs'], (l) => l?.map((x) => (x.id === c.id ? c : x)));
      qc.invalidateQueries({ queryKey: ['monitoring-configs'] });
    },
  });
  const anySaved = sexes.some((s) => limitOf(cfg, kind, s));
  if (!canEdit && !anySaved) return null;

  const sexLabel = (s: string) => t(s === 'M' ? 'monitoring.males' : s === 'F' ? 'monitoring.females' : 'monitoring.sexBoth');
  return (
    <div className="flex flex-wrap items-end gap-x-4 gap-y-2 rounded-[9px] px-3 py-2 bg-subtle text-[0.8571rem]">
      <span className="font-semibold flex items-center gap-2" title={t('monitoring.limitsHint')}>
        <span className="inline-block w-5 border-t-2 border-dashed" style={{ borderColor: LIMIT_COLOR }} />{t('monitoring.limitsTitle')}
      </span>
      {sexes.map((s) => (
        <div key={s} className="flex items-center gap-2">
          <span className="text-muted">{sexLabel(s)}:</span>
          {canEdit ? (
            <>
              <input className="input w-24" inputMode="decimal" placeholder={t('monitoring.limitMin')} aria-label={`${sexLabel(s)} ${t('monitoring.limitMin')}`}
                value={draft[s]?.min ?? ''} onChange={(e) => setDraft({ ...draft, [s]: { ...draft[s], min: e.target.value } })} />
              <span className="text-muted">—</span>
              <input className="input w-24" inputMode="decimal" placeholder={t('monitoring.limitMax')} aria-label={`${sexLabel(s)} ${t('monitoring.limitMax')}`}
                value={draft[s]?.max ?? ''} onChange={(e) => setDraft({ ...draft, [s]: { ...draft[s], max: e.target.value } })} />
            </>
          ) : (
            <span>{toStr(limitOf(cfg, kind, s)?.min) || '—'} — {toStr(limitOf(cfg, kind, s)?.max) || '—'}</span>
          )}
        </div>
      ))}
      {canEdit && (
        <div className="flex items-center gap-2">
          <button className="btn" disabled={!dirty || !!badSex || save.isPending}
            onClick={() => save.mutate(Object.fromEntries(sexes.map((s) => [s, parsed[s] as ChartLimit])))}>
            <Save className="icon-sm" />{save.isPending ? t('common.loading') : t('common.save')}
          </button>
          {anySaved && (
            <button className="btn-secondary" disabled={save.isPending} title={t('monitoring.limitsClearHint')}
              onClick={() => save.mutate({})}>
              <X className="icon-sm" />{t('monitoring.limitsClear')}
            </button>
          )}
          {save.isSuccess && !dirty && <span className="tag-ok">{t('monitoring.limitsSaved')}</span>}
        </div>
      )}
      {badSex && <span className="text-danger w-full">{t('monitoring.limitsBad', { sex: sexLabel(badSex) })}</span>}
      <div className="w-full"><ErrorBox error={save.error} /></div>
    </div>
  );
}
