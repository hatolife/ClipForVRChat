import { hasPlayerBasis, isLastKnownBasis } from './oscText.js'

// 送信元の一覧は手動確認時の情報。過去の検出を現在の配信・受信と扱わない。
function selectedSender(capture, schedule, panels, spout) {
  const candidates = (spout.senders || []).filter(s => s.name && !/^ClipForVRChat Collage/i.test(s.name.trim()))
  if (schedule?.mode === 'senders') return candidates.find(s => panels.some(p => p.sender === s.name))
  const stream = capture.stream
  if (!schedule && stream?.spoutAutoSelect === false && stream.spoutSenderName?.trim()) {
    return candidates.find(s => s.name === stream.spoutSenderName.trim())
  }
  return candidates.find(s => /^VRC(?:hat)?[ _-]*Sender[ _-]*[1-4]$/i.test(s.name.trim()) ||
    /^VRChat Stream Camera$/i.test(s.name.trim()) || /(?:^|[\\/])VRChat\.exe$/i.test(s.hostPath || ''))
}

function cameraReading(status, stream, sender, checked) {
  const mode = status?.receiving ? status.cameraMode : null
  const streaming = status?.receiving ? status.cameraStreaming : null
  // Modeは写真カメラの状態。Mode 0 でも配信や実際の映像受信が続く。
  if (stream) {
    if (Number.isFinite(status?.spoutFrameAgeMs)) return { level: 'ok', text: 'Spout映像を受信済み', kind: 'frame' }
    if (sender) return { level: 'ok', text: 'Spout送信元を検出', kind: 'sender' }
    // VRChat can echo Streaming=true even when it publishes no texture.
    if (checked) return { level: 'warn', text: 'Spout送信元を未検出', kind: 'missing' }
    if (streaming === true) return { level: 'off', text: 'Spoutオン（OSC応答）', kind: 'streaming' }
    if (streaming === false) return { level: 'off', text: 'Spout配信オフ', kind: 'idle' }
    if (mode === 0) return { level: 'off', text: 'Spout映像は未確認', kind: 'unknown' }
  }
  if (mode === 0) return { level: 'warn', text: 'カメラが閉じています', kind: 'closed' }
  if (mode > 0) return { level: 'ok', text: 'カメラが開いています', kind: 'open' }
  return { level: 'off', text: 'カメラの状態は未確認', kind: 'unknown' }
}

// サイドバー・ミニウィンドウ・接続画面で撮影方式と受信根拠を共有する。
export function connectionContext(status, config, spout, now = Date.now()) {
  const capture = config?.autoCapture || {}
  const panels = config?.scheduledCollage?.panels || []
  const multi = config?.multiCamera?.schedule?.enabled && panels.length
  const schedule = multi ? config.scheduledSpout : null
  const stream = Boolean(schedule) || capture.capture?.mode === 'stream'
  const checked = stream && spout?.sendersChecked === true && spout.checkedAt != null && now >= spout.checkedAt && now - spout.checkedAt < 30000
  const sender = checked ? selectedSender(capture, schedule, panels, spout) : undefined
  const usesPosition = capture.schedule?.enabled || !schedule || (schedule.mode === 'dolly' && !schedule.nativeLocal &&
    [...(capture.views || []), schedule.opposite].some(v => v?.coordinateSpace === 'player_local' && panels.some(p => p.view === v.id)))
  return {
    stream, checked, sender, camera: cameraReading(status, stream, sender, checked),
    externalSender: schedule?.mode === 'senders' || (!schedule && capture.stream?.spoutAutoSelect === false && Boolean(capture.stream.spoutSenderName?.trim())),
    fallback: !schedule && Boolean(capture.capture?.preplacedLocalAnchor),
    manualBasis: capture.playerLocal?.basisSource === 'manual' || !usesPosition
  }
}

export function connectionAdvice(status, { fallback = false, manualBasis = false, stream = false, externalSender = false, camera = cameraReading(status, stream) } = {}, captureStatus) {
  if (!status) return { level: 'off', label: '確認中', title: '接続を確認しています', detail: '少しお待ちください。' }
  if (!status.listening) {
    return { level: 'warn', label: '受信できません', title: `受信ポート ${status.listenPort} を使えません`, detail: '別のアプリが同じポートを使っている可能性があります。そのアプリを閉じるか、設定で受信ポートを変えてください。' }
  }
  if (!status.receiving) {
    return { level: 'off', label: 'VRChatを待っています', title: 'VRChatから信号が届いていません', detail: 'VRChatを起動し、Action Menuの Options > OSC > Enabled をオンにしてください。' }
  }
  if (camera.kind === 'closed') {
    return { level: 'warn', label: camera.text, title: '写真カメラを開いてください', detail: 'Photo方式ではVRChatの写真カメラを使います。' }
  }
  if (!fallback && !manualBasis && !hasPlayerBasis(status.beacon)) {
    return { level: 'warn', label: '自分の位置が不明', title: 'AvatarBeaconの位置が届いていません', detail: 'AvatarBeaconを入れたアバターに着替えて少し歩いてください。導入しない場合は、カメラを固定したまま撮るフォールバックモードを使えます。' }
  }
  if (stream && camera.kind === 'missing') {
    const detail = externalSender
      ? '指定した送信元で映像を配信してから、もう一度確認してください。'
      : 'VRChatのストリームカメラで「Spoutストリーム」をオンにし、もう一度確認してください。'
    return { level: 'warn', label: 'Spout送信元なし', title: '確認時に送信元が見つかりませんでした', detail }
  }
  if (stream && !fallback && captureStatus?.enabled && captureStatus.unchangedViews && !captureStatus.lastError) {
    return {
      level: 'warn', label: '前回の構図を確認', title: '各構図の映像がほぼ同じです',
      detail: '前回の定期撮影で、VRChatからカメラ位置の応答がありませんでした。写真を見比べてください。定期撮影は継続中です。',
      reviewPhotos: true
    }
  }
  if (!fallback && !manualBasis && isLastKnownBasis(status.beacon)) {
    return { level: 'ok', label: '前回の位置を使用', title: '最後に受信した位置と向きを使います', detail: '移動した場合は構図がずれることがあります。AvatarBeaconを再受信すると自動で更新します。' }
  }
  const connected = { level: 'ok', label: 'VRChatと接続中' }
  if (stream) {
    if (camera.kind === 'streaming') return { ...connected, title: 'Spout映像は未確認です', detail: 'OSCではオンと応答しています。「もう一度確認する」で送信元を調べられます。' }
    if (camera.kind === 'frame') return { ...connected, title: 'Spout映像を受信しました', detail: 'このアプリで直近の映像を確認できました。' }
    return { ...connected, title: camera.kind === 'sender' ? 'Spout送信元が見つかりました' : camera.text, detail: 'マルチカメラの「映像確認」で実際の映像を確認できます。' }
  }
  return camera.kind === 'open'
    ? { ...connected, title: '写真カメラが開いています', detail: 'VRChatからカメラの信号が届いています。' }
    : { ...connected, title: 'カメラの状態は未確認です', detail: '撮影前にVRChatの写真カメラを確認してください。' }
}

// isPositionLog は居場所が分かるOSCかを返す。
export function isPositionLog(entry) {
  return /avatar_beacon\/(?:coord|forward)|\/usercamera\/Pose/i.test(entry?.address || '')
}

export function remainingLabel(nextAt, now = Date.now()) {
  const time = Date.parse(nextAt || '')
  if (!Number.isFinite(time)) return ''
  const seconds = Math.max(0, Math.ceil((time - now) / 1000))
  const hours = Math.floor(seconds / 3600)
  const minutes = Math.floor(seconds / 60) % 60
  const rest = String(seconds % 60).padStart(2, '0')
  return hours ? `${hours}:${String(minutes).padStart(2, '0')}:${rest}` : `${minutes}:${rest}`
}

export function intervalLabel(seconds) {
  const value = Math.max(0, Math.round(Number(seconds) || 0))
  if (value < 60) return `${value}秒ごと`
  const minutes = Math.floor(value / 60)
  return value % 60 ? `${minutes}分${value % 60}秒ごと` : `${minutes}分ごと`
}

// captureSummary は自動撮影の進み具合を、時間表示、説明、進んだ割合へまとめる。
export function captureSummary(status, now = Date.now()) {
  if (!status?.enabled || status.phase === 'stopped') return { text: '停止中', note: '自動撮影は動いていません', ratio: 0, running: false }
  if (status.phase === 'queued') return { text: '順番待ち', note: 'カメラが空くまで待機中', ratio: 1, running: true }
  if (status.phase === 'capturing') return { text: '撮影中', note: '撮影と保存を進めています', ratio: 1, running: true }
  const remaining = remainingLabel(status.nextAt, now)
  if (status.phase === 'preparing' && remaining && Date.parse(status.nextAt) > now) {
    return { text: remaining, note: '初回待機の残り', ratio: 0, running: true }
  }
  if (status.phase === 'waiting' && remaining) {
    const total = Math.max(1, status.intervalSec) * 1000
    const ratio = Math.min(1, Math.max(0, 1 - (Date.parse(status.nextAt) - now) / total))
    return { text: remaining, note: '次の撮影まで', ratio, running: true }
  }
  return { text: '準備中', note: '撮影に必要な信号を待っています', ratio: 0, running: true }
}
