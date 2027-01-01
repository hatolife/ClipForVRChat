import { maskWebhook } from './postingSafety.js'

// 設定の変更箇所を調べる計算。画面には依存しない。

const sensitiveSettings = [
  { path: 'output.uploadDiscord', purpose: '通常処理のDiscord投稿', label: 'Discord投稿', tab: 'automation' },
  { path: 'discord.webhookUrl', purpose: '通常処理のDiscord投稿', label: '通常投稿用Webhook URL', tab: 'automation' },
  { path: 'automation.photo.uploadDiscord', purpose: 'VRChat写真自動処理', label: 'Discord投稿', tab: 'automation' },
  { path: 'automation.screenshot.uploadDiscord', purpose: 'スクリーンショット自動処理', label: 'Discord投稿', tab: 'automation' },
  { path: 'autoPhoto.enabled', purpose: 'VRChat写真自動処理', label: '自動処理', tab: 'automation' },
  { path: 'autoPhoto.photoDirectory', purpose: 'VRChat写真自動処理', label: '監視フォルダ', tab: 'automation' },
  { path: 'autoPhoto.webhookUrl', purpose: 'VRChat写真自動処理', label: '専用Webhook URL', tab: 'automation' },
  { path: 'screenshotAutoPost.enabled', purpose: 'スクリーンショット自動処理', label: '自動処理', tab: 'automation' },
  { path: 'screenshotAutoPost.screenshotDirectory', purpose: 'スクリーンショット自動処理', label: '監視フォルダ', tab: 'automation' },
  { path: 'screenshotAutoPost.webhookUrl', purpose: 'スクリーンショット自動処理', label: '専用Webhook URL', tab: 'automation' },
  { path: 'autoCapture.schedule.enabled', purpose: 'カメラの定期撮影', label: '定期撮影', tab: 'autoCapture' },
  { path: 'multiCamera.schedule.enabled', purpose: 'マルチカメラの定期撮影', label: '定期撮影', tab: 'automation' },
  { path: 'multiCamera.uploadDiscord', purpose: 'マルチカメラの定期撮影', label: 'Discord自動投稿', tab: 'automation', detail: 'metadata' },
  { path: 'autoCapture.discord.enabled', purpose: '自動撮影Discord投稿', label: 'Discord自動投稿', tab: 'autoCapture', detail: 'metadata' },
  { path: 'autoCapture.discord.webhookUrl', purpose: '自動撮影Discord投稿', label: '専用Webhook URL', tab: 'automation' }
]

const exactLabels = {
  'autoCapture.similarity.mode': '似た写真の扱い',
  'autoCapture.similarity.thresholdPercent': '写真を省く変化の割合',
  'autoCapture.similarity.recyclePhotoOriginals': '見送ったPhoto原本をごみ箱に移す',
  'autoCapture.osc.vrcHost': 'OSCホスト',
  'autoCapture.osc.vrcInPort': 'OSC送信ポート',
  'autoCapture.osc.appOutPort': 'OSC受信ポート',
  'autoCapture.osc.poseFreshnessSec': '現在位置取得の有効秒数',
  'autoCapture.osc.forward.enabled': 'OSC転送',
  'autoCapture.osc.forward.mode': '転送モード',
  'autoCapture.capture.autoEnablePreplacedLocalAnchor': 'フォールバックモードを自動ON',
  'autoCapture.capture.autoEnablePreplacedLocalAnchorAfterMinutes': 'フォールバック自動ON待機時間',
  'autoCapture.capture.autoDisablePreplacedLocalAnchor': 'フォールバックモードを自動OFF',
  'autoCapture.capture.preplacedLocalAnchor': 'フォールバックモード',
  'autoCapture.idle.enabled': '待機カメラ位置',
  'autoCapture.idle.view': '待機カメラ位置',
  'autoCapture.playerLocal.basisSource': 'プレイヤー基準の取得元',
  'autoCapture.playerLocal.calibrated': 'manual基準位置',
  'autoCapture.playerLocal.updatedAt': 'manual基準位置',
  'autoCapture.playerLocal.basisPose': 'manual基準位置',
  'autoCapture.playerLocal.avatarOsc.parameterPrefix': 'AvatarBeacon parameter prefix',
  'autoCapture.playerLocal.avatarOsc.positionScale': 'AvatarBeacon position scale',
  'autoCapture.playerLocal.avatarOsc.positiveFlagThreshold': 'AvatarBeacon sign threshold',
  'autoCapture.playerLocal.avatarOsc.freshnessSec': 'AvatarBeacon受信の有効秒数',
  'autoCapture.playerLocal.avatarOsc.maxAbsPosition': 'AvatarBeacon position上限',
  'autoCapture.playerLocal.avatarOsc.maxAbsForward': 'AvatarBeacon forward上限'
}

export function serializeSettings(config) {
  return JSON.stringify(config || {})
}

export function changedSettingPaths(before, after, prefix = '') {
  if (serializeSettings(before) === serializeSettings(after)) return []
  if (!before || !after || typeof before !== 'object' || typeof after !== 'object') return [prefix || 'config']
  if (Array.isArray(before) || Array.isArray(after)) return [prefix || 'config']
  const keys = new Set([...Object.keys(before), ...Object.keys(after)])
  const paths = []
  for (const key of keys) {
    const child = prefix ? `${prefix}.${key}` : key
    paths.push(...changedSettingPaths(before[key], after[key], child))
  }
  return paths
}

export function valueAtPath(source, path) {
  return String(path || '').split('.').reduce((current, key) => {
    if (current === undefined || current === null) return undefined
    return current[key]
  }, source)
}

function confirmationValueLabel(value, path = '') {
  if (path.toLowerCase().includes('webhookurl')) {
    return value ? maskWebhook(value) : '未設定'
  }
  if (typeof value === 'boolean') return value ? 'ON' : 'OFF'
  if (value === undefined || value === null || value === '') return '未設定'
  return String(value)
}

function recyclesPhotoOriginals(capture) {
  return capture?.capture?.mode === 'photo' && capture.similarity?.mode === 'all' && capture.similarity.recyclePhotoOriginals === true
}

export function buildSensitiveSettingsConfirmationItems(before, after) {
  const items = []
  for (const definition of sensitiveSettings) {
    const beforeValue = valueAtPath(before, definition.path)
    const afterValue = valueAtPath(after, definition.path)
    if (serializeSettings(beforeValue) === serializeSettings(afterValue)) continue
    items.push({
      key: definition.path,
      tab: definition.tab,
      detail: definition.detail || '',
      text: `${definition.purpose}のために${definition.label}を${confirmationValueLabel(beforeValue, definition.path)}から${confirmationValueLabel(afterValue, definition.path)}に変更した。`
    })
  }
  const previous = before?.autoCapture?.similarity
  const ac = after?.autoCapture
  const current = ac?.similarity
  if (recyclesPhotoOriginals(ac) && (!recyclesPhotoOriginals(before?.autoCapture) || current.thresholdPercent > previous.thresholdPercent)) {
    const condition = current.thresholdPercent === 0 ? '画素が完全に一致する' : `変化した範囲が${current.thresholdPercent}%未満の`
    items.push({
      key: 'autoCapture.similarity.recyclePhotoOriginals', tab: 'autoCapture', detail: '',
      text: `定期撮影で${condition}写真の保存を見送った場合、VRChatが保存した原本をWindowsのごみ箱に移します。`
    })
  }
  const posts = (ac?.schedule?.enabled && ac.discord?.enabled) || (after?.multiCamera?.schedule?.enabled && after.multiCamera.uploadDiscord)
  if (posts && ac?.discord?.includeImages &&
      ['all', 'discord'].includes(previous?.mode) && (current?.mode === 'off' || current?.thresholdPercent < previous.thresholdPercent)) {
    items.push({ key: 'autoCapture.similarity.mode', tab: 'autoCapture', detail: '',
      text: '似た写真の扱いを変更したため、定期撮影でDiscordに投稿する写真が増える可能性があります。' })
  }
  return items
}

export function settingLabelForPath(path) {
  if (exactLabels[path]) return exactLabels[path]
  if (path === 'autoCapture.osc.forward.targets') return 'OSC転送先'
  if (path.startsWith('autoCapture.osc.forward.targets.')) return 'OSC転送先'
  if (path.startsWith('autoCapture.playerLocal.basisPose.')) return 'manual基準位置'
  if (path.startsWith('image.')) return '画像変換'
  if (path.startsWith('output.uploadDiscord') || path.startsWith('discord.')) return 'Discord投稿'
  if (path.startsWith('output.saveLocal') || path.startsWith('output.local') || path.startsWith('output.detectQrCodeUrls')) return '処理結果'
  if (path.startsWith('automation.')) return '画像の扱い'
  if (path.startsWith('autoPhoto.')) return 'VRChat写真自動処理'
  if (path.startsWith('screenshotAutoPost.')) return 'スクリーンショット自動処理'
  if (path.startsWith('update.')) return 'その他 更新確認'
  if (path.startsWith('autoCapture.osc.')) return '自動撮影 OSC'
  if (path.startsWith('autoCapture.capture.preplacedLocalAnchor')) return 'フォールバックモード'
  if (path.startsWith('autoCapture.idle.')) return '待機カメラ位置'
  if (path.startsWith('autoCapture.capture.')) return '自動撮影 撮影方式'
  if (path.startsWith('autoCapture.views.')) return '構図設定'
  if (path.startsWith('autoCapture.schedule.')) return 'カメラの定期撮影'
  if (path.startsWith('multiCamera.')) return 'マルチカメラの定期撮影'
  if (path.startsWith('autoCapture.stream.') || path.startsWith('autoCapture.output.')) return '自動撮影 撮影・出力'
  if (path.startsWith('autoCapture.discord.')) return '自動撮影 Discord投稿'
  if (path.startsWith('autoCapture.restore.')) return '撮影後復元'
  if (path.startsWith('autoCapture.presence.')) return '同席ユーザー情報'
  if (path.startsWith('autoCapture.playerLocal.')) return 'プレイヤー基準'
  return '設定'
}

// changedPathsFromBaseline は保存済みの設定（JSON文字列）から変わった項目を返す。読めない場合はnullを返す。
export function changedPathsFromBaseline(baseline, config) {
  const before = parseBaseline(baseline)
  return before && changedSettingPaths(before, config)
}

export function parseBaseline(baseline) {
  try {
    return JSON.parse(baseline || '{}')
  } catch {
    return null
  }
}
