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
  if (code) return t(`error.${code}`) === `error.${code}` ? code : t(`error.${code}`);
  if (ax?.message) return ax.message;
  return t('error.unknown');
}
