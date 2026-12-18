import type { FeedInfo } from '../bindings/insight/viewer/internal/logreplay/models'
import type { Event as ReplayEvent } from '../bindings/insight/viewer/internal/dataspec/models'

export function isQuery(feed?: FeedInfo | null): boolean {
  return !feed?.specId || feed.specId === 'logistics-query'
}

export function clockText(ms: number, zone?: string): string {
  const date = new Date(ms)
  const time = date.toLocaleTimeString('zh-CN', { hour12: false, timeZone: zone })
  return time + '.' + String(date.getMilliseconds()).padStart(3, '0')
}

export function sourceDetails(feed: FeedInfo): string {
  const title = `${feed.source} · ${feed.specId || '云港兼容模式'} · ${feed.timeZone || '本机时区'}`
  const counts = `${feed.count} 条有效，重复 ${feed.duplicates ?? 0} 条，跳过 ${feed.skipped} 行`
  const lines = (feed.diagnostics ?? []).map(d => `第 ${d.line} 行 · ${d.field} · ${d.message}`)
  if (feed.diagnosticCount > lines.length) lines.push(`共 ${feed.diagnosticCount} 条提示，显示前 ${lines.length} 条`)
  return [title, counts, ...lines].join('\n')
}

export function recordText(row?: ReplayEvent | null): string {
  if (!row) return ''
  const fields = Object.entries(row.fields ?? {}).map(([key, value]) =>
    `${key} = ${value === null || value === '' ? '空' : String(value)}`)
  return [`第 ${row.line} 行`, row.businessKey, ...fields].filter(Boolean).join('   ·   ')
}
