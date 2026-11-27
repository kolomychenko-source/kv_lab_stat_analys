import { useState } from 'react';
import { Eye, EyeOff } from 'lucide-react';
import { t } from '../i18n';

interface Props {
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
  autoComplete?: string;
  id?: string;
}

/** Поле пароля/секрета с кнопкой-«глазиком» (показать/скрыть). */
export default function PasswordInput({ value, onChange, placeholder, autoComplete = 'new-password', id }: Props) {
  const [show, setShow] = useState(false);
  return (
    <div className="relative">
      <input
        id={id}
        className="input pr-10"
        type={show ? 'text' : 'password'}
        value={value}
        placeholder={placeholder}
        autoComplete={autoComplete}
        onChange={(e) => onChange(e.target.value)}
      />
      <button
        type="button"
        tabIndex={-1}
        aria-label={show ? t('common.hidePassword') : t('common.showPassword')}
        title={show ? t('common.hidePassword') : t('common.showPassword')}
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => setShow((s) => !s)}
        className="absolute right-2 top-1/2 -translate-y-1/2 text-muted hover:text-ink p-1"
      >
        {show ? <EyeOff className="icon-sm" /> : <Eye className="icon-sm" />}
      </button>
    </div>
  );
}
