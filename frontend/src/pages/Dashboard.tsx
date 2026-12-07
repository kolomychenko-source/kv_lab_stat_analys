import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { RefreshCw } from 'lucide-react';
import { api } from '../lib/api';
import { t } from '../i18n';
import { fmt, fmtDateTime, isoDate } from '../lib/format';
import type { DashCell, DashLotChange, DashReject, DashboardResponse, Light, MonitoringAlert, UnconfirmedRow } from '../lib/types';
import { ErrorBox, HelpBlock, Kpi, PageHeader } from '../components/ui';
import DataTable, { type Column } from '../components/DataTable';
import { CollapsibleSection, useCollapsed } from '../components/Collapsible';

const DAYS = [1, 7, 14, 30];
/** Автообновление: дашборд показывает актуальное состояние контроля. */
const REFRESH_MS = 5 * 60 * 1000;

const lightCls: Record<Light, string> = {
  green: 'bg-success-soft text-success border-success',
  yellow: 'bg-warning-soft text-warning border-warning',
  red: 'bg-danger-soft text-danger border-danger',
  grey: 'bg-subtle text-muted border-line',
};
const lightDot: Record<Light, string> = { green: '🟢', yellow: '🟡', red: '🔴', grey: '⚪' };
const reasonText = (r: string) => t(`dashboard.reason_${r}`);

/** Дата начала периода для перехода в «Контроль качества» (не меньше 7 дней — чтобы был виден контекст). */
const qcFrom = (days: number) => isoDate(new Date(Date.now() - Math.max(days, 7) * 86400000));

export default function Dashboard() {
  const navigate = useNavigate();
  const [sp, setSp] = useSearchParams();
  const days = DAYS.includes(Number(sp.get('days'))) ? Number(sp.get('days')) : 7;
  const [isCollapsed, toggle] = useCollapsed('dashboard.collapsed');
  const q = useQuery({
    queryKey: ['dashboard', days],
    queryFn: async () => (await api.get<DashboardResponse>('/dashboard', { params: { days } })).data,
    refetchInterval: REFRESH_MS,
  });
  const d = q.data?.dashboard;
  const alerts = q.data?.alerts;
  const openQc = (test: string, eq?: number) => {
    const p = new URLSearchParams({ test, from: qcFrom(days) });
    if (eq) p.set('eq', String(eq));
    navigate(`/qc?${p}`);
  };
  // Столбцы светофора — только приборы, по которым есть хотя бы одна непустая ячейка
  const equipment = d?.equipment ?? [];
  const cellOf = useMemo(() => {
    const m = new Map<string, DashCell>();
    for (const x of d?.tests ?? []) for (const c of x.cells) m.set(`${x.testCode}|${c.equipmentId}`, c);
    return m;
  }, [d]);
  const u = d?.unconfirmed;

  const cellTitle = (c: DashCell) => [
    `${c.equipmentName}: ${t(`dashboard.light_${c.light}`)}`,
    ...c.reasons.map(reasonText),
    c.lastQcAt ? t('dashboard.lastQc', { at: fmtDateTime(c.lastQcAt), status: c.lastQcStatus ? t(`qc.status_${c.lastQcStatus}`) : '' }) : t('dashboard.noQc'),
    c.lastQcRules?.length ? t('dashboard.rules', { rules: c.lastQcRules.join(', ') }) : '',
    c.lotChangedAt ? t('dashboard.lotChangedAt', { at: fmtDateTime(c.lotChangedAt) }) : '',
    c.results ? t('dashboard.cellResults', { n: c.results, u: c.unconfirmed }) : '',
  ].filter(Boolean).join('\n');

  const unconfCols: Column<UnconfirmedRow>[] = [
    { key: 'test', title: t('dashboard.colTest'), render: (r) => <span><b>{r.testCode}</b> {r.name}</span>, value: (r) => r.testCode, filterType: 'values', wrap: true },
    { key: 'eq', title: t('dashboard.colEquipment'), render: (r) => r.equipmentName || r.equipmentId, value: (r) => r.equipmentName, filterType: 'values' },
    { key: 'results', title: t('dashboard.colResults'), render: (r) => r.results, align: 'right', filterType: 'number' },
    { key: 'unconfirmed', title: t('dashboard.colUnconfirmed'), render: (r) => <b className="text-danger">{r.unconfirmed}</b>, align: 'right', filterType: 'number' },
    { key: 'pct', title: '%', render: (r) => fmt(r.results ? (100 * r.unconfirmed) / r.results : null, 1), value: (r) => (r.results ? r.unconfirmed / r.results : 0), align: 'right', filterType: 'number' },
    { key: 'noQcGap', title: reasonText('no_qc_gap'), render: (r) => r.noQcGap || '—', align: 'right', filterType: 'number' },
    { key: 'qcRejected', title: reasonText('qc_rejected'), render: (r) => r.qcRejected || '—', align: 'right', filterType: 'number' },
    { key: 'lotNoQc', title: reasonText('lot_no_qc'), render: (r) => r.lotNoQc || '—', align: 'right', filterType: 'number' },
    { key: 'first', title: t('dashboard.colFirst'), render: (r) => fmtDateTime(r.first), value: (r) => r.first, filterType: 'none' },
    { key: 'last', title: t('dashboard.colLast'), render: (r) => fmtDateTime(r.last), value: (r) => r.last, filterType: 'none' },
  ];
  const rejectCols: Column<DashReject>[] = [
    { key: 'at', title: t('dashboard.colAt'), render: (r) => fmtDateTime(r.at), value: (r) => r.at, filterType: 'none' },
    { key: 'test', title: t('dashboard.colTest'), render: (r) => <span>{r.testCode}{r.qcTestCode && r.qcTestCode !== r.testCode ? <span className="text-muted"> ({t('dashboard.viaAlias', { code: r.qcTestCode })})</span> : null}</span>, value: (r) => r.testCode, filterType: 'values' },
    { key: 'eq', title: t('dashboard.colEquipment'), render: (r) => r.equipmentName || r.equipmentId, value: (r) => r.equipmentName, filterType: 'values' },
    { key: 'rules', title: t('dashboard.colRules'), render: (r) => r.rules.join(', '), value: (r) => r.rules.join(', '), filterType: 'text' },
    { key: 'levels', title: t('dashboard.colLevels'), render: (r) => r.levels.join(', '), value: (r) => r.levels.join(', '), filterType: 'none' },
    { key: 'resolved', title: t('dashboard.colResolved'), render: (r) => r.resolved ? <span className="tag-ok">{t('dashboard.resolvedYes')}</span> : <span className="tag-high">{t('dashboard.resolvedNo')}</span>, value: (r) => (r.resolved ? t('dashboard.resolvedYes') : t('dashboard.resolvedNo')), filterType: 'values' },
  ];
  const lotCols: Column<DashLotChange>[] = [
    { key: 'openedAt', title: t('dashboard.colAt'), render: (r) => fmtDateTime(r.openedAt), value: (r) => r.openedAt, filterType: 'none' },
    { key: 'eq', title: t('dashboard.colEquipment'), render: (r) => r.equipmentName || r.equipmentId, value: (r) => r.equipmentName, filterType: 'values' },
    { key: 'test', title: t('dashboard.colTest'), render: (r) => r.testCode || <span className="text-muted">{t('dashboard.allTests')}</span>, value: (r) => r.testCode, filterType: 'values' },
    { key: 'reagent', title: t('dashboard.colReagent'), render: (r) => r.reagentName, filterType: 'text', wrap: true },
    { key: 'lot', title: t('dashboard.colLot'), render: (r) => <span className="font-mono">{r.prevLotNo ? `${r.prevLotNo} → ` : ''}{r.lotNo}</span>, value: (r) => r.lotNo, filterType: 'text' },
    { key: 'needsQc', title: t('dashboard.colNeedsQc'), render: (r) => r.needsQc
      ? <span className="tag-low" title={r.testsNoQc.join(', ')}>{t('dashboard.needsQcYes', { tests: r.testsNoQc.join(', ') })}</span>
      : <span className="tag-ok">{t('dashboard.needsQcNo')}</span>, value: (r) => (r.needsQc ? 1 : 0), filterType: 'none', wrap: true },
  ];
  const alertCols: Column<MonitoringAlert>[] = [
    { key: 'date', title: t('dashboard.colDate'), render: (a) => a.statDate.slice(0, 10).split('-').reverse().join('.'), value: (a) => a.statDate, filterType: 'none' },
    { key: 'sev', title: t('dashboard.colSeverity'), render: (a) => <span className={a.severity === 'critical' ? 'tag-high' : 'tag-low'}>{t(`monitoring.severity_${a.severity}`)}</span>, value: (a) => a.severity, filterType: 'values' },
    { key: 'type', title: t('dashboard.colAlert'), render: (a) => t(`monitoring.alertType_${a.alertType}`), value: (a) => a.alertType, filterType: 'values', wrap: true },
    { key: 'eq', title: t('dashboard.colEquipment'), render: (a) => a.equipmentName || '—', value: (a) => a.equipmentName, filterType: 'values' },
    { key: 'qc', title: t('dashboard.colQcSameDay'), render: (a) => a.qcStatus ? `${t(`qc.status_${a.qcStatus}`)}${a.qcRules?.length ? ` (${a.qcRules.join(', ')})` : ''}` : '—', value: (a) => a.qcStatus ?? '', filterType: 'values' },
  ];

  const lights = d?.lights ?? {};
  return (
    <>
      <PageHeader title={t('dashboard.header')} sub={d ? t('dashboard.sub', { at: fmtDateTime(d.generatedAt), gap: d.maxGapHours }) : t('dashboard.subLoading')}
        actions={<>
          <div className="flex gap-1" role="radiogroup" aria-label={t('dashboard.period')}>
            {DAYS.map((n) => (
              <button key={n} type="button" className={n === days ? 'btn btn-sm' : 'btn-secondary btn-sm'}
                onClick={() => { const p = new URLSearchParams(sp); if (n === 7) p.delete('days'); else p.set('days', String(n)); setSp(p, { replace: true }); }}>
                {t(`dashboard.days_${n}`)}
              </button>
            ))}
          </div>
          <button type="button" className="btn-secondary btn-sm" disabled={q.isFetching} onClick={() => q.refetch()}>
            <RefreshCw className="icon-sm" />{t('dashboard.refresh')}
          </button>
        </>} />
      <ErrorBox error={q.error} />
      {q.isLoading && <div className="card p-5 text-muted">{t('common.loading')}</div>}
      {d && (
        <div className="grid gap-4">
          <div className="grid gap-3 grid-cols-2 md:grid-cols-3 xl:grid-cols-6">
            <Kpi label={t('dashboard.kpiRed')} value={lights.red ?? 0} tone={(lights.red ?? 0) > 0 ? 'bad' : undefined} help={t('dashboard.light_red_help')} />
            <Kpi label={t('dashboard.kpiYellow')} value={lights.yellow ?? 0} tone={(lights.yellow ?? 0) > 0 ? 'warn' : undefined} help={t('dashboard.light_yellow_help')} />
            <Kpi label={t('dashboard.kpiGreen')} value={lights.green ?? 0} tone="ok" help={t('dashboard.light_green_help')} />
            <Kpi label={t('dashboard.kpiGrey')} value={lights.grey ?? 0} help={t('dashboard.light_grey_help')} />
            <Kpi label={t('dashboard.kpiUnconfirmed')} value={u?.unconfirmed ?? 0} tone={(u?.unconfirmed ?? 0) > 0 ? 'bad' : 'ok'}
              unit={t('dashboard.kpiUnconfirmedUnit', { n: u?.results ?? 0, days })} help={t('dashboard.kpiUnconfirmedHelp', { gap: d.maxGapHours })} />
            <Kpi label={t('dashboard.kpiAlerts')} value={`${alerts?.counts.critical ?? 0} / ${alerts?.counts.warning ?? 0}`}
              tone={(alerts?.counts.critical ?? 0) > 0 ? 'bad' : (alerts?.counts.warning ?? 0) > 0 ? 'warn' : undefined} unit={t('dashboard.kpiAlertsUnit')} />
          </div>

          <HelpBlock title={t('dashboard.helpTitle')} items={[
            { label: t('dashboard.helpPeriodLabel'), text: t('dashboard.helpPeriod') },
            { label: `${lightDot.red} ${t('dashboard.light_red')}`, text: t('dashboard.light_red_help') },
            { label: `${lightDot.yellow} ${t('dashboard.light_yellow')}`, text: t('dashboard.light_yellow_help', { gap: d.maxGapHours }) },
            { label: `${lightDot.green} ${t('dashboard.light_green')}`, text: t('dashboard.light_green_help') },
            { label: `${lightDot.grey} ${t('dashboard.light_grey')}`, text: t('dashboard.light_grey_help') },
            { label: t('dashboard.helpUnconfirmedLabel'), text: t('dashboard.helpUnconfirmed', { gap: d.maxGapHours }) },
          ]} />

          <CollapsibleSection title={t('dashboard.lightsTitle')} collapsed={isCollapsed('lights')} onToggle={() => toggle('lights')}>
            {d.tests.length === 0 ? <div className="text-muted">{t('dashboard.noTests')}</div> : (
              <div className="overflow-auto max-h-[60vh]">
                <table className="text-[0.9286rem] border-separate border-spacing-1">
                  <thead>
                    <tr>
                      <th className="text-left font-medium text-muted px-2 sticky left-0 bg-[var(--color-surface)]">{t('dashboard.colTest')}</th>
                      {equipment.map((e) => <th key={e.id} className="font-medium text-muted px-2 min-w-[110px]">{e.name || `id ${e.id}`}</th>)}
                    </tr>
                  </thead>
                  <tbody>
                    {d.tests.map((x) => (
                      <tr key={x.testCode}>
                        <td className="px-2 sticky left-0 bg-[var(--color-surface)]">
                          <button type="button" className="text-left hover:underline" onClick={() => openQc(x.testCode)} title={t('dashboard.openQc')}>
                            {lightDot[x.light]} <b>{x.testCode}</b> <span className="text-muted">{x.name}</span>
                          </button>
                          {x.qcAliases?.length > 0 && <div className="text-[0.8571rem] text-muted">{t('dashboard.aliases', { codes: x.qcAliases.join(', ') })}</div>}
                        </td>
                        {equipment.map((e) => {
                          const c = cellOf.get(`${x.testCode}|${e.id}`);
                          if (!c) return <td key={e.id} className="text-center text-muted">—</td>;
                          return (
                            <td key={e.id} className="p-0">
                              <button type="button" title={cellTitle(c)} onClick={() => openQc(x.testCode, c.equipmentId)}
                                className={`w-full rounded-md border px-2 py-1 text-left hover:opacity-80 ${lightCls[c.light]}`}>
                                <div className="font-medium">{c.hoursSinceQc != null ? t('dashboard.hoursAgo', { h: fmt(c.hoursSinceQc, c.hoursSinceQc < 10 ? 1 : 0) }) : t('dashboard.noQcShort')}</div>
                                {c.reasons.length > 0 && <div className="text-[0.7857rem] leading-tight">{c.reasons.map(reasonText).join('; ')}</div>}
                                {c.unconfirmed > 0 && <div className="text-[0.7857rem] font-semibold">{t('dashboard.cellUnconfirmed', { n: c.unconfirmed })}</div>}
                              </button>
                            </td>
                          );
                        })}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            <span className="field-hint">{t('dashboard.lightsHint')}</span>
          </CollapsibleSection>

          <CollapsibleSection title={t('dashboard.unconfirmedTitle', { n: u?.unconfirmed ?? 0, days })} collapsed={isCollapsed('unconfirmed')} onToggle={() => toggle('unconfirmed')}>
            <div className="flex gap-2 flex-wrap text-[0.9286rem]">
              <span className="tag-info">{t('dashboard.totalResults', { n: u?.results ?? 0 })}</span>
              {['qc_rejected', 'lot_no_qc', 'no_qc_gap'].map((r) => (
                <span key={r} className={(u?.byReason?.[r] ?? 0) > 0 ? 'tag-high' : 'tag-muted'}>{reasonText(r)}: {u?.byReason?.[r] ?? 0}</span>
              ))}
              {(u?.noDoneAt ?? 0) > 0 && <span className="tag-low" title={t('dashboard.noDoneAtHelp')}>{t('dashboard.noDoneAt', { n: u?.noDoneAt ?? 0 })}</span>}
            </div>
            <DataTable tableId="dashboard.unconfirmed" columns={unconfCols} rows={u?.rows ?? []} rowKey={(r) => `${r.testCode}-${r.equipmentId}`}
              empty={t('dashboard.unconfirmedEmpty')} fill={false} maxHeight={360} onRowClick={(r) => openQc(r.testCode, r.equipmentId)} />
          </CollapsibleSection>

          <CollapsibleSection title={t('dashboard.rejectsTitle', { n: d.rejects.length })} collapsed={isCollapsed('rejects')} onToggle={() => toggle('rejects')}>
            <DataTable tableId="dashboard.rejects" columns={rejectCols} rows={d.rejects} rowKey={(r) => `${r.testCode}-${r.equipmentId}-${r.at}`}
              empty={t('dashboard.rejectsEmpty')} fill={false} maxHeight={320} onRowClick={(r) => openQc(r.testCode, r.equipmentId)} />
          </CollapsibleSection>

          <CollapsibleSection title={t('dashboard.lotsTitle', { n: d.lotChanges.length })} collapsed={isCollapsed('lots')} onToggle={() => toggle('lots')}
            actions={<button type="button" className="btn-secondary btn-sm" onClick={() => navigate('/reagents')}>{t('dashboard.toReagents')}</button>}>
            <DataTable tableId="dashboard.lots" columns={lotCols} rows={d.lotChanges} rowKey={(r) => r.id}
              empty={t('dashboard.lotsEmpty')} fill={false} maxHeight={320} />
          </CollapsibleSection>

          <CollapsibleSection title={t('dashboard.alertsTitle', { n: alerts?.items.length ?? 0 })} collapsed={isCollapsed('alerts')} onToggle={() => toggle('alerts')}>
            <DataTable tableId="dashboard.alerts" columns={alertCols} rows={alerts?.items ?? []} rowKey={(a) => a.id}
              empty={t('dashboard.alertsEmpty')} fill={false} maxHeight={320} onRowClick={(a) => navigate(`/monitoring?id=${a.configId}`)} />
          </CollapsibleSection>
        </div>
      )}
    </>
  );
}
