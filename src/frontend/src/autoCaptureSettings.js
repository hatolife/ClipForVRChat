// 自動撮影の設定の補完と、構図の作成。画面には依存しない。

// 設定にない項目へ既定値を入れ、自動撮影の設定を返す。
export function withAutoCaptureDefaults(config) {
  if (!config.autoCapture) {
    config.autoCapture = {}
  }
  const autoCapture = config.autoCapture
  autoCapture.schedule ||= {}
  if (autoCapture.schedule.captureOnStart === undefined) autoCapture.schedule.captureOnStart = true
  // 未設定のまま設定画面を開いた場合も、2本目はオフのままにする。
  config.multiCamera ||= { schedule: { ...autoCapture.schedule, enabled: false }, actions: {}, uploadDiscord: false }
  autoCapture.osc ||= {}
  autoCapture.osc.forward ||= {}
  if (autoCapture.osc.forward.enabled === undefined) autoCapture.osc.forward.enabled = false
  autoCapture.osc.forward.mode ||= 'all'
  autoCapture.osc.forward.targets ||= []
  autoCapture.playerLocal ||= {}
  autoCapture.playerLocal.basisSource ||= 'avatar_osc'
  autoCapture.playerLocal.avatarOsc ||= {}
  autoCapture.capture ||= {}
  autoCapture.capture.mode ??= 'stream'
  autoCapture.similarity ||= {}
  const similarity = autoCapture.similarity
  if (similarity.mode === undefined) similarity.mode = 'all'
  if (similarity.thresholdPercent === undefined) similarity.thresholdPercent = 2
  if (similarity.recyclePhotoOriginals === undefined) similarity.recyclePhotoOriginals = true
  if (!['off', 'discord', 'all'].includes(similarity.mode)) {
    similarity.mode = 'off'
    similarity.recyclePhotoOriginals = false
  }
  if (!Number.isFinite(similarity.thresholdPercent) || similarity.thresholdPercent < 0 || similarity.thresholdPercent > 10) {
    similarity.thresholdPercent = 2
    similarity.recyclePhotoOriginals = false
  }
  if (similarity.recyclePhotoOriginals !== true) similarity.recyclePhotoOriginals = false
  if (autoCapture.capture.preplacedLocalAnchor === undefined) autoCapture.capture.preplacedLocalAnchor = false
  if (autoCapture.capture.autoEnablePreplacedLocalAnchor === undefined) autoCapture.capture.autoEnablePreplacedLocalAnchor = false
  if (!Number.isFinite(Number(autoCapture.capture.autoEnablePreplacedLocalAnchorAfterMinutes)) || Number(autoCapture.capture.autoEnablePreplacedLocalAnchorAfterMinutes) <= 0) autoCapture.capture.autoEnablePreplacedLocalAnchorAfterMinutes = 5
  if (autoCapture.capture.autoDisablePreplacedLocalAnchor === undefined) autoCapture.capture.autoDisablePreplacedLocalAnchor = false
  if (autoCapture.capture.openCameraBeforeBatch === undefined) autoCapture.capture.openCameraBeforeBatch = false
  if (autoCapture.capture.closeCameraAfterBatch === undefined) autoCapture.capture.closeCameraAfterBatch = false
  if (autoCapture.capture.autoLevelRollBeforeShot === undefined) autoCapture.capture.autoLevelRollBeforeShot = true
  if (!Number.isFinite(Number(autoCapture.capture.settleDelayMs))) autoCapture.capture.settleDelayMs = 1500
  if (!Number.isFinite(Number(autoCapture.capture.buttonReleaseDelayMs))) autoCapture.capture.buttonReleaseDelayMs = 200
  autoCapture.stream ||= {}
  if (!Number.isFinite(Number(autoCapture.stream.startDelayMs))) autoCapture.stream.startDelayMs = 1000
  if (!Number.isFinite(Number(autoCapture.stream.recoveryOnDelayMs))) autoCapture.stream.recoveryOnDelayMs = 800
  if (!Number.isFinite(Number(autoCapture.stream.recoveryOffDelayMs))) autoCapture.stream.recoveryOffDelayMs = 300
  if (!Number.isFinite(Number(autoCapture.stream.recoveryRestartDelayMs))) autoCapture.stream.recoveryRestartDelayMs = 1200
  if (autoCapture.stream.debugRecordingEnabled === undefined) autoCapture.stream.debugRecordingEnabled = false
  if (!autoCapture.stream.debugFrameCount) autoCapture.stream.debugFrameCount = 8
  autoCapture.output ||= {}
  autoCapture.presence ||= {}
  autoCapture.discord ||= {}
  autoCapture.idle ||= {}
  if (autoCapture.idle.enabled === undefined) autoCapture.idle.enabled = false
  autoCapture.idle.view ||= {}
  const idleView = autoCapture.idle.view
  idleView.id ||= 'idle'
  idleView.name ||= '待機位置'
  idleView.coordinateSpace ||= 'player_local'
  idleView.pose ||= {}
  idleView.pose.position ||= {}
  idleView.pose.rotation ||= {}
  if (idleView.pose.position.x === undefined) idleView.pose.position.x = 0
  if (idleView.pose.position.y === undefined) idleView.pose.position.y = -5
  if (idleView.pose.position.z === undefined) idleView.pose.position.z = 0
  if (idleView.pose.rotation.x === undefined) idleView.pose.rotation.x = 0
  if (idleView.pose.rotation.y === undefined) idleView.pose.rotation.y = 0
  if (idleView.pose.rotation.z === undefined) idleView.pose.rotation.z = 0
  if (idleView.zoom === undefined) idleView.zoom = 45
  if (idleView.exposure === undefined || idleView.exposure === null) idleView.exposure = 0
  autoCapture.restore ||= {}
  autoCapture.restore.fallback ||= {}
  if (autoCapture.restore.enabled === undefined) autoCapture.restore.enabled = true
  if (autoCapture.restore.preferSnapshot === undefined) autoCapture.restore.preferSnapshot = true
  if (!autoCapture.restore.snapshotFreshnessSec) autoCapture.restore.snapshotFreshnessSec = 10
  if (!Number.isFinite(Number(autoCapture.restore.modeDelayMs))) autoCapture.restore.modeDelayMs = 150
  const restoreFallback = autoCapture.restore.fallback
  if (restoreFallback.mode === undefined) restoreFallback.mode = 0
  if (restoreFallback.streaming === undefined) restoreFallback.streaming = false
  if (restoreFallback.smoothMovement === undefined) restoreFallback.smoothMovement = true
  if (restoreFallback.restorePose === undefined) restoreFallback.restorePose = false
  restoreFallback.pose ||= {}
  restoreFallback.pose.position ||= {}
  restoreFallback.pose.rotation ||= {}
  if (restoreFallback.pose.position.x === undefined) restoreFallback.pose.position.x = 0
  if (restoreFallback.pose.position.y === undefined) restoreFallback.pose.position.y = 0
  if (restoreFallback.pose.position.z === undefined) restoreFallback.pose.position.z = 0
  if (restoreFallback.pose.rotation.x === undefined) restoreFallback.pose.rotation.x = 0
  if (restoreFallback.pose.rotation.y === undefined) restoreFallback.pose.rotation.y = 0
  if (restoreFallback.pose.rotation.z === undefined) restoreFallback.pose.rotation.z = 0
  if (restoreFallback.zoom === undefined) restoreFallback.zoom = 45
  if (restoreFallback.exposure === undefined || restoreFallback.exposure === 4) restoreFallback.exposure = 0
  if (restoreFallback.focalDistance === undefined) restoreFallback.focalDistance = 1.5
  if (restoreFallback.aperture === undefined) restoreFallback.aperture = 15
  if (restoreFallback.showUiInCamera === undefined) restoreFallback.showUiInCamera = false
  if (restoreFallback.lock === undefined) restoreFallback.lock = false
  if (restoreFallback.localPlayer === undefined) restoreFallback.localPlayer = true
  if (restoreFallback.remotePlayer === undefined) restoreFallback.remotePlayer = true
  if (restoreFallback.environment === undefined) restoreFallback.environment = true
  if (restoreFallback.greenScreen === undefined) restoreFallback.greenScreen = false
  if (restoreFallback.autoLevelRoll === undefined) restoreFallback.autoLevelRoll = true
  autoCapture.views ||= []
  return autoCapture
}

// 構図にない項目へ既定値を入れ、並び順に揃える。
export function withCameraViewDefaults(views) {
  views.forEach((view, index) => {
    view.sortOrder = Number.isFinite(Number(view.sortOrder)) ? Number(view.sortOrder) : index
    view.pose ||= {}
    view.pose.position ||= {}
    view.pose.rotation ||= {}
    if (view.zoom === undefined || view.zoom === null) view.zoom = 45
    if (view.exposure === undefined || view.exposure === null) view.exposure = 0
    if (view.localPlayer === undefined || view.localPlayer === null) view.localPlayer = true
    if (view.remotePlayer === undefined || view.remotePlayer === null) view.remotePlayer = true
    if (view.environment === undefined || view.environment === null) view.environment = true
  })
  return views.sort((a, b) => (a.sortOrder ?? 0) - (b.sortOrder ?? 0))
}

export function newAutoCaptureView(views, overrides = {}) {
  const id = overrides.id || uniqueAutoCaptureViewId(views, 'view')
  return {
    id,
    name: overrides.name || `構図 ${views.length + 1}`,
    enabled: overrides.enabled ?? true,
    sortOrder: overrides.sortOrder ?? views.length,
    coordinateSpace: overrides.coordinateSpace || 'world',
    pose: {
      position: { x: 0, y: 0, z: 0, ...(overrides.pose?.position || {}) },
      rotation: { x: 0, y: 0, z: 0, ...(overrides.pose?.rotation || {}) }
    },
    zoom: overrides.zoom ?? 45,
    exposure: overrides.exposure ?? 0,
    focalDistance: overrides.focalDistance ?? null,
    aperture: overrides.aperture ?? null,
    lookAtMe: overrides.lookAtMe ?? null,
    showUiInCamera: overrides.showUiInCamera ?? null,
    localPlayer: overrides.localPlayer ?? true,
    remotePlayer: overrides.remotePlayer ?? true,
    environment: overrides.environment ?? true,
    settleDelayMs: overrides.settleDelayMs ?? 0,
    captureDelayMs: overrides.captureDelayMs ?? 0,
    calibrated: overrides.calibrated ?? false
  }
}

export function uniqueAutoCaptureViewId(views, prefix) {
  const used = new Set(views.map((view) => view.id))
  const base = String(prefix || 'view').trim().replace(/[^a-zA-Z0-9_-]+/g, '-').replace(/^-+|-+$/g, '') || 'view'
  let id = base
  let index = 2
  while (used.has(id)) {
    id = `${base}-${index}`
    index += 1
  }
  return id
}

export function oscForwardTargetIsSelf(osc, target) {
  if (!target || Number(target.port) !== Number(osc.appOutPort)) return false
  const targetHost = String(target.host || '127.0.0.1').trim().toLowerCase()
  const receiveHost = String(osc.vrcHost || '127.0.0.1').trim().toLowerCase()
  const loopback = new Set(['', '127.0.0.1', 'localhost', '::1'])
  return targetHost === receiveHost || (loopback.has(targetHost) && loopback.has(receiveHost))
}
