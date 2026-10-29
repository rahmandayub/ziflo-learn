import type { Config } from 'tailwindcss'

export default {
  content: [
    './app/**/*.{vue,js,ts,jsx,tsx}',
    './pages/**/*.{vue,js,ts,jsx,tsx}',
    './components/**/*.{vue,js,ts,jsx,tsx}',
  ],
  theme: {
    extend: {
      colors: {
        canvas: '#FAF7F2',
        surface: '#FFFFFF',
        'surface-soft': '#F4F0ED',
        ink: '#14213D',
        'ink-muted': '#727B91',
        border: '#E2DEDA',
        coral: '#FF654A',
        'coral-soft': '#FFF0EB',
        yellow: '#FFE58A',
        'yellow-soft': '#FFF3C7',
        'correction-muted': '#9C9693',
      },
      fontFamily: {
        display: ['Georgia', 'Iowan Old Style', 'Baskerville', 'serif'],
        ui: ['Inter', 'ui-sans-serif', 'system-ui', '-apple-system', 'Segoe UI', 'sans-serif'],
      },
    },
  },
} satisfies Config

