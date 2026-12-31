// OSCの記録とAvatarBeaconの状態を、表示用の形へ直す。画面には依存しない。

export function oscLogDirectionLabel(direction) {
  switch (direction) {
    case 'receive':
      return '受信'
    case 'send':
      return '送信'
    case 'forward':
      return '転送'
    default:
      return direction || '-'
  }
}

export function formatOSCLogLine(entry) {
  if (!entry) return ''
  const parts = [
    entry.time || '',
    oscLogDirectionLabel(entry.direction),
    entry.status || '',
    entry.address || '',
    entry.typeTags || '',
    entry.values || '',
    entry.remote ? `remote=${entry.remote}` : '',
    entry.target ? `target=${entry.target}` : '',
    entry.error ? `error=${entry.error}` : ''
  ].filter(Boolean)
  return parts.join(' | ')
}

// 保持した値は構図と撮影に使える。新たに届いた信号として追尾を起動しない。
export function isLastKnownBasis(status) {
  return status?.source === 'avatar_osc' && status.status === 'last_known' &&
    Boolean(status.updatedAt && status.pose?.position && status.pose?.rotation)
}

export function hasPlayerBasis(status) {
  return Boolean(status?.fresh && (!status.status || status.status === 'ready')) || isLastKnownBasis(status)
}

export function normalizeAvatarOSCBasisStatus(status) {
  const pickNumber = (value) => (Number.isFinite(Number(value)) ? Number(value) : null)
  const position = status?.position || status?.basisPose?.position || status?.pose?.position || null
  const normalizedPosition = position && typeof position === 'object'
    ? {
        x: pickNumber(position.x),
        y: pickNumber(position.y),
        z: pickNumber(position.z)
      }
    : null
  const yaw = pickNumber(status?.yaw ?? status?.rotationYaw ?? status?.basisPose?.rotation?.y ?? status?.pose?.rotation?.y)
  const state = String(status?.state || status?.receiverState || status?.status || '').trim()
  return {
    available: isLastKnownBasis(status) || (status?.available ?? status?.enabled ?? status?.receiving ?? status?.fresh ?? state === 'ready'),
    state,
    lastReceivedAt: String(status?.updatedAt || status?.lastReceivedAt || status?.lastReceived || '').trim(),
    position: normalizedPosition,
    yaw,
    error: String(status?.error || status?.diagnostic || '').trim(),
    message: String(status?.message || '').trim(),
    sourcePrefix: String(status?.sourcePrefix || status?.prefix || status?.parameterPrefix || '').trim(),
    rawSampleCount: Number.isFinite(Number(status?.rawSampleCount)) ? Number(status.rawSampleCount) : 0,
    lastReceivedAddress: String(status?.lastReceivedAddress || '').trim(),
    autoFallback: Boolean(status?.autoFallback)
  }
}
