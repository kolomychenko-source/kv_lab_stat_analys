/** @type {import('tailwindcss').Config} */
// Цвета берутся из CSS-переменных (index.css): светлая тема — :root, тёмная — html.dark.
const v = (name) => `var(--color-${name})`;
export default {
  darkMode: 'class',
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        ink: v('text'),
        muted: v('text-muted'),
        line: v('border'),
        input: v('input-border'),
        bg: v('bg'),
        surface: v('surface'),
        subtle: v('subtle'),
        sidebar: v('sidebar'),
        header: v('header'),
        brand: v('primary'),
        'brand-hover': v('primary-hover'),
        'primary-strong': v('primary-strong'),
        'primary-soft': v('primary-soft'),
        danger: v('danger'),
        'danger-soft': v('danger-soft'),
        success: v('success'),
        'success-soft': v('success-soft'),
        warning: v('warning'),
        'warning-soft': v('warning-soft'),
        info: v('info'),
        'info-soft': v('info-soft'),
        ok: '#19a974',
        bad: '#e45b67',
        warn: '#f2a93b',
        med: '#7847c7',
      },
      borderRadius: { card: '16px' },
    },
  },
  plugins: [],
};
