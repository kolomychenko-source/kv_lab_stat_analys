import { t } from '../i18n';
import type { ReactNode } from 'react';
import { Info } from 'lucide-react';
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

/** Готовые шаблоны фильтрации выбросов для пользователей без статистической подготовки. */
export const OUTLIER_PRESETS: { id: string; opts: OutlierOpts }[] = [
  { id: 'none', opts: { outlierMethod: 'none', outlierK: 0, minDailyN: 0 } },
  { id: 'soft', opts: { outlierMethod: 'iqr', outlierK: 3, minDailyN: 5 } },
  { id: 'standard', opts: { outlierMethod: 'iqr', outlierK: 1.5, minDailyN: 5 } },
  { id: 'robust', opts: { outlierMethod: 'mad', outlierK: 3, minDailyN: 10 } },
  { id: 'strict', opts: { outlierMethod: 'mad', outlierK: 2.5, minDailyN: 10 } },
];

/** presetOf — шаблон, совпадающий с текущими параметрами, иначе «custom». */
export function presetOf(v: OutlierOpts): string {
  const k = v.outlierMethod === 'none' ? 0 : v.outlierK;
  const p = OUTLIER_PRESETS.find((x) => x.opts.outlierMethod === v.outlierMethod && x.opts.outlierK === k && x.opts.minDailyN === v.minDailyN);
  return p ? p.id : 'custom';
}

/** Подпись поля с иконкой-подсказкой (title). */
function InfoLabel({ label, info }: { label: string; info: string }) {
  return (
    <span className="inline-flex items-center gap-1 max-w-full">
      <span className="truncate">{label}</span>
      <span title={info} aria-label={info} className="inline-flex cursor-help text-muted hover:text-ink"><Info className="w-[14px] h-[14px]" /></span>
    </span>
  );
}

/** OutlierFields — шаблон, параметры фильтрации выбросов, минимальное N в день и пояснение выбранного метода.
 *  Рендерится внутри form-grid: шаблон и пояснение занимают всю строку. */
export function OutlierFields({ value, onChange, extra }: { value: OutlierOpts; onChange: (v: OutlierOpts) => void; /** Ячейка после полей (например, кнопка). */ extra?: ReactNode }) {
  const preset = presetOf(value);
  return (
    <>
      <Field className="col-span-full" label={<InfoLabel label={t('outlierPreset.label')} info={t('outlierPreset.info')} />} hint={t('outlierPreset.hint')}>
        <select className="input" value={preset} onChange={(e) => {
          const p = OUTLIER_PRESETS.find((x) => x.id === e.target.value);
          if (p) onChange({ ...p.opts });
        }}>
          {OUTLIER_PRESETS.map((p) => <option key={p.id} value={p.id}>{t(`outlierPreset.${p.id}`)}</option>)}
          <option value="custom" disabled={preset !== 'custom'}>{t('outlierPreset.custom')}</option>
        </select>
      </Field>
      <Field label={<InfoLabel label={t('report.outlierMethod')} info={t('report.outlierMethodInfo')} />} hint={t('report.outlierMethodHint')}>
        <select className="input" value={value.outlierMethod} onChange={(e) => onChange({ ...value, outlierMethod: e.target.value })}>
          {['none', 'iqr', 'mad'].map((m) => <option key={m} value={m}>{t(`outlierMethod.${m}`)}</option>)}
        </select>
      </Field>
      <Field label={<InfoLabel label={t('report.outlierK')} info={t('report.outlierKInfo')} />} hint={t('report.outlierKHint')}>
        <input type="number" min={0} step={0.1} className="input" disabled={value.outlierMethod === 'none'} value={value.outlierK}
          onChange={(e) => onChange({ ...value, outlierK: Math.max(0, Number(e.target.value) || 0) })} />
      </Field>
      <Field label={<InfoLabel label={t('report.minDailyN')} info={t('report.minDailyNInfo')} />} hint={t('report.minDailyNHint')}>
        <input type="number" min={0} step={1} className="input" value={value.minDailyN}
          onChange={(e) => onChange({ ...value, minDailyN: Math.max(0, Math.floor(Number(e.target.value) || 0)) })} />
      </Field>
      {extra}
      <div className="col-span-full flex gap-2 items-start rounded-[9px] bg-subtle px-3 py-2 text-[0.8571rem] text-muted">
        <Info className="w-4 h-4 shrink-0 mt-[1px]" />
        <span>
          <b className="text-ink">{t(`outlierMethod.${value.outlierMethod}`)}.</b> {t(`outlierMethod.desc.${value.outlierMethod}`)}
          {value.minDailyN > 0 && <> {t('report.minDailyNDesc', { n: value.minDailyN })}</>}
        </span>
      </div>
    </>
  );
}
