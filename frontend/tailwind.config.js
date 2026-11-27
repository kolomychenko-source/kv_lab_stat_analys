/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        ink: '#1d2939',
        muted: '#667085',
        line: '#e4e7ec',
        bg: '#f6f8fb',
        brand: '#3977d5',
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
