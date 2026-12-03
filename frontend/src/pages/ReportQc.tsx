import { useState } from 'react';
import { Link } from 'react-router-dom';
import { FileSpreadsheet, ShieldCheck } from 'lucide-react';
import type { QcCompareRow, QcDay, QcLotChange, QcStatus, QcSummaryRow, Report, ReportQc } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, fmtSigned } from '../lib/format';
import DataTable, { Column } from '../components/DataTable';
import { ActionField, ErrorBox, Field, HelpBlock } from '../components/ui';

/** Блок «Контроль качества» отчёта за период (Этап 13.4): сводка, сравнение приборов, смены серий, CSV. */

export const QC_COLORS: Record<string, string> = { ok: '#12b76a', warning: '#f79009', reject: '#d92d20' };
const statusTag = (s: QcStatus) => (s === 'reject' ? 'tag-high' : s === 'warning' ? 'tag-low' : s === 'ok' ? 'tag-ok' : 'tag-muted');
const verdictTag = (v: string) =>
  v === 'confirmed' ? 'tag-high' : v === 'qc_only' || v === 'patient_only' ? 'tag-low' : v === 'none' ? 'tag-ok' : 'tag-muted';
const lvl = (l: number) => t('qc.level', { n: l });

/** Худший статус контроля за день по всем приборам — для маркеров на дневном графике. */
export function qcDayMap(days: QcDay[] | undefined): Map<string, { status: QcStatus; items: QcDay[] }> {
  const rank: Record<string, number> = { ok: 0, warning: 1, reject: 2 };
  const m = new Map<string, { status: QcStatus; items: QcDay[] }>();
  for (const d of days ?? []) {
    const cur = m.get(d.day);
    if (!cur) m.set(d.day, { status: d.status, items: [d] });
    else {
      cur.items.push(d);
      if ((rank[d.status] ?? 0) > (rank[cur.status] ?? 0)) cur.status = d.status;
    }
  }
  return m;
}

/** Смены серии одного прибора за день объединяются (уровни через запятую); одноимённые серии различаются #id ЛИС. */
function mergeLots(list: QcLotChange[]) {
  const m = new Map<string, { key: string; day: string; eq: string; levels: string; prev: string; lot: string }>();
  for (const c of list) {
    const same = c.seriesName.trim() === c.prevSeriesName.trim();
    const lot = same ? `${c.seriesName} #${c.seriesId}` : c.seriesName;
    const prev = same ? `${c.prevSeriesName} #${c.prevSeriesId}` : c.prevSeriesName;
    const key = `${c.equipmentId}:${c.day}`;
    const cur = m.get(key);
    if (!cur) { m.set(key, { key, day: c.day, eq: c.equipmentName || `#${c.equipmentId}`, levels: String(c.levelRank), prev, lot }); continue; }
    cur.levels += `, ${c.levelRank}`;
    if (!cur.lot.split('; ').includes(lot)) cur.lot += `; ${lot}`;
    if (!cur.prev.split('; ').includes(prev)) cur.prev += `; ${prev}`;
  }
  return [...m.values()];
}

const csvNum = (v: number | null | undefined, d = 3) => (v == null ? '' : String(Number(v.toFixed(d))).replace('.', ','));
const csvCell = (v: string | number) => {
  const s = String(v);
  return /[;"\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
};

function exportCsv(r: Report, q: ReportQc) {
  const lines: (string | number)[][] = [
    [`${r.testCode} ${r.testName}`, `${fmtDate(q.from)} — ${fmtDate(q.to)}`],
    [],
    [t('reportQc.csvSummary')],
    [t('qc.colEquipment'), t('qc.colLevel'), 'N', t('qc.colRemoved'), t('qc.colMean'), 'SD', 'CV, %', t('qc.lineTarget'), 'SD ' + t('qc.lineTarget'),
      t('qc.colBias'), t('qc.colMeanZ'), t('qc.colStatus'), t('qc.colViolations'), t('qc.colLastViolation')],
    ...q.summary.map((s) => [s.equipmentName, s.levelRank, s.n, s.removedN, csvNum(s.mean), csvNum(s.sd), csvNum(s.cv, 2), csvNum(s.targetMean), csvNum(s.targetSd),
      csvNum(s.biasPct, 2), csvNum(s.meanZ, 2), t(`qc.status_${s.status}`), Object.entries(s.violations ?? {}).map(([c, n]) => `${c}×${n}`).join(', '),
      s.lastViolation ? fmtDate(s.lastViolation) : '']),
    [],
    [t('reportQc.csvCompare'), `${t('reportQc.threshold')}: ${csvNum(q.thresholdPct, 2)}`],
    [t('qc.colEquipment'), t('reportQc.colQcBias'), t('reportQc.colQcRel'), t('reportQc.colQcZ'), t('reportQc.colQcStatus'), t('reportQc.colPatN'),
      t('reportQc.colPatMedian'), t('reportQc.colPatRel'), t('reportQc.colVerdict')],
    ...q.comparison.map((c) => [c.equipmentName, csvNum(c.qcBiasPct, 2), csvNum(c.qcRelPct, 2), csvNum(c.qcMeanZ, 2), t(`qc.status_${c.qcStatus}`),
      c.patientN, csvNum(c.patientMedian), csvNum(c.patientRelPct, 2), t(`reportQc.verdict_${c.verdict}`)]),
  ];
  const body = '\uFEFF' + lines.map((l) => l.map(csvCell).join(';')).join('\r\n');
  const url = URL.createObjectURL(new Blob([body], { type: 'text/csv;charset=utf-8' }));
  const a = document.createElement('a');
  a.href = url;
  a.download = `qc_${r.testCode}_${q.from}_${q.to}.csv`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  // отзыв ссылки после старта загрузки, иначе браузер теряет имя файла
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function ReportQcPanel({ r, data, error, loading, itemName, threshold, onThreshold }: {
  r: Report; data?: ReportQc; error: unknown; loading: boolean; itemName: string;
  threshold: string; onThreshold: (v: string) => void;
}) {
  const [thr, setThr] = useState(threshold);
  const link = data ? `/qc?test=${encodeURIComponent(r.testCode)}&from=${data.from}&to=${data.to}${data.equipmentId ? `&eq=${data.equipmentId}` : ''}` : '';

  const sumCols: Column<QcSummaryRow>[] = [
    { key: 'eq', value: (s) => s.equipmentName, title: t('qc.colEquipment'), render: (s) => s.equipmentName || `#${s.equipmentId}` },
    { key: 'lvl', value: (s) => s.levelRank, title: t('qc.colLevel'), render: (s) => lvl(s.levelRank) },
    { key: 'n', title: 'N', render: (s) => s.n, align: 'right' },
    { key: 'removedN', title: t('qc.colRemoved'), render: (s) => s.removedN, align: 'right' },
    { key: 'mean', title: t('qc.colMean'), render: (s) => fmt(s.mean, 3), align: 'right' },
    { key: 'sd', title: 'SD', render: (s) => fmt(s.sd, 3), align: 'right' },
    { key: 'cv', title: 'CV, %', render: (s) => fmt(s.cv, 1), align: 'right' },
    { key: 'target', value: (s) => s.targetMean, title: t('qc.colTarget'), render: (s) => (s.targetMean == null ? '—' : `${fmt(s.targetMean, 3)} ± ${fmt(s.targetSd, 3)}`), align: 'right' },
    { key: 'biasPct', title: t('qc.colBias'), render: (s) => fmtSigned(s.biasPct, 1), align: 'right' },
    { key: 'meanZ', title: t('qc.colMeanZ'), render: (s) => fmtSigned(s.meanZ, 2), align: 'right' },
    { key: 'status', value: (s) => s.status, title: t('qc.colStatus'), render: (s) => <span className={statusTag(s.status)}>{t(`qc.status_${s.status}`)}</span> },
    {
      key: 'viol', value: (s) => Object.values(s.violations ?? {}).reduce((a, b) => a + b, 0), title: t('qc.colViolations'),
      render: (s) => Object.entries(s.violations ?? {}).map(([c, n]) => `${c}×${n}`).join(', ') || '—',
    },
    { key: 'last', value: (s) => s.lastViolation, title: t('qc.colLastViolation'), render: (s) => (s.lastViolation ? fmtDate(s.lastViolation) : '—') },
  ];
  const cmpCols: Column<QcCompareRow>[] = [
    { key: 'eq', value: (c) => c.equipmentName, title: t('qc.colEquipment'), render: (c) => c.equipmentName || `#${c.equipmentId}` },
    { key: 'qcBiasPct', title: t('reportQc.colQcBias'), render: (c) => fmtSigned(c.qcBiasPct, 1), align: 'right' },
    { key: 'qcRelPct', title: t('reportQc.colQcRel'), render: (c) => fmtSigned(c.qcRelPct, 1), align: 'right' },
    { key: 'qcMeanZ', title: t('reportQc.colQcZ'), render: (c) => fmtSigned(c.qcMeanZ, 2), align: 'right' },
    { key: 'qcStatus', value: (c) => c.qcStatus, title: t('reportQc.colQcStatus'), render: (c) => <span className={statusTag(c.qcStatus)}>{t(`qc.status_${c.qcStatus}`)}</span> },
    { key: 'patientN', title: t('reportQc.colPatN'), render: (c) => c.patientN, align: 'right' },
    { key: 'patientMedian', title: t('reportQc.colPatMedian'), render: (c) => fmt(c.patientMedian), align: 'right' },
    { key: 'patientRelPct', title: t('reportQc.colPatRel'), render: (c) => fmtSigned(c.patientRelPct, 1), align: 'right' },
    {
      key: 'verdict', value: (c) => c.verdict, title: t('reportQc.colVerdict'),
      render: (c) => <span className={verdictTag(c.verdict)} title={t(`reportQc.verdictHint_${c.verdict}`)}>{t(`reportQc.verdict_${c.verdict}`)}</span>,
    },
  ];

  return (
    <div className="panel grid gap-3">
      <div className="flex justify-between flex-wrap gap-2 items-start">
        <h2 className="h2 flex items-center gap-2"><ShieldCheck className="icon-sm" />{t('reportQc.title')}</h2>
        {data?.monitored && data.points > 0 && (
          <div className="flex gap-2 flex-wrap print-hide">
            <Link className="btn-secondary" to={link}>{t('reportQc.open')}</Link>
            <button className="btn-secondary" title={t('reportQc.csvHint')} onClick={() => exportCsv(r, data)}><FileSpreadsheet className="icon-sm" />{t('reportQc.csv')}</button>
          </div>
        )}
      </div>
      <p className="sub m-0">{t('reportQc.hint')}</p>
      <ErrorBox error={error} />
      {loading && <div className="sub">{t('common.loading')}</div>}
      {data && !data.monitored && <div className="tag-muted w-fit whitespace-normal">{t('reportQc.notMonitored')}</div>}
      {data?.monitored && data.points === 0 && <div className="sub">{t('reportQc.noData')}</div>}
      {data?.monitored && data.points > 0 && (
        <>
          <div className="text-[0.8571rem] text-muted">
            {t('reportQc.points', { n: data.points, removed: data.removedN })}
            {r.equipment && <> · {t('reportQc.equipmentOnly', { name: r.equipment.name || `#${r.equipment.id}` })}</>}
          </div>
          <h3 className="font-semibold m-0">{t('reportQc.summaryTitle')}</h3>
          <DataTable tableId="report.qcSummary" columns={sumCols} rows={data.summary} rowKey={(s) => `${s.equipmentId}:${s.levelRank}`} fill={false} maxHeight={320} />
          <h3 className="font-semibold m-0">{t('reportQc.compareTitle')}</h3>
          <HelpBlock items={[
            { label: t('reportQc.compareTitle'), text: t('reportQc.compareHint') },
            ...(['confirmed', 'patient_only', 'qc_only', 'opposite', 'none'] as const).map((v) => ({ label: t(`reportQc.verdict_${v}`), text: t(`reportQc.verdictHint_${v}`) })),
          ]} />
          <div className="filter-row print-hide">
            <Field label={t('reportQc.threshold')}>
              <input className="input w-28" type="number" min={0.1} max={100} step={0.5} value={thr} onChange={(e) => setThr(e.target.value)}
                onBlur={() => thr !== threshold && onThreshold(thr)} onKeyDown={(e) => e.key === 'Enter' && onThreshold(thr)} />
            </Field>
            <ActionField><span className="sub">{t('reportQc.itemNote', { name: itemName })}</span></ActionField>
          </div>
          <DataTable tableId="report.qcCompare" columns={cmpCols} rows={data.comparison} rowKey={(c) => String(c.equipmentId)} fill={false} maxHeight={320} />
          {data.lotChanges.length > 0 && (
            <div>
              <h3 className="font-semibold m-0 mb-1">{t('reportQc.lotTitle')}</h3>
              <ul className="m-0 pl-5 text-[0.9286rem]">
                {mergeLots(data.lotChanges).map((c) => (
                  <li key={c.key}>{fmtDate(c.day)} — {t('reportQc.lotText', { eq: c.eq, level: c.levels, prev: c.prev, lot: c.lot })}</li>
                ))}
              </ul>
            </div>
          )}
        </>
      )}
    </div>
  );
}
