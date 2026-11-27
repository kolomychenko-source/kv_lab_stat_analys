import { tf } from '../../i18n';
import { fmtDateTime } from '../../lib/format';

/** Перевод машинного кода с запасным значением (сам код), если ключа нет в словаре. */
export const tr = (key: string, fallback: string) => tf(key, fallback);
export const fmtTs = (s?: string | null) => fmtDateTime(s);
