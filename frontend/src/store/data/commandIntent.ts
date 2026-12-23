let sequence = 0
let activeIntent: string | undefined

/** An editor owns one intent until its draft is discarded or saved. */
export function createCommandIntent(): string {
  return `editor-${++sequence}`
}

export function currentCommandIntent(): string | undefined {
  return activeIntent
}

/** Capture the intent at command entry; never leak it across asynchronous work. */
export function withCommandIntent<T>(intent: string | undefined, run: () => T): T {
  const previous = activeIntent
  activeIntent = intent
  try { return run() } finally { activeIntent = previous }
}
