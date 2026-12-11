/** Resolves a numeric resource id to a display name from a cached id→name map. */
export function resolveLinkedResourceLabel(
  id: string,
  namesById: ReadonlyMap<string, string>
): string {
  const trimmed = id.trim()
  if (!trimmed) return '—'
  const name = namesById.get(trimmed)
  if (name && name.trim()) return name
  return trimmed
}

export function linkedResourceNamesById(
  items: ReadonlyArray<{ id: string; name?: string }>
): Map<string, string> {
  const out = new Map<string, string>()
  for (const item of items) {
    if (!item.id) continue
    if (item.name?.trim()) {
      out.set(item.id, item.name.trim())
    }
  }
  return out
}