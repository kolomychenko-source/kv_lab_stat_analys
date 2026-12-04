import { ReactNode, useCallback } from 'react';
import { ChevronDown, ChevronUp } from 'lucide-react';
import { t } from '../i18n';
import { useUiPref } from '../lib/prefs';

/**
 * Список свёрнутых блоков страницы, сохраняется в профиле пользователя (ui-prefs).
 * Возвращает [свёрнут ли блок, переключить блок].
 */
export function useCollapsed(prefKey: string): [(id: string) => boolean, (id: string) => void] {
  const [list, setList] = useUiPref<string[]>(prefKey, []);
  const arr = Array.isArray(list) ? list : [];
  const isCollapsed = useCallback((id: string) => arr.includes(id), [arr]);
  const toggle = useCallback((id: string) => {
    const next = arr.includes(id) ? arr.filter((x) => x !== id) : [...arr, id];
    setList(next.length ? next : undefined);
  }, [arr, setList]);
  return [isCollapsed, toggle];
}

/** Блок-карточка с заголовком и кнопкой «свернуть/развернуть». */
export function CollapsibleSection({ title, collapsed, onToggle, actions, children, className, box = 'card p-4 grid gap-2', titleClass = 'text-[1.1429rem] font-semibold m-0' }: {
  title: ReactNode;
  collapsed: boolean;
  onToggle: () => void;
  /** Кнопки справа от заголовка (скрываются вместе с содержимым). */
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
  /** Классы контейнера (по умолчанию — карточка). */
  box?: string;
  titleClass?: string;
}) {
  return (
    <section className={`${box} ${className ?? ''}`}>
      <div className="flex items-center gap-2 flex-wrap">
        <h2 className={`${titleClass} flex-1 min-w-0 cursor-pointer select-none`} onClick={onToggle}>{title}</h2>
        {!collapsed && actions}
        <button type="button" className="btn-icon" aria-expanded={!collapsed}
          title={collapsed ? t('common.expand') : t('common.collapse')} onClick={onToggle}>
          {collapsed ? <ChevronDown className="icon-sm" /> : <ChevronUp className="icon-sm" />}
        </button>
      </div>
      {!collapsed && children}
    </section>
  );
}

/** Состояние свёрнутых блоков, передаваемое дочерним компонентам страницы. */
export interface Collapser { is: (id: string) => boolean; toggle: (id: string) => void }

export function useCollapser(prefKey: string): Collapser {
  const [is, toggle] = useCollapsed(prefKey);
  return { is, toggle };
}
