import { t } from '../i18n';
import { Field } from './ui';

export interface YScale { auto: boolean; min: string; max: string }
export const defaultYScale: YScale = { auto: true, min: '', max: '' };

/** yDomain — домен оси Y: авто или ручные границы (пустая граница = авто). */
export function yDomain(s: YScale): [number | string, number | string] {
  if (s.auto) return ['auto', 'auto'];
  const lo = s.min.trim() === '' ? NaN : Number(s.min);
  const hi = s.max.trim() === '' ? NaN : Number(s.max);
  return [Number.isFinite(lo) ? lo : 'auto', Number.isFinite(hi) ? hi : 'auto'];
}

/** YScaleControls — переключатель авто/ручного масштаба оси Y. */
export function YScaleControls({ value, onChange }: { value: YScale; onChange: (v: YScale) => void }) {
  return (
    <div className="flex flex-wrap items-center gap-3 mb-2 text-[0.8571rem]">
      <span className="text-muted">{t('report.yScale')}:</span>
      <label className="flex items-center gap-1 h-[30px] cursor-pointer">
        <input type="checkbox" checked={value.auto} onChange={(e) => onChange({ ...value, auto: e.target.checked })} />
        {t('report.yAuto')}
      </label>
      {!value.auto && (
        <>
          <label className="flex items-center gap-1">{t('report.yMin')}
            <input type="number" step="any" className="input input-sm w-24" value={value.min} onChange={(e) => onChange({ ...value, min: e.target.value })} />
          </label>
          <label className="flex items-center gap-1">{t('report.yMax')}
            <input type="number" step="any" className="input input-sm w-24" value={value.max} onChange={(e) => onChange({ ...value, max: e.target.value })} />
          </label>
        </>
      )}
    </div>
  );
}

export interface OutlierOpts { outlierMethod: string; outlierK: number; minDailyN: number }

/** OutlierFields — параметры фильтрации выбросов и минимального N в день. */
export function OutlierFields({ value, onChange }: { value: OutlierOpts; onChange: (v: OutlierOpts) => void }) {
  return (
    <>
      <Field label={t('report.outlierMethod')}>
        <select className="input" value={value.outlierMethod} onChange={(e) => onChange({ ...value, outlierMethod: e.target.value })}>
          {['none', 'iqr', 'mad'].map((m) => <option key={m} value={m}>{t(`outlierMethod.${m}`)}</option>)}
        </select>
      </Field>
      <Field label={t('report.outlierK')} hint={t('report.outlierKHint')}>
        <input type="number" min={0} step={0.1} className="input" disabled={value.outlierMethod === 'none'} value={value.outlierK}
          onChange={(e) => onChange({ ...value, outlierK: Math.max(0, Number(e.target.value) || 0) })} />
      </Field>
      <Field label={t('report.minDailyN')}>
        <input type="number" min={0} step={1} className="input" value={value.minDailyN}
          onChange={(e) => onChange({ ...value, minDailyN: Math.max(0, Math.floor(Number(e.target.value) || 0)) })} />
      </Field>
    </>
  );
}
