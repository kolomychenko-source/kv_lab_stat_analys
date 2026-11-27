import ru from './ru.json';

type Dict = Record<string, string>;
const dicts: Record<string, Dict> = { ru: ru as Dict };
let lang = 'ru';

export function setLang(l: string) {
  if (dicts[l]) lang = l;
}

/** t — перевод по машинному ключу с подстановкой {param}. Неизвестный ключ возвращается как есть. */
export function t(key: string, params?: Record<string, string | number | undefined | null>): string {
  let s = dicts[lang][key] ?? key;
  if (params) {
    for (const [k, v] of Object.entries(params)) s = s.split(`{${k}}`).join(v == null ? '' : String(v));
  }
  return s;
}

/** tf — перевод с запасным значением, если ключа нет. */
export function tf(key: string, fallback: string, params?: Record<string, string | number | undefined | null>): string {
  return dicts[lang][key] ? t(key, params) : fallback;
}
