import { t } from '../i18n';
import { useEffect, useRef } from 'react';
import type { ReactNode, RefObject } from 'react';
import { Info, Plus, Trash2 } from 'lucide-react';
import { ReferenceLine } from 'recharts';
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

/** YScaleControls — переключатель авто/ручного масштаба оси Y.
 *  dataRange — границы данных; если задан, в ручном режиме показываются ползунки Min/Max. */
export function YScaleControls({ value, onChange, dataRange }: { value: YScale; onChange: (v: YScale) => void; dataRange?: [number, number] }) {
  const range = dataRange && Number.isFinite(dataRange[0]) && Number.isFinite(dataRange[1]) && dataRange[1] > dataRange[0] ? dataRange : undefined;
  const step = range ? niceStep(range[1] - range[0]) : 1;
  const num = (v: string, d: number) => (v.trim() === '' || !Number.isFinite(Number(v)) ? d : Number(v));
  const lo = range ? num(value.min, range[0]) : 0;
  const hi = range ? num(value.max, range[1]) : 0;
  const enable = (auto: boolean) => {
    if (auto || !range || value.min || value.max) return onChange({ ...value, auto });
    onChange({ auto, min: fmtNum(range[0], step), max: fmtNum(range[1], step) });
  };
  return (
    <div className="print-hide flex flex-wrap items-center gap-3 mb-2 text-[0.8571rem]">
      <span className="text-muted">{t('report.yScale')}:</span>
      <label className="flex items-center gap-1 h-[30px] cursor-pointer">
        <input type="checkbox" checked={value.auto} onChange={(e) => enable(e.target.checked)} />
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
          {range && (
            <span className="flex items-center gap-2" title={t('report.ySliderHint')}>
              <span className="text-muted">{t('report.ySlider')}:</span>
              <input type="range" aria-label={t('report.yMin')} className="w-28 accent-[var(--color-primary)]" min={range[0]} max={range[1]} step={step}
                value={Math.min(lo, range[1])} onChange={(e) => onChange({ ...value, min: fmtNum(Math.min(Number(e.target.value), hi - step), step) })} />
              <input type="range" aria-label={t('report.yMax')} className="w-28 accent-[var(--color-primary)]" min={range[0]} max={range[1]} step={step}
                value={Math.max(hi, range[0])} onChange={(e) => onChange({ ...value, max: fmtNum(Math.max(Number(e.target.value), lo + step), step) })} />
              <button type="button" className="btn-secondary btn-sm" onClick={() => onChange({ ...value, min: fmtNum(range[0], step), max: fmtNum(range[1], step) })}>
                {t('report.yFit')}
              </button>
            </span>
          )}
        </>
      )}
    </div>
  );
}

/** niceStep — шаг ползунка (~200 делений, округлён до 1/2/5·10^n). */
function niceStep(span: number): number {
  const raw = span / 200;
  if (!(raw > 0)) return 1;
  const p = Math.pow(10, Math.floor(Math.log10(raw)));
  const m = raw / p;
  return (m <= 1 ? 1 : m <= 2 ? 2 : m <= 5 ? 5 : 10) * p;
}

function fmtNum(v: number, step: number): string {
  const dec = Math.max(0, Math.min(6, -Math.floor(Math.log10(step))));
  return String(Number(v.toFixed(dec)));
}

/** XDomain — ручной домен непрерывной оси X ([min, max]) или null (авто по данным). */
export type XDomain = [number, number] | null;

/** XAxisOpts — параметры оси X для масштабирования/сдвига (только непрерывная ось). */
export interface XAxisOpts {
  value: XDomain;
  onChange: (v: XDomain) => void;
  dataRange?: [number, number];
}

/** resolveY — текущий числовой диапазон Y (ручной или по данным). */
function resolveY(v: YScale, dr?: [number, number]): [number, number] | undefined {
  let lo: number, hi: number;
  if (v.auto) {
    if (!dr) return undefined;
    [lo, hi] = dr;
  } else {
    lo = v.min !== '' && Number.isFinite(Number(v.min)) ? Number(v.min) : (dr?.[0] ?? 0);
    hi = v.max !== '' && Number.isFinite(Number(v.max)) ? Number(v.max) : (dr?.[1] ?? 1);
  }
  if (!Number.isFinite(lo) || !Number.isFinite(hi) || hi <= lo) return undefined;
  return [lo, hi];
}

function resolveX(x?: XAxisOpts): [number, number] | undefined {
  if (!x) return undefined;
  const d = x.value ?? x.dataRange;
  return d && Number.isFinite(d[0]) && Number.isFinite(d[1]) && d[1] > d[0] ? d : undefined;
}

function toYScale(lo: number, hi: number): YScale {
  const st = niceStep(Math.abs(hi - lo));
  return { auto: false, min: fmtNum(lo, st), max: fmtNum(hi, st) };
}

/** useLatest — ref с актуальным значением (для обработчиков, навешанных один раз). */
function useLatest<T>(v: T) {
  const r = useRef(v);
  r.current = v;
  return r;
}

/**
 * useWheelZoom — масштабирование колёсиком мыши.
 * Прокрутка вверх — приближение (сужение диапазона), вниз — отдаление.
 * Масштабирует ось Y относительно положения курсора; если передан xOpts
 * (непрерывная ось X) — одновременно масштабирует и X относительно курсора.
 */
export function useWheelZoom(
  ref: RefObject<HTMLDivElement | null>,
  value: YScale,
  onChange: (v: YScale) => void,
  dataRange?: [number, number],
  xOpts?: XAxisOpts,
) {
  const st = useLatest({ value, onChange, dataRange, xOpts });

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const handler = (e: WheelEvent) => {
      e.preventDefault();
      const { value: v, onChange: cb, dataRange: dr, xOpts: xo } = st.current;
      // deltaY > 0 (вниз) — отдаление на 10%, вверх — приближение на 10%
      const k = 1 + (e.deltaY > 0 ? 0.1 : -0.1);
      const rect = el.getBoundingClientRect();
      const yr = resolveY(v, dr);
      if (yr) {
        const [lo, hi] = yr;
        const relY = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
        // Верх контейнера соответствует hi, низ — lo
        const pivot = lo + (1 - relY) * (hi - lo);
        cb(toYScale(pivot - (pivot - lo) * k, pivot + (hi - pivot) * k));
      }
      const xr = resolveX(xo);
      if (xo && xr) {
        const [lo, hi] = xr;
        const relX = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
        const pivot = lo + relX * (hi - lo);
        const nlo = pivot - (pivot - lo) * k, nhi = pivot + (hi - pivot) * k;
        if (nhi - nlo > 1e-9) xo.onChange([nlo, nhi]);
      }
    };
    el.addEventListener('wheel', handler, { passive: false });
    return () => el.removeEventListener('wheel', handler);
  }, [ref, st]);
}

/**
 * usePan — сдвиг графика перетаскиванием с зажатой левой кнопкой мыши.
 * Сдвигает ось Y (переводит её в ручной режим min/max); если передан xOpts
 * (непрерывная ось X) — сдвигает и X. Перетаскивание начинается после смещения
 * курсора более чем на 3 px, поэтому обычные клики и тултипы не затрагиваются.
 */
export function usePan(
  ref: RefObject<HTMLDivElement | null>,
  value: YScale,
  onChange: (v: YScale) => void,
  dataRange?: [number, number],
  xOpts?: XAxisOpts,
) {
  const st = useLatest({ value, onChange, dataRange, xOpts });

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.cursor = 'grab';
    let cleanup: (() => void) | null = null;

    const onDown = (e: MouseEvent) => {
      if (e.button !== 0) return;
      // Не перехватываем элементы управления внутри графика (например, Brush recharts).
      const target = e.target as Element | null;
      if (target?.closest('.recharts-brush, input, button, select, textarea')) return;
      const { value: v, dataRange: dr, xOpts: xo } = st.current;
      const y0 = resolveY(v, dr);
      const x0 = resolveX(xo);
      if (!y0 && !x0) return;
      e.preventDefault(); // без выделения текста
      const sx = e.clientX, sy = e.clientY;
      const rect = el.getBoundingClientRect();
      const prevSelect = document.body.style.userSelect;
      let active = false;

      const onMove = (m: MouseEvent) => {
        const dx = m.clientX - sx, dy = m.clientY - sy;
        if (!active) {
          if (Math.abs(dx) < 3 && Math.abs(dy) < 3) return;
          active = true;
          document.body.style.userSelect = 'none';
          el.style.cursor = 'grabbing';
        }
        m.preventDefault();
        const cur = st.current;
        if (y0) {
          // Тянем вниз — данные смещаются вниз, т.е. диапазон уходит вверх.
          const sh = (dy / rect.height) * (y0[1] - y0[0]);
          cur.onChange(toYScale(y0[0] + sh, y0[1] + sh));
        }
        if (x0 && cur.xOpts) {
          const sh = (dx / rect.width) * (x0[1] - x0[0]);
          cur.xOpts.onChange([x0[0] - sh, x0[1] - sh]);
        }
      };
      const end = () => {
        window.removeEventListener('mousemove', onMove);
        window.removeEventListener('mouseup', end);
        document.body.style.userSelect = prevSelect;
        el.style.cursor = 'grab';
        cleanup = null;
      };
      window.addEventListener('mousemove', onMove);
      window.addEventListener('mouseup', end);
      cleanup = end;
    };

    el.addEventListener('mousedown', onDown);
    return () => {
      el.removeEventListener('mousedown', onDown);
      cleanup?.();
      el.style.cursor = '';
    };
  }, [ref, st]);
}

/** dataRangeOf — [min, max] конечных чисел или undefined. */
export function dataRangeOf(values: (number | null | undefined)[]): [number, number] | undefined {
  let lo = Infinity, hi = -Infinity;
  for (const v of values) {
    if (v == null || !Number.isFinite(v)) continue;
    if (v < lo) lo = v;
    if (v > hi) hi = v;
  }
  return lo < hi ? [lo, hi] : undefined;
}

// ---------- Пользовательские линии уровней ----------

export interface RefLine { id: string; label: string; value: string; color: string }
export const REF_LINE_COLORS = ['#d92d20', '#dc6803', '#1570ef', '#12b76a', '#7847c7'];

let refLineSeq = 0;

/** renderRefLines — элементы ReferenceLine для recharts (пустые/некорректные значения пропускаются). */
export function renderRefLines(lines: RefLine[]) {
  return lines
    .filter((l) => l.value.trim() !== '' && Number.isFinite(Number(l.value)))
    .map((l) => (
      <ReferenceLine key={l.id} y={Number(l.value)} stroke={l.color} strokeWidth={1.5} strokeDasharray="8 4" ifOverflow="extendDomain"
        label={{ value: l.label || l.value, fill: l.color, fontSize: 11, position: 'insideTopRight' }} />
    ));
}

/** RefLinesEditor — контролируемый редактор горизонтальных линий уровней на графике. */
export function RefLinesEditor({ lines, onChange }: { lines: RefLine[]; onChange: (v: RefLine[]) => void }) {
  const upd = (id: string, patch: Partial<RefLine>) => onChange(lines.map((l) => (l.id === id ? { ...l, ...patch } : l)));
  const add = () => onChange([...lines, { id: `rl${++refLineSeq}`, label: '', value: '', color: REF_LINE_COLORS[lines.length % REF_LINE_COLORS.length] }]);
  return (
    <div className="print-hide grid gap-2 mb-2 text-[0.8571rem]">
      <div className="flex items-center gap-3 flex-wrap">
        <span className="text-muted" title={t('refLines.hint')}>{t('refLines.title')}:</span>
        <button type="button" className="btn-secondary btn-sm" onClick={add}><Plus className="icon-sm" />{t('refLines.add')}</button>
        {lines.length === 0 && <span className="text-muted">{t('refLines.empty')}</span>}
      </div>
      {lines.map((l) => (
        <div key={l.id} className="flex items-center gap-2 flex-wrap">
          <input type="number" step="any" className="input input-sm w-28" placeholder={t('refLines.value')} aria-label={t('refLines.value')}
            value={l.value} onChange={(e) => upd(l.id, { value: e.target.value })} />
          <input className="input input-sm w-40" maxLength={30} placeholder={t('refLines.label')} aria-label={t('refLines.label')}
            value={l.label} onChange={(e) => upd(l.id, { label: e.target.value })} />
          <span className="flex items-center gap-1" role="group" aria-label={t('refLines.color')}>
            {REF_LINE_COLORS.map((c) => (
              <button key={c} type="button" title={c} aria-label={c} aria-pressed={l.color === c} onClick={() => upd(l.id, { color: c })}
                className={`w-5 h-5 rounded-full border-2 ${l.color === c ? 'border-[var(--color-text)]' : 'border-transparent'}`} style={{ background: c }} />
            ))}
            <input type="color" className="w-7 h-6 p-0 border-0 bg-transparent cursor-pointer" title={t('refLines.customColor')} aria-label={t('refLines.customColor')}
              value={l.color} onChange={(e) => upd(l.id, { color: e.target.value })} />
          </span>
          <button type="button" className="btn-icon" title={t('common.delete')} aria-label={t('common.delete')} onClick={() => onChange(lines.filter((x) => x.id !== l.id))}>
            <Trash2 className="icon-sm" />
          </button>
        </div>
      ))}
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
