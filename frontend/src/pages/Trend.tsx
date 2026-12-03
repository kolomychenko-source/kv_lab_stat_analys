import { useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { Brush, CartesianGrid, ComposedChart, Legend, Line, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { api } from '../lib/api';
import type { TrendPoint, TrendResult } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, fmtSigned } from '../lib/format';
import { useAgeRanges, useTests } from '../lib/hooks';
import DataTable, { Column } from '../components/DataTable';
import Flags from '../components/Flags';
import { ActionField, ErrorBox, Field, Kpi, PageHeader } from '../components/ui';
import { SexSelect } from '../components/Pickers';
import { defaultYScale, OutlierFields, OutlierOpts, YScale, YScaleControls, yDomain } from '../components/ChartControls';
import { TrendingUp } from 'lucide-react';

export default function Trend() {
  const [sp, setSp] = useSearchParams();
  const tests = useTests();
  const ranges = useAgeRanges();
  const [testCode, setTestCode] = useState(sp.get('test_code') ?? '');
  const [sex, setSex] = useState(Number(sp.get('sex') ?? 0));
  const [ageCode, setAgeCode] = useState(sp.get('age_range_code') ?? '');
  const [limit, setLimit] = useState(Number(sp.get('limit') ?? 26));
  const [opts, setOpts] = useState<OutlierOpts>({
    outlierMethod: sp.get('outlier_method') ?? 'none', outlierK: Number(sp.get('outlier_k') ?? 0) || 0, minDailyN: Number(sp.get('min_daily_n') ?? 0) || 0,
  });
  const [ewmaY, setEwmaY] = useState<YScale>(defaultYScale);
  const [cusumY, setCusumY] = useState<YScale>(defaultYScale);
  const applied = {
    test_code: sp.get('test_code') ?? '', sex: Number(sp.get('sex') ?? 0), age_range_code: sp.get('age_range_code') ?? '', limit: Number(sp.get('limit') ?? 26),
    outlier_method: sp.get('outlier_method') ?? '', outlier_k: sp.get('outlier_k') ?? '', min_daily_n: sp.get('min_daily_n') ?? '',
  };

  const q = useQuery({
    queryKey: ['trend', applied],
    enabled: !!applied.test_code,
    queryFn: async () => (await api.get<TrendResult>('/reports/trend', { params: {
      ...applied, age_range_code: applied.age_range_code || undefined,
      outlier_method: applied.outlier_method || undefined, outlier_k: applied.outlier_k || undefined, min_daily_n: applied.min_daily_n || undefined,
    } })).data,
  });

  const apply = () => {
    const p: Record<string, string> = { test_code: testCode, sex: String(sex), limit: String(limit) };
    if (ageCode) p.age_range_code = ageCode;
    if (opts.outlierMethod !== 'none') {
      p.outlier_method = opts.outlierMethod;
      if (opts.outlierK > 0) p.outlier_k = String(opts.outlierK);
    }
    if (opts.minDailyN > 0) p.min_daily_n = String(opts.minDailyN);
    setSp(p);
  };

  const res = q.data;
  const pts = res?.points ?? [];
  const chart = pts.map((p) => ({ ...p, label: fmtDate(p.dateFrom) }));
  const last = pts.length ? pts[pts.length - 1] : null;

  const cols: Column<TrendPoint>[] = [
    { key: 'period', value: (p) => p.dateFrom, title: t('trend.colPeriod'), render: (p) => <Link className="text-brand" to={`/reports/${p.reportId}`}>{fmtDate(p.dateFrom)} — {fmtDate(p.dateTo)}</Link> },
    { key: 'n', title: 'N', render: (p) => p.n, align: 'right' },
    { key: 'median', title: t('report.median'), render: (p) => fmt(p.median), align: 'right' },
    { key: 'shift', value: (p) => p.shiftPct, title: t('trend.colShift'), render: (p) => (p.shiftPct == null ? '—' : `${fmtSigned(p.shiftPct)}%`), align: 'right' },
    { key: 'z', title: 'z', render: (p) => fmt(p.z, 2), align: 'right' },
    { key: 'ewma', title: 'EWMA', render: (p) => fmt(p.ewma), align: 'right' },
    { key: 'pctHigh', title: t('report.pctHigh'), render: (p) => `${fmt(p.pctHigh, 1)}%`, align: 'right' },
    { key: 'pctLow', title: t('report.pctLow'), render: (p) => `${fmt(p.pctLow, 1)}%`, align: 'right' },
    { key: 'bias', value: (p) => p.biasIndex, title: t('report.biasIndex'), render: (p) => fmtSigned(p.biasIndex, 2), align: 'right' },
    { key: 'cusum', value: (p) => p.cusumPos, title: 'CUSUM +/−', render: (p) => `${fmt(p.cusumPos, 2)} / ${fmt(p.cusumNeg, 2)}`, align: 'right' },
    {
      key: 'viol', sortable: false, title: t('trend.colViolations'), render: (p) => p.isBaseline
        ? <span className="tag-info">{t('trend.baseline')}</span>
        : p.violations?.length
          ? <span className="flex flex-wrap gap-1">{p.violations.map((v) => <span key={v} className="tag-high">{t(`violation.${v}`)}</span>)}</span>
          : <span className="tag-ok">{t('trend.ok')}</span>,
    },
  ];

  return (
    <>
      <PageHeader title={t('trend.header')} sub={t('trend.sub')} />
      <div className="card p-4 mb-4 form-grid md:grid-cols-4">
        <Field label={t('reports.test')}>
          <select className="input" value={testCode} onChange={(e) => setTestCode(e.target.value)}>
            <option value="">{t('trend.chooseTest')}</option>
            {(tests.data ?? []).map((x) => <option key={x.id} value={x.code}>{x.code} — {x.name}</option>)}
          </select>
        </Field>
        <Field label={t('reports.sex')}><SexSelect value={sex} onChange={setSex} /></Field>
        <Field label={t('report.ageGroup')}>
          <select className="input" value={ageCode} onChange={(e) => setAgeCode(e.target.value)}>
            <option value="">{t('report.allAges')}</option>
            {(ranges.data ?? []).map((r) => <option key={r.id} value={r.code}>{r.name} ({r.ageFrom}–{r.ageTo})</option>)}
          </select>
        </Field>
        <Field label={t('trend.limit')}><input type="number" min={3} max={200} className="input" value={limit} onChange={(e) => setLimit(Number(e.target.value))} /></Field>
        <OutlierFields value={opts} onChange={setOpts}
          extra={<ActionField><button className="btn" disabled={!testCode} onClick={apply}><TrendingUp className="icon-sm" />{t('trend.show')}</button></ActionField>} />
      </div>
      <ErrorBox error={q.error} />
      {!applied.test_code && <div className="card p-8 text-center text-muted">{t('trend.hint')}</div>}
      {res && (
        <>
          <div className="grid gap-3 grid-cols-2 md:grid-cols-5 mb-4">
            <Kpi label={t('trend.points')} value={pts.length} />
            <Kpi label={t('trend.baselineMean')} value={fmt(res.baselineMean)} unit={t('trend.baselineN', { n: res.baselineN })} />
            <Kpi label={t('trend.baselineSd')} value={fmt(res.baselineSd)} />
            <Kpi label={t('trend.lastMedian')} value={fmt(last?.median)} tone={last && last.violations?.length ? 'bad' : 'ok'} />
            <Kpi label={t('trend.lastZ')} value={fmt(last?.z, 2)} tone={last?.z != null && Math.abs(last.z) >= 2 ? 'warn' : undefined} />
          </div>
          <div className="card p-4 mb-4">
            <div className="h2 mb-2">{t('report.flags')}</div>
            <Flags flags={res.flags} />
          </div>
          {pts.length > 0 && (
            <div className="grid gap-4 lg:grid-cols-2 mb-4">
              <div className="card p-4">
                <div className="h2 mb-2">{t('trend.ewmaChart')}</div>
                <div className="text-[0.8571rem] text-muted mb-2">{t('trend.ewmaHint', { lambda: res.lambda })}</div>
                <YScaleControls value={ewmaY} onChange={setEwmaY} />
                <ResponsiveContainer width="100%" height={330}>
                  <ComposedChart data={chart}>
                    <CartesianGrid stroke="var(--color-border)" />
                    <XAxis dataKey="label" fontSize={11} />
                    <YAxis fontSize={11} domain={yDomain(ewmaY)} allowDataOverflow={!ewmaY.auto} />
                    <Tooltip />
                    <Legend />
                    {res.baselineMean != null && <ReferenceLine y={res.baselineMean} stroke="#7847c7" strokeDasharray="4 4" label={{ value: 'μ0', fontSize: 11 }} />}
                    <Line dataKey="median" name={t('report.median')} stroke="#2f6fd6" dot />
                    <Line dataKey="ewma" name="EWMA" stroke="#d97706" dot={false} />
                    <Line dataKey="ucl" name="UCL" stroke="#d92d20" strokeDasharray="5 3" dot={false} />
                    <Line dataKey="lcl" name="LCL" stroke="#d92d20" strokeDasharray="5 3" dot={false} />
                    {chart.length > 2 && <Brush dataKey="label" height={25} stroke="#2f6fd6" />}
                  </ComposedChart>
                </ResponsiveContainer>
              </div>
              <div className="card p-4">
                <div className="h2 mb-2">{t('trend.cusumChart')}</div>
                <div className="text-[0.8571rem] text-muted mb-2">{t('trend.cusumHint', { k: res.cusumK, h: res.cusumH })}</div>
                <YScaleControls value={cusumY} onChange={setCusumY} />
                <ResponsiveContainer width="100%" height={330}>
                  <ComposedChart data={chart}>
                    <CartesianGrid stroke="var(--color-border)" />
                    <XAxis dataKey="label" fontSize={11} />
                    <YAxis fontSize={11} domain={yDomain(cusumY)} allowDataOverflow={!cusumY.auto} />
                    <Tooltip />
                    <Legend />
                    <ReferenceLine y={res.cusumH} stroke="#d92d20" strokeDasharray="5 3" label={{ value: 'H', fontSize: 11 }} />
                    <ReferenceLine y={-res.cusumH} stroke="#d92d20" strokeDasharray="5 3" />
                    <Line dataKey="cusumPos" name="CUSUM+" stroke="#d92d20" dot />
                    <Line dataKey="cusumNeg" name="CUSUM−" stroke="#2f6fd6" dot />
                    {chart.length > 2 && <Brush dataKey="label" height={25} stroke="#2f6fd6" />}
                  </ComposedChart>
                </ResponsiveContainer>
              </div>
            </div>
          )}
          <DataTable tableId="trend.points" columns={cols} rows={pts} rowKey={(p) => p.reportId} loading={q.isLoading} empty={t('trend.empty')} />
        </>
      )}
    </>
  );
}
