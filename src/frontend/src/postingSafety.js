// 投稿先の表示と、投稿につながる入力の確認。画面には依存しない。

export function maskWebhook(value) {
  const text = String(value || '').trim()
  if (!text) return ''
  const parts = text.split('/')
  if (parts.length < 2) return '(設定済み)'
  const id = parts[parts.length - 2] || ''
  const token = parts[parts.length - 1] || ''
  const shortToken = token.length > 8 ? `${token.slice(0, 4)}...${token.slice(-4)}` : '****'
  return `${id}/${shortToken}`
}

function normalizedWatchDirectory(path) {
  return String(path || '')
    .trim()
    .replace(/^"+|"+$/g, '')
    .replace(/\\/g, '/')
    .replace(/\/+$/g, '')
}

export function autoProcessingWatchDirectoryWarning(path) {
  const normalized = normalizedWatchDirectory(path)
  if (!normalized) return '監視フォルダが未設定です。'
  const lower = normalized.toLowerCase()
  if (/^[a-z]:$/i.test(normalized) || normalized === '/') {
    return 'ドライブ直下やルートフォルダは監視範囲が広すぎます。専用フォルダを指定してください。'
  }
  const parts = lower.split('/').filter(Boolean)
  const leaf = parts[parts.length - 1] || ''
  if (/^[a-z]:$/i.test(parts[0] || '') && parts.length <= 2) {
    return 'ユーザーフォルダ全体に近い場所です。専用フォルダを指定してください。'
  }
  if (/^[a-z]:$/i.test(parts[0] || '') && parts[1] === 'users' && parts.length <= 3) {
    return 'ユーザーフォルダ全体に近い場所です。専用フォルダを指定してください。'
  }
  if (parts[0] === 'home' && parts.length <= 2) {
    return 'ユーザーフォルダ全体に近い場所です。専用フォルダを指定してください。'
  }
  if (parts[0] === 'users' && parts.length <= 2) {
    return 'ユーザーフォルダ全体に近い場所です。専用フォルダを指定してください。'
  }
  if (parts.length >= 3 && parts[0] === 'users' && ['desktop', 'downloads', 'documents', 'pictures', 'videos', 'music', 'onedrive'].includes(leaf)) {
    return '広い既知フォルダです。意図しない画像が自動投稿されないよう、専用フォルダを推奨します。'
  }
  if (['desktop', 'downloads', 'documents', 'pictures', 'videos', 'music', 'onedrive'].includes(leaf)) {
    return '広い既知フォルダです。意図しない画像が自動投稿されないよう、専用フォルダを推奨します。'
  }
  return ''
}

export function isTrustedDiscordImageURL(url) {
  try {
    const parsed = new URL(String(url || ''))
    return parsed.protocol === 'https:' &&
      ['cdn.discordapp.com', 'media.discordapp.net'].includes(parsed.hostname.toLowerCase()) &&
      parsed.pathname.startsWith('/attachments/')
  } catch {
    return false
  }
}
