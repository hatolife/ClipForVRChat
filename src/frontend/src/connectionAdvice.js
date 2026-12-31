// 接続状態から、いま利用者がすべきことを1つ選ぶ。

export function connectionAdvice(status, { fallback = false, manualBasis = false } = {}) {
  if (!status) return { level: 'off', label: '確認中', title: '接続を確認しています', detail: '少しお待ちください。' }
  if (!status.listening) {
    return { level: 'warn', label: '受信できません', title: `受信ポート ${status.listenPort} を使えません`, detail: '別のアプリが同じポートを使っている可能性があります。そのアプリを閉じるか、設定で受信ポートを変えてください。' }
  }
  if (!status.receiving) {
    return { level: 'off', label: 'VRChatを待っています', title: 'VRChatから信号が届いていません', detail: 'VRChatを起動し、Action Menuの Options > OSC > Enabled をオンにしてください。' }
  }
  if (status.cameraMode === 0) {
    return { level: 'warn', label: 'カメラが閉じています', title: 'VRChatでカメラを開いてください', detail: '閉じたままだと、次の自動撮影は失敗します。' }
  }
  if (!fallback && !manualBasis && !status.beacon?.fresh) {
    return { level: 'warn', label: '自分の位置が不明', title: 'AvatarBeaconの信号が届いていません', detail: 'AvatarBeaconを入れたアバターに着替えて少し歩いてください。導入しない場合は、カメラを固定したまま撮るフォールバックモードを使えます。' }
  }
  return { level: 'ok', label: 'VRChatと接続中', title: '必要な準備はできています', detail: status.cameraMode === undefined || status.cameraMode === null ? 'カメラの状態はまだ届いていません。自動撮影の前に、VRChatでカメラを開いておいてください。' : 'このまま撮影できます。' }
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
