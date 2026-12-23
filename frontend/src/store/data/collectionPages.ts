interface Page<T> { items?: T[]; total?: number }

/** Re-read exactly the already requested prefix, retaining page boundaries.
 * Offset advances by server rows before deduplication; never by a stale UI array.
 */
export async function collectPages<T extends { id?: number }>(
  read: (offset: number) => Promise<Page<T> | undefined>, requested: number | (() => number),
): Promise<{ rows: T[]; offset: number; total: number | undefined } | null> {
  const rows = new Map<number, T>()
  let offset = 0
  let total: number | undefined
  do {
    const page = await read(offset)
    if (!Array.isArray(page?.items)) return null
    total = page.total ?? total
    if (!page.items.length) {
      if (offset < (total ?? 0)) return null
      break
    }
    offset += page.items.length
    for (const row of page.items) if (row.id != null) rows.set(row.id, row)
    if (total == null) break
  } while (offset < Math.min(typeof requested === 'number' ? requested : requested(), total))
  return { rows: [...rows.values()], offset, total }
}
