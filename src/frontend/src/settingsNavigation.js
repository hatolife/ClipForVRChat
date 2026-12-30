export const settingsNavigation = Object.freeze([
  { id: 'automation', label: '画像の扱い', group: 'primary' },
  { id: 'autoCapture', label: '撮影処理', group: 'primary' },
  { id: 'osc', label: 'OSC', group: 'advanced' },
  { id: 'other', label: 'その他', group: 'advanced' }
])

export function autoCaptureSettingsCategory(path) {
  if (path === 'autoCapture.osc' || path.startsWith('autoCapture.osc.') || path === 'autoCapture.playerLocal' || path.startsWith('autoCapture.playerLocal.')) return 'osc'
  if (path === 'autoCapture' || path.startsWith('autoCapture.')) return 'autoCapture'
  return ''
}
