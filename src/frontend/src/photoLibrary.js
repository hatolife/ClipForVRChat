// 写真一覧のまとめ方、絞り込み、表示用の文言を扱う。

export const photoKinds = Object.freeze([
  { id: '', label: 'すべての種類' },
  { id: 'manual', label: '手で入れた画像' },
  { id: 'photo', label: 'VRChatで撮った写真' },
  { id: 'screenshot', label: 'スクリーンショット' },
  { id: 'autoCapture', label: '自動撮影' }
])

const kindLabels = Object.fromEntries(photoKinds.map((kind) => [kind.id, kind.label]))
const weekdays = ['日', '月', '火', '水', '木', '金', '土']

export function photoTime(item) {
  for (const value of [item?.takenAt, item?.createdAt]) {
    const time = Date.parse(value || '')
    if (Number.isFinite(time)) return time
  }
  return 0
}

export function photoKindLabel(item) {
  if (item?.kind === 'autoCapture' && item.viewName) return `自動撮影「${item.viewName}」`
  return item?.kind ? kindLabels[item.kind] || '' : ''
}

function dayStart(time) {
  const date = new Date(time)
  return new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()
}

export function dayLabel(time, now = Date.now()) {
  if (!time) return '日付不明'
  const days = Math.round((dayStart(now) - dayStart(time)) / 86400000)
  if (days === 0) return '今日'
  if (days === 1) return '昨日'
  const date = new Date(time)
  const text = `${date.getMonth() + 1}月${date.getDate()}日（${weekdays[date.getDay()]}）`
  return date.getFullYear() === new Date(now).getFullYear() ? text : `${date.getFullYear()}年${text}`
}

export function clockLabel(time) {
  if (!time) return ''
  const date = new Date(time)
  return `${date.getHours()}:${String(date.getMinutes()).padStart(2, '0')}`
}

export function photoWhen(item, now = Date.now()) {
  const time = photoTime(item)
  return time ? `${dayLabel(time, now)} ${clockLabel(time)}` : '日時不明'
}

export function photoRatio(item) {
  const ratio = Number(item?.width) / Number(item?.height)
  if (!Number.isFinite(ratio) || ratio <= 0) return 16 / 9
  return Math.min(2.4, Math.max(0.5625, ratio))
}

export function byteLabel(bytes) {
  const value = Number(bytes)
  if (!Number.isFinite(value) || value <= 0) return ''
  if (value >= 1024 * 1024) return `${(value / 1024 / 1024).toFixed(1)} MB`
  return `${Math.max(1, Math.round(value / 1024))} KB`
}

export function sizeLabel(item) {
  const size = item?.width && item?.height ? `${item.width} × ${item.height}` : ''
  return [size, byteLabel(item?.bytes)].filter(Boolean).join('、')
}

export function searchText(item, now = Date.now()) {
  const time = photoTime(item)
  const date = time ? new Date(time) : null
  return [
    item?.worldName, ...(item?.users || []), item?.name, photoKindLabel(item), ...(item?.qrUrls || []),
    dayLabel(time, now), date ? `${date.getFullYear()}/${date.getMonth() + 1}/${date.getDate()}` : '',
    date ? `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}` : ''
  ].filter(Boolean).join('\n').normalize('NFKC').toLowerCase()
}

export function filterPhotos(items, { query = '', kind = '', pinnedOnly = false } = {}, now = Date.now()) {
  const words = String(query).normalize('NFKC').toLowerCase().split(/\s+/).filter(Boolean)
  return (items || []).filter((item) => {
    if (kind && item.kind !== kind) return false
    if (pinnedOnly && !item.pinned) return false
    if (!words.length) return true
    const text = searchText(item, now)
    return words.every((word) => text.includes(word))
  })
}

// 旧履歴にはワールドのログの「/ player=…」が入ることがある。
// 実際の入退室は別に記録される。履歴ファイルは変更しない。
function photoForDisplay(item) {
  if (!item?.users?.some((name) => name.startsWith('/ player='))) return item
  return { ...item, users: item.users.filter((name) => !name.startsWith('/ player=')) }
}

export function sortPhotos(items) {
  return (items || []).map((item, index) => ({ item, index, time: photoTime(item) }))
    .sort((a, b) => b.time - a.time || a.index - b.index)
    .map(({ item }) => photoForDisplay(item))
}

// groupPhotos は同じ滞在で撮った写真をワールドごと、場所が分からない写真を日付ごとにまとめる。
export function groupPhotos(items, now = Date.now()) {
  const groups = new Map()
  for (const item of items || []) {
    const time = photoTime(item)
    const world = String(item.worldName || '').trim()
    const key = world ? `world:${item.worldJoinedAt || dayStart(time)}:${world}` : `day:${time ? dayStart(time) : 0}`
    if (!groups.has(key)) groups.set(key, { key, world, items: [], users: new Set(), start: 0 })
    const group = groups.get(key)
    group.items.push(item)
    for (const user of item.users || []) group.users.add(user)
    const start = Date.parse(item.worldJoinedAt || '') || time
    if (!group.start || start < group.start) group.start = start
  }
  return [...groups.values()].map((group) => {
    const people = group.users.size ? `、${group.users.size}人と一緒に` : ''
    return {
      key: group.key,
      title: group.world || dayLabel(group.start, now),
      detail: group.world ? `${dayLabel(group.start, now)} ${clockLabel(group.start)}から${people}` : `${group.items.length}枚`,
      items: group.items
    }
  })
}

// pendingResults は履歴にまだ載っていない処理中の画像と、失敗した画像だけを返す。
export function pendingResults(results, processing = false) {
  return (results || [])
    .map((item, index) => ({ ...item, key: `result-${index}` }))
    .filter((item) => item.processing || item.error || (processing && !item.historyId))
}

export function canDeleteHistoryLocal(item) {
  return !!(item && !item.pinned && item.outputPath && !item.localDeleted && !item.localReadOnly && item.localExists)
}
