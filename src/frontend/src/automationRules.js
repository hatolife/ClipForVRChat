// 画像の種類ごとの処理と、Discordへの投稿が増える変更の判定を扱う。

export const automationActions = Object.freeze([
  { id: 'resize', label: '縮小' },
  { id: 'saveLocal', label: '保存' },
  { id: 'uploadDiscord', label: 'Discordへ投稿' },
  { id: 'copyUrl', label: 'URLを自動コピー' },
  { id: 'detectQr', label: 'QRを読む' }
])

const actionPaths = Object.freeze({
  manual: {
    resize: 'automation.manualResize',
    saveLocal: 'output.saveLocal',
    uploadDiscord: 'output.uploadDiscord',
    copyUrl: 'output.copySingleUrlToClipboard',
    detectQr: 'output.detectQrCodeUrls'
  },
  photo: Object.fromEntries(automationActions.map(({ id }) => [id, `automation.photo.${id}`])),
  screenshot: Object.fromEntries(automationActions.map(({ id }) => [id, `automation.screenshot.${id}`])),
  multiCamera: {
    resize: 'multiCamera.actions.resize',
    uploadDiscord: 'multiCamera.uploadDiscord',
    copyUrl: 'multiCamera.actions.copyUrl',
    detectQr: 'multiCamera.actions.detectQr'
  },
  autoCapture: {
    resize: 'automation.autoCapture.resize',
    uploadDiscord: 'autoCapture.discord.enabled',
    copyUrl: 'automation.autoCapture.copyUrl',
    detectQr: 'automation.autoCapture.detectQr'
  }
})

export const automationSources = Object.freeze([
  { id: 'manual', label: '手で入れた画像', enabledPath: '', directoryPath: '', webhookPath: 'discord.webhookUrl' },
  { id: 'photo', label: 'VRChatで撮った写真', enabledPath: 'autoPhoto.enabled', directoryPath: 'autoPhoto.photoDirectory', webhookPath: 'autoPhoto.webhookUrl' },
  { id: 'screenshot', label: 'スクリーンショット', enabledPath: 'screenshotAutoPost.enabled', directoryPath: 'screenshotAutoPost.screenshotDirectory', webhookPath: 'screenshotAutoPost.webhookUrl' },
  { id: 'autoCapture', label: 'カメラの定期撮影', enabledPath: 'autoCapture.schedule.enabled', directoryPath: '', webhookPath: 'autoCapture.discord.webhookUrl' },
  { id: 'multiCamera', label: 'マルチカメラの定期撮影', enabledPath: 'multiCamera.schedule.enabled', directoryPath: '', webhookPath: 'autoCapture.discord.webhookUrl' }
])

export function valueAt(source, path) {
  return String(path).split('.').reduce((current, key) => current?.[key], source)
}

export function setValueAt(source, path, value) {
  const keys = String(path).split('.')
  const last = keys.pop()
  let current = source
  for (const key of keys) {
    current[key] ||= {}
    current = current[key]
  }
  current[last] = value
}

// 自動撮影の保存は常に有効。似た写真の扱いは「撮影処理」で指定する。
export function actionLocked(source, action) {
  return (source === 'autoCapture' || source === 'multiCamera') && action === 'saveLocal'
}

export function actionEnabled(config, source, action) {
  if (actionLocked(source, action)) return true
  return Boolean(valueAt(config, actionPaths[source][action]))
}

export function setAction(config, source, action, value) {
  if (actionLocked(source, action)) return
  setValueAt(config, actionPaths[source][action], Boolean(value))
}

export function sourceEnabled(config, source) {
  const path = automationSources.find(({ id }) => id === source)?.enabledPath
  return path ? Boolean(valueAt(config, path)) : true
}

export function webhookFor(config, source) {
  const path = automationSources.find(({ id }) => id === source)?.webhookPath
  return String(valueAt(config, path) || valueAt(config, 'discord.webhookUrl') || '').trim()
}

export function discordPost(config, automated, subject = '') {
  if (!webhookFor(config, automated ? 'autoCapture' : 'manual')) return 'Discordの投稿先が未設定'
  const target = automated && config.autoCapture.discord.webhookUrl ? '自動撮影用' : 'ふだんの投稿先'
  return subject + 'Discordに投稿（' + target + '）'
}

// マルチカメラだけ、撮影方法や合成に使う入力が変わるときも確認する。
function collagePosting(config) {
  const layout = config.scheduledCollage
  if (!layout) return ''
  if (config.scheduledSpout?.mode === 'dolly') return '固定Dollyの合成画像のみ'
  if (config.scheduledSpout?.mode === 'senders') return '指定したSpout送信元の合成画像のみ'
  return layout.onlyComposite ? '合成画像のみ' : '各構図の画像と合成画像'
}

function posting(config, source) {
  return {
    collage: source.id === 'multiCamera' ? collagePosting(config) : '',
    inputs: source.id === 'multiCamera' && config.scheduledCollage
      ? JSON.stringify(config.scheduledCollage?.panels?.map(p => config.scheduledSpout?.mode === 'senders' ? p.sender : p.view))
      : '',
    active: sourceEnabled(config, source.id) && actionEnabled(config, source.id, 'uploadDiscord'),
    target: webhookFor(config, source.id),
    directory: source.directoryPath ? String(valueAt(config, source.directoryPath) || '') : ''
  }
}

// postingChanges は変更後に新しく投稿される画像の種類と、送り先や見張る場所が変わる種類を返す。
export function postingChanges(before, after) {
  return automationSources.map((source) => ({ source, from: posting(before, source), to: posting(after, source) }))
    .filter(({ from, to }) => to.active && (!from.active || (to.target && from.target !== to.target) || from.directory !== to.directory || from.collage !== to.collage || from.inputs !== to.inputs))
    .map(({ source, from, to }) => ({ id: source.id, label: source.label,
      ...(from.collage !== to.collage || from.inputs !== to.inputs || (!from.active && to.collage) ? { detail: '定期撮影で' + (to.collage || '各構図の画像') + 'を投稿します。' } : {}),
      started: !from.active, target: to.target, directory: to.directory }))
}

// missingWebhookSources は投稿する設定なのに投稿先がない種類を返す。
export function missingWebhookSources(config) {
  return automationSources.filter((source) => {
    const { active, target } = posting(config, source)
    return active && !target
  })
}
