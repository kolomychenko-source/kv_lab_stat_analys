import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { AlertTriangle, Calculator } from 'lucide-react';
import { api } from '../lib/api';
import type { MonitoringBaselineResult, MonitoringConfig, MonitoringSeries } from '../lib/types';
import { t } from '../i18n';
import { fmtDate, isoDate } from '../lib/format';
import Modal from '../components/Modal';
import { ErrorBox, Field } from '../components/ui';

const addDays = (s: string, n: number) => { const d = new Date(`${s}T00:00:00`); d.setDate(d.getDate() + n); return isoDate(d); };
const spanDays = (a: string, b: string) => Math.round((new Date(`${b}T00:00:00`).getTime() - new Date(`${a}T00:00:00`).getTime()) / 86400000) + 1;

/** Диапазон собранных данных конфигурации и период последней базовой линии (по всем сериям). */
function dataSpan(series: MonitoringSeries[]) {
  const first = series.map((s) => s.firstDate.slice(0, 10)).sort()[0] ?? '';
  const last = series.map((s) => s.lastDate.slice(0, 10)).sort().pop() ?? '';
  const bls = series.map((s) => s.baseline).filter((b) => b != null);
  const blFrom = bls.map((b) => b!.baselineStart.slice(0, 10)).sort()[0] ?? '';
  const blTo = bls.map((b) => b!.baselineEnd.slice(0, 10)).sort().pop() ?? '';
  return { first, last, blFrom, blTo };
}

/**
 * Период по умолчанию: прежний период базовой линии; иначе — начало собранных данных и первая половина
 * диапазона (не больше 60 дней), чтобы после базового периода остались дни для EWMA/CUSUM.
 */
function defaultPeriod(span: ReturnType<typeof dataSpan>) {
  if (span.blFrom && span.blTo) return { from: span.blFrom, to: span.blTo };
  if (!span.first || !span.last) return { from: addDays(isoDate(new Date()), -60), to: addDays(isoDate(new Date()), -1) };
  const days = spanDays(span.first, span.last);
  if (days < 10) return { from: span.first, to: span.last };
  return { from: span.first, to: addDays(span.first, Math.min(60, Math.floor(days / 2)) - 1) };
}

/** Модалка расчёта базовых линий (μ₀, σ) всех серий конфигурации за выбранный период — со страницы карты. */
export default function MonitoringBaselineModal({ cfg, series, onClose }: { cfg: MonitoringConfig; series: MonitoringSeries[]; onClose: () => void }) {
  const qc = useQueryClient();
  const span = dataSpan(series);
  const [period, setPeriod] = useState(() => defaultPeriod(span));
  const [result, setResult] = useState<MonitoringBaselineResult | null>(null);
  const run = useMutation({
    mutationFn: async () => (await api.post<MonitoringBaselineResult>(`/monitoring/configs/${cfg.id}/baseline`, period)).data,
    onSuccess: (r) => {
      setResult(r);
      ['monitoring-stats', 'monitoring-alerts', 'monitoring-events', 'monitoring-series', 'monitoring-baselines', 'monitoring-configs']
        .forEach((k) => qc.invalidateQueries({ queryKey: [k] }));
    },
  });
  const valid = !!period.from && !!period.to && period.from <= period.to;
  // Б: базовый период покрывает все собранные данные — после него CUSUM копить не из чего
  const noAfter = !!span.last && valid && period.to >= span.last;
  const skipped = result?.series.filter((x) => x.status !== 'ok').length ?? 0;

  return (
    <Modal title={t('monitoring.blModalTitle')} onClose={onClose}
      footer={<>
        <button className="btn-secondary" onClick={onClose}>{t('common.close')}</button>
        <button className="btn" disabled={!valid || run.isPending} onClick={() => { setResult(null); run.mutate(); }}>
          <Calculator className="icon-sm" />{run.isPending ? t('common.loading') : t('monitoring.blModalRun')}
        </button>
      </>}>
      <div className="grid gap-3">
        <p className="sub m-0">{t('monitoring.blModalIntro')}</p>
        <span className="text-[0.8571rem] text-muted">
          {span.first ? t('monitoring.blModalData', { from: fmtDate(span.first), to: fmtDate(span.last) }) : t('monitoring.blModalNoData')}
        </span>
        <div className="form-grid grid-cols-2">
          <Field label={t('monitoring.baselineFrom')}>
            <input type="date" className="input" value={period.from} onChange={(e) => setPeriod({ ...period, from: e.target.value })} />
          </Field>
          <Field label={t('monitoring.baselineTo')}>
            <input type="date" className="input" value={period.to} onChange={(e) => setPeriod({ ...period, to: e.target.value })} />
          </Field>
        </div>
        {noAfter && (
          <div className="flex items-start gap-2 rounded-[9px] px-3 py-2 bg-subtle text-[0.8571rem]">
            <AlertTriangle className="icon-sm shrink-0 mt-0.5" />
            <span>{t('monitoring.blWarnNoAfter', { date: fmtDate(span.last) })}</span>
          </div>
        )}
        <ErrorBox error={run.error} />
        {result && (
          <div className="grid gap-1 text-[0.8571rem]">
            <span className="tag-ok w-fit">{t('monitoring.baselineRecalcResult', { saved: result.saved, total: result.series.length, recomputed: result.recomputed })}</span>
            {skipped > 0 && <span className="text-muted">{t('monitoring.blModalSkipped', { n: skipped, min: 5 })}</span>}
            {result.warning === 'no_data_after_period' && (
              <span className="tag-low w-fit whitespace-normal">
                {t('monitoring.blResultNoAfter', { to: fmtDate(result.to), last: result.lastDataDate ? fmtDate(result.lastDataDate) : '—' })}
              </span>
            )}
          </div>
        )}
      </div>
    </Modal>
  );
}
