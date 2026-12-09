export default {
  title: 'Report a bug',
  openOnGitHub: 'Report a bug on GitHub',
  issueTitle: 'Bug in Clockwork',
  publicNotice: 'The issue will be public. Remove personal data before posting.',
  description: 'What went wrong?',
  steps: 'Steps to reproduce',
  expected: 'Expected result',
  actual: 'Actual result',
  diagnostics: 'Diagnostics',
  events: 'Recent errors',
  fields: { platform: 'App', backend: 'Backend version', os: 'OS', browser: 'Browser' },
  platform: { web: 'Web', desktop: 'Desktop' },
} as const
