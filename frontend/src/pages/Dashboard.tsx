import { useMemo } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Info, RefreshCw, RotateCcw } from 'lucide-react';
import { api } from '../lib/api';
import { t } from '../i18n';
import { fmt, fmtDateTime, isoDate } from '../lib/format';
import type { DashCell, DashLotChange, DashReject, DashboardResponse, Light, MonitoringAlert, UnconfirmedItem, UnconfirmedPage, UnconfirmedRow } from '../lib/types';
import { ActionField, ErrorBox, Field, HelpBlock, Kpi, PageHeader, Pager, clickProps } from '../components/ui';
import Tabs from '../components/Tabs';
import DataTable, { type Column } from '../components/DataTable';
import { CollapsibleSection, useCollapsed } from '../components/Collapsible';

const DAYS = [1, 7, 14, 30];
type TabId = 'overview' | 'analyzers' | 'unconfirmed';
const TABS: TabId[] = ['overview', 'analyzers', 'unconfirmed'];
const LIGHTS: Light[] = ['red', 'yellow', 'green', 'grey'];
const SEVERITIES = ['critical', 'warning'] as const;
const REASONS = ['qc_rejected', 'lot_no_qc', 'no_qc_gap'] as const;
/** Размер страницы детального списка неподтверждённых результатов. */
const UNCONF_PAGE = 100;
/** Прокрутка к блоку после смены вкладки/фильтра (после отрисовки). */
const scrollToId = (id: string) => setTimeout(() => document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' }), 60);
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
/** Наихудший статус: красный > жёлтый > зелёный > серый. */
const worstLight = (lights: Light[]): Light => {
  if (lights.includes('red')) return 'red';
  if (lights.includes('yellow')) return 'yellow';
  if (lights.includes('green')) return 'green';
  return 'grey';
};
const lightBar: Record<Light, string> = { green: 'bg-success', yellow: 'bg-warning', red: 'bg-danger', grey: 'bg-line' };

/** Цветная KPI-карточка счётчика светофора (цвет — всегда, независимо от значения). */
function LightKpi({ light, label, value, help, onClick }: { light: Light; label: string; value: number; help: string; onClick?: () => void }) {
  return (
    <div className={`relative overflow-hidden rounded-[12px] border p-4 pl-5 min-w-0 ${lightCls[light]} ${onClick ? 'kpi-click' : ''}`}
      title={onClick ? t('dashboard.kpiOpenAnalyzers') : undefined} {...clickProps(onClick)}>
      <span className={`absolute left-0 top-0 bottom-0 w-1.5 ${lightBar[light]}`} aria-hidden />
      <div className="flex items-center gap-1 text-[0.9286rem] font-medium">
        <span aria-hidden>{lightDot[light]}</span>
        <span className="truncate">{label}</span>
        <span title={help} aria-label={help} className="print-hide inline-flex shrink-0 cursor-help opacity-70 hover:opacity-100"><Info className="w-[14px] h-[14px]" /></span>
      </div>
      <div className="num">{value}</div>
    </div>
  );
}

/** Дата активации пробы из ЛИС приходит без часового пояса ("2026-12-04T18:55:38.853") — показываем как есть, до секунд. */
const fmtActivation = (s: string) => {
  const m = /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2}))?/.exec(s);
  return m ? `${m[3]}.${m[2]}.${m[1]} ${m[4]}:${m[5]}${m[6] ? `:${m[6]}` : ''}` : s;
};

/** Дата начала периода для перехода в «Контроль качества» (не меньше 7 дней — чтобы был виден контекст). */
const qcFrom = (days: number) => isoDate(new Date(Date.now() - Math.max(days, 7) * 86400000));

export default function Dashboard() {
  const navigate = useNavigate();
  const [sp, setSp] = useSearchParams();
  const days = DAYS.includes(Number(sp.get('days'))) ? Number(sp.get('days')) : 7;
  const tab: TabId = TABS.includes(sp.get('tab') as TabId) ? (sp.get('tab') as TabId) : 'overview';
  const lightF = LIGHTS.includes(sp.get('light') as Light) ? (sp.get('light') as Light) : '';
  const sevF = (SEVERITIES as readonly string[]).includes(sp.get('sev') ?? '') ? (sp.get('sev') as string) : '';
  const uTest = sp.get('utest') ?? '';
  const uEq = /^\d+$/.test(sp.get('ueq') ?? '') ? sp.get('ueq')! : '';
  const uReason = (REASONS as readonly string[]).includes(sp.get('ureason') ?? '') ? sp.get('ureason')! : '';
  const uPage = Math.max(1, Number(sp.get('upage')) || 1);
  /** Обновляет параметры URL (пустое значение — удалить), сохраняя остальные (в т.ч. ?days=). */
  const setParams = (patch: Record<string, string>) => {
    const p = new URLSearchParams(sp);
    for (const [k, v] of Object.entries(patch)) { if (v) p.set(k, v); else p.delete(k); }
    setSp(p, { replace: true });
  };
  const setTab = (k: TabId) => setParams({ tab: k === 'overview' ? '' : k });
  const [isCollapsed, toggle] = useCollapsed('dashboard.collapsed');
  const q = useQuery({
    queryKey: ['dashboard', days],
    queryFn: async () => (await api.get<DashboardResponse>('/dashboard', { params: { days } })).data,
    refetchInterval: REFRESH_MS,
  });
  const d = q.data?.dashboard;
  const alerts = q.data?.alerts;
  const uq = useQuery({
    queryKey: ['dashboard-unconfirmed', days, uTest, uEq, uReason, uPage],
    queryFn: async () => (await api.get<UnconfirmedPage>('/dashboard/unconfirmed', { params: {
      days, page: uPage, page_size: UNCONF_PAGE, ...(uTest ? { test: uTest } : {}), ...(uEq ? { eq: uEq } : {}), ...(uReason ? { reason: uReason } : {}),
    } })).data,
    enabled: tab === 'unconfirmed',
    placeholderData: keepPreviousData,
    refetchInterval: REFRESH_MS,
  });
  /** Переходы с KPI и из сводки. */
  const openAnalyzers = (light: Light) => setParams({ tab: 'analyzers', light });
  const openUnconfirmed = (test = '', eq?: number) => {
    setParams({ tab: 'unconfirmed', utest: test, ueq: eq ? String(eq) : '', ureason: '', upage: '' });
    if (test) scrollToId('dash-unconfirmed-list');
  };
  const openAlerts = (sev: string) => {
    setParams({ tab: '', sev });
    if (isCollapsed('alerts')) toggle('alerts');
    scrollToId('dash-alerts');
  };
  const openQc = (test: string, eq?: number) => {
    const p = new URLSearchParams({ test, from: qcFrom(days) });
    if (eq) p.set('eq', String(eq));
    navigate(`/qc?${p}`);
  };
  const cellOf = useMemo(() => {
    const m = new Map<string, DashCell>();
    for (const x of d?.tests ?? []) for (const c of x.cells) m.set(`${x.testCode}|${c.equipmentId}`, c);
    return m;
  }, [d]);
  const u = d?.unconfirmed;
  /** Карточки светофора: по анализатору — тесты, у которых есть ячейка по этому прибору. */
  const byEquipment = useMemo(() => (d?.equipment ?? []).map((e) => {
    const rows = (d?.tests ?? []).flatMap((x) => {
      const c = cellOf.get(`${x.testCode}|${e.id}`);
      return c ? [{ test: x, cell: c }] : [];
    });
    return { eq: e, rows, light: worstLight(rows.map((r) => r.cell.light)) };
  }).filter((g) => g.rows.length > 0), [d, cellOf]);
  /** Фильтр карточек по цвету ячейки: в карточке остаются только тесты выбранного цвета. */
  const shownEquipment = useMemo(() => (lightF
    ? byEquipment.map((g) => ({ ...g, rows: g.rows.filter((r) => r.cell.light === lightF) })).filter((g) => g.rows.length > 0)
    : byEquipment), [byEquipment, lightF]);
  const shownAlerts = useMemo(() => (alerts?.items ?? []).filter((a) => !sevF || a.severity === sevF), [alerts, sevF]);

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

  const sexText = (x: string) => (x === 'M' ? t('dashboard.sexM') : x === 'F' ? t('dashboard.sexF') : x || '—');
  const itemCols: Column<UnconfirmedItem>[] = [
    { key: 'doneAt', title: t('dashboard.colDoneAt'), render: (r) => <span className="whitespace-nowrap">{fmtDateTime(r.doneAt)}</span>, value: (r) => r.doneAt, filterType: 'none' },
    { key: 'test', title: t('dashboard.colTest'), render: (r) => <span><b>{r.testCode}</b> {r.name}</span>, value: (r) => r.testCode, filterType: 'values', wrap: true },
    { key: 'eq', title: t('dashboard.colEquipment'), render: (r) => r.equipmentName || r.equipmentId, value: (r) => r.equipmentName, filterType: 'values' },
    { key: 'sampleNo', title: t('dashboard.colSampleNo'), render: (r) => (r.sampleNo ? <span className="font-mono">{r.sampleNo}</span> : <span className="text-muted">—</span>), value: (r) => r.sampleNo ?? '', filterType: 'text' },
    { key: 'activationDate', title: t('dashboard.colActivationDate'), render: (r) => (r.activationDate ? <span className="whitespace-nowrap">{fmtActivation(r.activationDate)}</span> : <span className="text-muted">—</span>), value: (r) => r.activationDate ?? '', filterType: 'none' },
    { key: 'value', title: t('dashboard.colValue'), render: (r) => <span className="whitespace-nowrap">{fmt(r.value, 4)}{r.unit ? <span className="text-muted"> {r.unit}</span> : null}</span>, value: (r) => r.value, align: 'right', filterType: 'number' },
    { key: 'patient', title: t('dashboard.colSexAge'), render: (r) => `${sexText(r.sex)}, ${r.age}`, value: (r) => `${r.sex} ${r.age}`, filterType: 'none' },
    { key: 'reason', title: t('dashboard.colReason'), render: (r) => <span className={r.reason === 'no_qc_gap' ? 'tag-low' : 'tag-high'}>{reasonText(r.reason)}</span>, value: (r) => reasonText(r.reason), filterType: 'values', wrap: true },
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
            <LightKpi light="red" label={t('dashboard.kpiRed')} value={lights.red ?? 0} help={t('dashboard.light_red_help')} onClick={() => openAnalyzers('red')} />
            <LightKpi light="yellow" label={t('dashboard.kpiYellow')} value={lights.yellow ?? 0} help={t('dashboard.light_yellow_help', { gap: d.maxGapHours })} onClick={() => openAnalyzers('yellow')} />
            <LightKpi light="green" label={t('dashboard.kpiGreen')} value={lights.green ?? 0} help={t('dashboard.light_green_help')} onClick={() => openAnalyzers('green')} />
            <LightKpi light="grey" label={t('dashboard.kpiGrey')} value={lights.grey ?? 0} help={t('dashboard.light_grey_help')} onClick={() => openAnalyzers('grey')} />
            <Kpi label={t('dashboard.kpiUnconfirmed')} value={u?.unconfirmed ?? 0} tone={(u?.unconfirmed ?? 0) > 0 ? 'bad' : 'ok'}
              unit={t('dashboard.kpiUnconfirmedUnit', { n: u?.results ?? 0, days })} help={t('dashboard.kpiUnconfirmedHelp', { gap: d.maxGapHours })}
              onClick={() => openUnconfirmed()} title={t('dashboard.kpiOpenUnconfirmed')} />
            <Kpi label={t('dashboard.kpiAlerts')} title={t('dashboard.kpiOpenAlerts')} onClick={() => openAlerts('')}
              value={<span className="inline-flex items-baseline gap-1">
                <button type="button" className="hover:underline" title={t('dashboard.kpiOpenAlertsCritical')} onClick={(e) => { e.stopPropagation(); openAlerts('critical'); }}>{alerts?.counts.critical ?? 0}</button>
                <span>/</span>
                <button type="button" className="hover:underline" title={t('dashboard.kpiOpenAlertsWarning')} onClick={(e) => { e.stopPropagation(); openAlerts('warning'); }}>{alerts?.counts.warning ?? 0}</button>
              </span>}
              tone={(alerts?.counts.critical ?? 0) > 0 ? 'bad' : (alerts?.counts.warning ?? 0) > 0 ? 'warn' : undefined} unit={t('dashboard.kpiAlertsUnit')} />
          </div>

          <Tabs<TabId> className="" value={tab} onChange={setTab} items={[
            { key: 'overview', label: t('dashboard.tab.overview') },
            { key: 'analyzers', label: t('dashboard.tab.analyzers'), badge: (lights.red ?? 0) + (lights.yellow ?? 0) > 0
              ? <span className="tag-high">{(lights.red ?? 0) + (lights.yellow ?? 0)}</span> : undefined },
            { key: 'unconfirmed', label: t('dashboard.tab.unconfirmed'), badge: (u?.unconfirmed ?? 0) > 0 ? <span className="tag-high">{u?.unconfirmed}</span> : undefined },
          ]} />

          {tab === 'overview' && (
            <>
          <HelpBlock title={t('dashboard.helpTitle')} items={[
            { label: t('dashboard.helpPeriodLabel'), text: t('dashboard.helpPeriod') },
            { label: `${lightDot.red} ${t('dashboard.light_red')}`, text: t('dashboard.light_red_help') },
            { label: `${lightDot.yellow} ${t('dashboard.light_yellow')}`, text: t('dashboard.light_yellow_help', { gap: d.maxGapHours }) },
            { label: `${lightDot.green} ${t('dashboard.light_green')}`, text: t('dashboard.light_green_help') },
            { label: `${lightDot.grey} ${t('dashboard.light_grey')}`, text: t('dashboard.light_grey_help') },
            { label: t('dashboard.helpUnconfirmedLabel'), text: t('dashboard.helpUnconfirmed', { gap: d.maxGapHours }) },
          ]} />

          <CollapsibleSection title={t('dashboard.rejectsTitle', { n: d.rejects.length })} collapsed={isCollapsed('rejects')} onToggle={() => toggle('rejects')}>
            <DataTable tableId="dashboard.rejects" columns={rejectCols} rows={d.rejects} rowKey={(r) => `${r.testCode}-${r.equipmentId}-${r.at}`}
              empty={t('dashboard.rejectsEmpty')} fill={false} maxHeight={320} onRowClick={(r) => openQc(r.testCode, r.equipmentId)} />
          </CollapsibleSection>

          <CollapsibleSection title={t('dashboard.lotsTitle', { n: d.lotChanges.length })} collapsed={isCollapsed('lots')} onToggle={() => toggle('lots')}
            actions={<button type="button" className="btn-secondary btn-sm" onClick={() => navigate('/reagents')}>{t('dashboard.toReagents')}</button>}>
            <DataTable tableId="dashboard.lots" columns={lotCols} rows={d.lotChanges} rowKey={(r) => r.id}
              empty={t('dashboard.lotsEmpty')} fill={false} maxHeight={320} />
          </CollapsibleSection>

          <div id="dash-alerts" className="scroll-mt-4">
          <CollapsibleSection title={t('dashboard.alertsTitle', { n: alerts?.items.length ?? 0 })} collapsed={isCollapsed('alerts')} onToggle={() => toggle('alerts')}>
            <div className="field-hint">{t('dashboard.pbrtqcHint')}</div>
            <div className="flex gap-1 flex-wrap" role="radiogroup" aria-label={t('dashboard.alertsFilter')}>
              {['', ...SEVERITIES].map((k) => (
                <button key={k || 'all'} type="button" role="radio" aria-checked={sevF === k} className={sevF === k ? 'btn btn-sm' : 'btn-secondary btn-sm'}
                  onClick={() => setParams({ sev: k })}>
                  {k ? `${t(`monitoring.severity_${k}`)}: ${alerts?.counts[k as 'critical' | 'warning'] ?? 0}` : t('dashboard.filterAll')}
                </button>
              ))}
            </div>
            <DataTable tableId="dashboard.alerts" columns={alertCols} rows={shownAlerts} rowKey={(a) => a.id}
              empty={t('dashboard.alertsEmpty')} fill={false} maxHeight={320} onRowClick={(a) => navigate(`/monitoring?id=${a.configId}`)} />
          </CollapsibleSection>
          </div>
            </>
          )}

          {tab === 'analyzers' && (
            <section className="card p-4 grid gap-3">
              <div className="flex items-center gap-2 flex-wrap">
                <h2 className="text-[1.1429rem] font-semibold m-0 mr-auto">{t('dashboard.lightsTitle')}</h2>
                <div className="flex gap-1 flex-wrap" role="radiogroup" aria-label={t('dashboard.lightsFilter')}>
                  {(['', ...LIGHTS] as const).map((k) => (
                    <button key={k || 'all'} type="button" role="radio" aria-checked={lightF === k} className={lightF === k ? 'btn btn-sm' : 'btn-secondary btn-sm'}
                      onClick={() => setParams({ light: k })}>
                      {k ? <>{lightDot[k]} {t(`dashboard.light_${k}`)}: {lights[k] ?? 0}</> : t('dashboard.filterAll')}
                    </button>
                  ))}
                </div>
              </div>
            {d.tests.length === 0 ? <div className="text-muted">{t('dashboard.noTests')}</div> : (
              <div className="grid gap-3 grid-cols-1 sm:grid-cols-2 xl:grid-cols-3 items-start">
                {shownEquipment.length === 0 && <div className="text-muted">{t('dashboard.lightsFilterEmpty')}</div>}
                {shownEquipment.map(({ eq, rows, light }) => (
                  <div key={eq.id} className={`rounded-[12px] border overflow-hidden bg-[var(--color-surface)] ${lightCls[light].split(' ').find((c) => c.startsWith('border-'))}`}>
                    <div className={`flex items-center gap-2 px-3 py-2 border-b ${lightCls[light]}`} title={t(`dashboard.light_${light}`)}>
                      <span aria-hidden>{lightDot[light]}</span>
                      <b className="truncate min-w-0 flex-1">{eq.name || `id ${eq.id}`}</b>
                      <span className="text-[0.8571rem] shrink-0">{t('dashboard.equipTests', { n: rows.length })}</span>
                    </div>
                    <ul className="divide-y divide-line">
                      {rows.map(({ test: x, cell: c }) => (
                        <li key={x.testCode}>
                          <button type="button" title={cellTitle(c)} onClick={() => openQc(x.testCode, c.equipmentId)}
                            className="w-full flex items-start gap-2 px-3 py-1.5 text-left hover:bg-subtle">
                            <span className={`mt-1.5 w-2.5 h-2.5 rounded-full shrink-0 ${lightBar[c.light]}`} aria-label={t(`dashboard.light_${c.light}`)} />
                            <span className="min-w-0 flex-1">
                              <span className="break-words"><b>{x.testCode}</b> <span className="text-muted">{x.name}</span></span>
                              {x.qcAliases?.length > 0 && <span className="block text-[0.7857rem] text-muted">{t('dashboard.aliases', { codes: x.qcAliases.join(', ') })}</span>}
                              {c.reasons.length > 0 && <span className={`block text-[0.7857rem] leading-tight ${lightCls[c.light].split(' ').find((k) => k.startsWith('text-'))}`}>{c.reasons.map(reasonText).join('; ')}</span>}
                              {c.unconfirmed > 0 && <span className="block text-[0.7857rem] font-semibold text-danger">{t('dashboard.cellUnconfirmed', { n: c.unconfirmed })}</span>}
                            </span>
                            <span className="shrink-0 text-[0.8571rem] text-muted whitespace-nowrap">
                              {c.hoursSinceQc != null ? t('dashboard.hoursAgo', { h: fmt(c.hoursSinceQc, c.hoursSinceQc < 10 ? 1 : 0) }) : t('dashboard.noQcShort')}
                            </span>
                          </button>
                        </li>
                      ))}
                    </ul>
                  </div>
                ))}
              </div>
            )}
            <span className="field-hint">{t('dashboard.lightsHint')}</span>
            </section>
          )}

          {tab === 'unconfirmed' && (
            <>
          <CollapsibleSection title={t('dashboard.unconfirmedTitle', { n: u?.unconfirmed ?? 0, days })} collapsed={isCollapsed('unconfirmed')} onToggle={() => toggle('unconfirmed')}>
            <div className="flex gap-2 flex-wrap text-[0.9286rem]">
              <span className="tag-info">{t('dashboard.totalResults', { n: u?.results ?? 0 })}</span>
              {['qc_rejected', 'lot_no_qc', 'no_qc_gap'].map((r) => (
                <span key={r} className={(u?.byReason?.[r] ?? 0) > 0 ? 'tag-high' : 'tag-muted'}>{reasonText(r)}: {u?.byReason?.[r] ?? 0}</span>
              ))}
              {(u?.noDoneAt ?? 0) > 0 && <span className="tag-low" title={t('dashboard.noDoneAtHelp')}>{t('dashboard.noDoneAt', { n: u?.noDoneAt ?? 0 })}</span>}
            </div>
            <DataTable tableId="dashboard.unconfirmed" columns={unconfCols} rows={u?.rows ?? []} rowKey={(r) => `${r.testCode}-${r.equipmentId}`}
              empty={t('dashboard.unconfirmedEmpty')} fill={false} maxHeight={360} onRowClick={(r) => openUnconfirmed(r.testCode, r.equipmentId)} />
            <span className="field-hint">{t('dashboard.unconfirmedRowHint')}</span>
          </CollapsibleSection>


              <section id="dash-unconfirmed-list" className="card p-4 grid gap-2 scroll-mt-4">
                <h2 className="text-[1.1429rem] font-semibold m-0">{t('dashboard.unconfirmedListTitle', { n: uq.data?.total ?? 0 })}</h2>
                <ErrorBox error={uq.error} />
                <div className="filter-row">
                  <Field label={t('dashboard.colTest')} className="w-full sm:w-[240px]">
                    <select className="input" value={uTest} onChange={(e) => setParams({ utest: e.target.value, upage: '' })}>
                      <option value="">{t('dashboard.filterAll')}</option>
                      {d.tests.map((x) => <option key={x.testCode} value={x.testCode}>{x.testCode}{x.name ? ` — ${x.name}` : ''}</option>)}
                    </select>
                  </Field>
                  <Field label={t('dashboard.colEquipment')} className="w-full sm:w-[220px]">
                    <select className="input" value={uEq} onChange={(e) => setParams({ ueq: e.target.value, upage: '' })}>
                      <option value="">{t('dashboard.filterAll')}</option>
                      {d.equipment.map((e) => <option key={e.id} value={String(e.id)}>{e.name}</option>)}
                    </select>
                  </Field>
                  <Field label={t('dashboard.colReason')} className="w-full sm:w-[240px]">
                    <select className="input" value={uReason} onChange={(e) => setParams({ ureason: e.target.value, upage: '' })}>
                      <option value="">{t('dashboard.filterAll')}</option>
                      {REASONS.map((r) => <option key={r} value={r}>{reasonText(r)}</option>)}
                    </select>
                  </Field>
                  <ActionField>
                    <button type="button" className="btn-secondary" disabled={!uTest && !uEq && !uReason}
                      onClick={() => setParams({ utest: '', ueq: '', ureason: '', upage: '' })}><RotateCcw className="icon-sm" />{t('common.reset')}</button>
                  </ActionField>
                </div>
                <DataTable tableId="dashboard.unconfirmedList" serverPaged columns={itemCols} rows={uq.data?.items ?? []}
                  rowKey={(r) => `${r.testCode}-${r.equipmentId}-${r.doneAt}-${r.value}-${r.sex}-${r.age}`} loading={uq.isLoading}
                  empty={t('dashboard.unconfirmedListEmpty')} fill={false} maxHeight={560} onRowClick={(r) => openQc(r.testCode, r.equipmentId)} />
                <Pager total={uq.data?.total ?? 0} limit={UNCONF_PAGE} offset={(uPage - 1) * UNCONF_PAGE}
                  onChange={(off) => setParams({ upage: off > 0 ? String(Math.floor(off / UNCONF_PAGE) + 1) : '' })} />
              </section>
            </>
          )}
        </div>
      )}
    </>
  );
}
