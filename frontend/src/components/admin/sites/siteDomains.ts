/** Normalize a comma-separated domain list (lowercase, no port, deduped). */
export function parseDomains(raw: string | undefined | null): string[] {
  const out: string[] = []
  for (const part of String(raw || '').split(',')) {
    const d = part.trim().toLowerCase().replace(/:\d+$/, '').replace(/\.$/, '')
    if (d && !out.includes(d)) out.push(d)
  }
  return out
}

/** Whether two domain lists share at least one entry. */
export function domainsOverlap(a: string | undefined | null, b: string | undefined | null): boolean {
  const right = parseDomains(b)
  return parseDomains(a).some((d) => right.includes(d))
}

/** First concrete (non-wildcard) domain, for building URLs. */
export function primaryDomain(raw: string | undefined | null): string {
  const list = parseDomains(raw)
  return list.find((d) => !d.startsWith('*.')) || list[0]?.replace(/^\*\./, '') || ''
}
