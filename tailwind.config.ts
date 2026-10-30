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
        'ink-muted': '#545E75', // WCAG AA compliant (6.1:1 on #FAF7F2, 6.5:1 on #FFFFFF)
        border: '#E2DEDA',
        coral: '#FF654A',
        'coral-soft': '#FFF0EB',
        yellow: '#FFE58A',
        'yellow-soft': '#FFF3C7',
        'correction-muted': '#6E6764', // WCAG AA compliant (5.3:1 on #FFFFFF)
      },
      fontSize: {
        'chat-msg': ['1.0625rem', { lineHeight: '1.5' }], // 17px
        'chat-msg-lg': ['1.125rem', { lineHeight: '1.55' }], // 18px
        'chat-secondary': ['0.8125rem', { lineHeight: '1.4' }], // 13px
        'chat-caption': ['0.75rem', { lineHeight: '1.35' }], // 12px
      },
      fontFamily: {
        display: ['Georgia', 'Iowan Old Style', 'Baskerville', 'serif'],
        ui: ['Inter', 'ui-sans-serif', 'system-ui', '-apple-system', 'Segoe UI', 'sans-serif'],
      },
    },
  },
} satisfies Config

