export default {
  title: 'Сообщить об ошибке',
  openOnGitHub: 'Сообщить об ошибке на GitHub',
  issueTitle: 'Ошибка в Clockwork',
  publicNotice: 'Отчёт будет публичным. Перед публикацией удалите личные данные.',
  description: 'Что пошло не так?',
  steps: 'Шаги воспроизведения',
  expected: 'Ожидаемый результат',
  actual: 'Фактический результат',
  diagnostics: 'Диагностика',
  events: 'Недавние ошибки',
  fields: { platform: 'Приложение', backend: 'Версия сервера', os: 'ОС', browser: 'Браузер' },
  platform: { web: 'Веб', desktop: 'Десктоп' },
} as const
