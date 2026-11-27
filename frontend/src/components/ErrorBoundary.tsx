import { Component, type ErrorInfo, type ReactNode } from 'react';
import { AlertTriangle, RefreshCw, RotateCcw } from 'lucide-react';
import { t } from '../i18n';

interface Props { children: ReactNode; /** Смена ключа (например, пути) сбрасывает ошибку. */ resetKey?: string; full?: boolean }
interface State { error: Error | null }

/** ErrorBoundary — перехватывает ошибки рендера, чтобы сбой одной страницы не ронял весь интерфейс. */
export default class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null };

  static getDerivedStateFromError(error: Error): State {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('Ошибка отображения страницы:', error, info.componentStack);
  }

  componentDidUpdate(prev: Props) {
    if (this.state.error && prev.resetKey !== this.props.resetKey) this.setState({ error: null });
  }

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;
    return (
      <div className={`flex justify-center ${this.props.full ? 'min-h-screen items-center p-4' : 'py-10'}`}>
        <div className="card p-6 max-w-xl w-full grid gap-3">
          <h2 className="h2 flex items-center gap-2 text-danger"><AlertTriangle className="w-5 h-5 shrink-0" />{t('errorBoundary.title')}</h2>
          <p className="sub m-0">{t('errorBoundary.text')}</p>
          <details className="text-[0.8571rem] text-muted">
            <summary className="cursor-pointer">{t('errorBoundary.details')}</summary>
            <pre className="whitespace-pre-wrap break-all mt-2">{String(error?.message || error)}</pre>
          </details>
          <div className="flex gap-2 flex-wrap">
            <button className="btn" onClick={() => window.location.reload()}><RefreshCw className="icon-sm" />{t('errorBoundary.reload')}</button>
            <button className="btn-secondary" onClick={() => this.setState({ error: null })}><RotateCcw className="icon-sm" />{t('errorBoundary.retry')}</button>
          </div>
        </div>
      </div>
    );
  }
}
