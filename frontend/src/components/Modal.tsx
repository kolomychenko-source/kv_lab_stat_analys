import { ReactNode, useEffect } from 'react';
import { t } from '../i18n';

interface Props {
  title: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  /** tabs=true — фиксированная высота 85vh с внутренней прокруткой (правило для модалок с вкладками). */
  tabs?: boolean;
  width?: string;
}

export default function Modal({ title, onClose, children, footer, tabs, width = 'max-w-2xl' }: Props) {
  useEffect(() => {
    const h = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    window.addEventListener('keydown', h);
    return () => window.removeEventListener('keydown', h);
  }, [onClose]);
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-[var(--color-overlay)] p-4" onMouseDown={onClose}>
      <div
        className={`card w-full ${width} flex flex-col ${tabs ? 'h-[85vh]' : 'max-h-[85vh]'}`}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-5 py-4 border-b border-line">
          <h2 className="h2">{title}</h2>
          <button type="button" className="text-muted hover:text-ink text-xl leading-none" aria-label={t('common.close')} onClick={onClose}>×</button>
        </div>
        <div className="flex-1 overflow-y-auto px-5 py-4 min-h-0">{children}</div>
        {footer && <div className="px-5 py-3 border-t border-line flex justify-end gap-2">{footer}</div>}
      </div>
    </div>
  );
}
