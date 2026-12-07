import axios, { AxiosError } from 'axios';
import { useAuth } from './store';
import { t } from '../i18n';

export const api = axios.create({ baseURL: '/api', timeout: 120000 });

api.interceptors.request.use((cfg) => {
  const tok = useAuth.getState().token;
  if (tok) cfg.headers.Authorization = `Bearer ${tok}`;
  return cfg;
});

api.interceptors.response.use(
  (r) => r,
  (err: AxiosError) => {
    if (err.response?.status === 401 && !String(err.config?.url).includes('/auth/login')) {
      useAuth.getState().logout();
    }
    return Promise.reject(err);
  },
);

/** errText — человекочитаемый текст ошибки по машинному коду {"error":"code"}. */
export function errText(e: unknown): string {
  const ax = e as AxiosError<{ error?: string }>;
  const code = ax?.response?.data?.error;
  if (code) {
    // Коды с параметром: «udf_required:<код поля>» → текст ошибки с полем
    const i = code.indexOf(':');
    if (i > 0) {
      const base = code.slice(0, i);
      if (t(`error.${base}`) !== `error.${base}`) return t(`error.${base}`, { field: code.slice(i + 1) });
    }
    return t(`error.${code}`) === `error.${code}` ? code : t(`error.${code}`);
  }
  if (ax?.message) return ax.message;
  return t('error.unknown');
}
