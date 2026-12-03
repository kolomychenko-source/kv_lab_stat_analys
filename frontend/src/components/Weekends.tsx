import { Bar, ReferenceArea, XAxis, YAxis } from 'recharts';

/**
 * Подсветка выходных (суббота–воскресенье) на графиках по датам: в эти дни проб обычно мало,
 * поэтому точки выходных менее надёжны. Функции возвращают массивы элементов recharts,
 * которые вставляются прямо в график (как ReferenceLine).
 */
export const WEEKEND_FILL = '#98a2b3';
export const WEEKEND_OPACITY = 0.14;
const DAY = 86_400_000;

/** Выходной ли день (YYYY-MM-DD или timestamp, локальное время). */
export function isWeekend(d: string | number): boolean {
  const dt = typeof d === 'number' ? new Date(d) : new Date(`${d.slice(0, 10)}T00:00:00`);
  const w = dt.getDay();
  return w === 0 || w === 6;
}

/**
 * Для числовой оси времени (мс). centered=true — точки стоят в полночь и обозначают весь день,
 * поэтому зона выходных рисуется от середины пятницы-субботы до середины воскресенья-понедельника
 * (±12 ч вокруг дат субботы и воскресенья). centered=false — ровно с 00:00 субботы до 00:00 понедельника.
 */
export function weekendAreasTime(min: number | undefined, max: number | undefined, centered = true) {
  if (min == null || max == null || !Number.isFinite(min) || !Number.isFinite(max) || max < min) return [];
  const out = [];
  const d = new Date(min);
  d.setHours(0, 0, 0, 0);
  // Отступаем до ближайшей субботы не позже min
  while (d.getDay() !== 6) d.setDate(d.getDate() - 1);
  for (let guard = 0; d.getTime() <= max + DAY && guard < 2000; guard++) {
    const sat = d.getTime();
    const mon = new Date(d); mon.setDate(mon.getDate() + 2);
    const x1 = centered ? sat - DAY / 2 : sat;
    const x2 = centered ? mon.getTime() - DAY / 2 : mon.getTime();
    if (x2 >= min && x1 <= max) {
      out.push(
        <ReferenceArea key={`we-${sat}`} x1={Math.max(x1, min)} x2={Math.min(x2, max)}
          fill={WEEKEND_FILL} fillOpacity={WEEKEND_OPACITY} strokeOpacity={0} ifOverflow="hidden" />,
      );
    }
    d.setDate(d.getDate() + 7);
  }
  return out;
}

/** Добавляет к строкам поле __we (1 — выходной) для weekendBars() на категориальной оси. */
export function withWeekend<T extends object>(rows: T[], dateOf: (r: T) => string | null | undefined): (T & { __we: number | null })[] {
  return rows.map((r) => {
    const d = dateOf(r);
    return { ...r, __we: d && isWeekend(d) ? 1 : null };
  });
}

/**
 * Для столбчатых графиков с категориальной осью дат: отдельная скрытая пара осей и фоновый столбец
 * на всю высоту и ширину дня. Не попадает в легенду и подсказку. Данные — через withWeekend().
 * Вставлять первым, чтобы фон был под основными столбцами.
 */
export function weekendBars(dataKey: string) {
  return [
    <XAxis key="we-x" xAxisId="we" dataKey={dataKey} hide />,
    <YAxis key="we-y" yAxisId="we" domain={[0, 1]} hide />,
    <Bar key="we-bar" xAxisId="we" yAxisId="we" dataKey="__we" fill={WEEKEND_FILL} fillOpacity={WEEKEND_OPACITY}
      barSize={10_000} isAnimationActive={false} legendType="none" tooltipType="none" />,
  ];
}
