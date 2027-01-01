import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createRenderer, h, nextTick } from 'vue'
import { preset } from './collageModel.js'

// Vueのマウント、監視、破棄を実行する。画面の描画とWails呼び出しはテスト内に閉じる。
const api = {}
globalThis.window = new EventTarget()
window.go = { main: { App: api } }
const { MultiCameraScreen } = await import('./collageEditor.js')
const { workspace } = await import('./workspace.js')
const renderer = createRenderer({
  createElement: () => ({}), insert() {}, remove() {}, parentNode: () => null, nextSibling: () => null
})

function fixture(t) {
  const store = new Map()
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
    getItem: key => store.get(key) ?? null,
    setItem: (key, value) => store.set(key, value)
  } })
  const events = new Map()
  window.runtime = { EventsOn(name, listener) {
    events.set(name, listener)
    return () => events.delete(name)
  } }
  const app = {
    ...workspace.data(), ...workspace.methods,
    state: { config: { autoCapture: { schedule: {}, discord: {} } } }, autoCaptureViews: [{ id: 'front', enabled: true, zoom: 45 }, { id: 'back', enabled: true, zoom: 60 }],
    loadHistory: async () => [], commitConfig() {}, flushConfig: async () => true, showToast() {}
  }
  const calls = []
  api.PreviewCollage = async () => 'preview'
  api.PreviewCollageEdit = async () => ({ preview: 'image', mapping: [], missing: [] })
  api.ClearCollagePreview = async () => calls.push('clear')
  api.StopCollageStream = async () => calls.push('stop')
  api.EndCollageLoop = async () => calls.push('end')
  let component
  const leave = () => { component?.unmount(); component = null }
  const enter = async (request = null) => {
    app.multiCameraRequest = request
    component = renderer.createApp({ ...MultiCameraScreen, render: () => h('section') })
    component.provide('app', app)
    const screen = component.mount({})
    await nextTick()
    return screen
  }
  t.after(leave)
  return { app, calls, enter, events, leave }
}

test('初回は有効な構図を割り当て、撮影・設定保存なしで映像確認と単発撮影を選べる', async t => {
  const { app, enter, calls } = fixture(t)
  app.autoCaptureViews.unshift({ id: 'disabled', enabled: false })
  app.autoCaptureViews.push({ id: 'side', enabled: true })
  const screen = await enter()
  assert.equal(screen.activePreset, 'メイン＋2')
  assert.deepEqual(screen.layout.panels.map(p => p.view), ['front', 'back', 'side'])
  assert.ok(screen.temporary && screen.backupEnabled && screen.canInspect && screen.validSenders)
  assert.equal(screen.timerProblem, '')
  assert.equal(screen.timingExpanded, false)
  assert.equal(screen.customCenters, false)
  assert.equal(screen.opening, false)
  assert.deepEqual(calls, [])
})

test('初回の設定を閉じても、撮影タイミングと単発・定期それぞれの投稿先が分かる', async t => {
  const { app, enter } = fixture(t)
  const config = app.state.config
  config.output = { saveLocal: true, uploadDiscord: true }
  config.discord = { webhookUrl: 'https://example.invalid/secret' }
  config.autoCapture.discord = { enabled: true, includeImages: true, webhookUrl: 'https://example.invalid/secret-two' }
  const screen = await enter()
  assert.match(screen.outputHint, /Discordに投稿（ふだんの投稿先）/)
  assert.match(screen.timerHint, /Discordに投稿（自動撮影用）/)
  assert.doesNotMatch(screen.timerHint + screen.outputHint, /secret/)
  assert.equal(screen.firstShot, '開始時にも撮影。')
  screen.timing.initialDelaySec = 15
  assert.equal(screen.firstShot, '初回は15秒後。')
  screen.timing.captureOnStart = false
  assert.equal(screen.firstShot, '初回は315秒後。')
  screen.mode = '順次撮影'
  assert.match(screen.timerHint, /合成画像のみをDiscordに投稿（自動撮影用）/)
  config.autoCapture.discord.webhookUrl = ''
  config.discord.webhookUrl = ''
  screen.layout.onlyComposite = false
  assert.match(screen.timerHint, /Discordの投稿先が未設定/)
})

test('有効な構図がない場合は無断で有効にせず、次の操作を表示する', async t => {
  const { app, enter } = fixture(t)
  app.autoCaptureViews.forEach(view => { view.enabled = false })
  const screen = await enter()
  assert.equal(screen.canInspect, false)
  assert.match(screen.previewHint, /構図と送信元/)
  assert.ok(screen.layout.panels.every(p => !p.view))
  assert.ok(app.autoCaptureViews.every(v => !v.enabled))
})

test('全枠の中心を一度に戻し、取り消し・やり直し・明示した保存配置の読込ができる', async t => {
  const { enter } = fixture(t)
  const screen = await enter()
  screen.title = '位置付き'
  const [a, b, c] = screen.layout.panels
  Object.assign(a, { target: { x: .18, y: .7 }, zoom: 3 })
  Object.assign(b, { x: .5, y: -.3 })
  c.focusY = -.25
  screen.save()
  const before = JSON.stringify(screen.layout.panels)
  screen.picking = true
  screen.resetCenters()
  assert.equal(screen.customCenters, false)
  assert.equal(screen.picking, false)
  assert.equal(screen.panel.zoom, 3)
  screen.resetCenters()
  assert.equal(screen.undoStack.length, 1)
  screen.travel(true)
  assert.equal(JSON.stringify(screen.layout.panels), before)
  screen.travel(false)
  assert.equal(screen.customCenters, false)
  screen.load({ target: { value: screen.title } })
  assert.equal(JSON.stringify(screen.layout.panels), before)
  screen.use('斜め分割')
  assert.equal(screen.activePreset, '斜め分割')
  assert.equal(screen.customCenters, false)
  screen.travel(true)
  assert.equal(JSON.stringify(screen.layout.panels), before)
  screen.picking = true
  screen.divide(true)
  assert.equal(screen.picking, false)
  assert.equal(screen.activePreset, undefined)
  assert.equal(screen.panel.target, null)
  assert.equal(screen.layout.panels[1].target, null)
  assert.equal(screen.layout.panels[2].x, .5)
  screen.travel(true)
  assert.equal(JSON.stringify(screen.layout.panels), before)
  screen.resetCenter()
  assert.equal(screen.panel.zoom, 1)
  assert.equal(screen.customCenters, true)
})

test('構図の編集中にタブを往復してもプレビューと操作履歴を復元し、別画面での変更を保護する', async t => {
  const { app, enter, leave } = fixture(t)
  const screen = await enter()
  screen.use('2列')
  await screen.editView(0)
  screen.editing.zoom = 41
  assert.equal(app.multiCameraBusy, false)
  leave()
  app.autoCaptureViews[0].zoom = 77
  const resumed = await enter()
  assert.equal(resumed.preview, 'image')
  assert.equal(resumed.editing.zoom, 41)
  assert.equal(resumed.layout.panels.length, 2)
  await resumed.saveView()
  assert.match(resumed.editError, /別の画面/)
  assert.equal(app.autoCaptureViews[0].zoom, 77)
  resumed.closeView()
  resumed.travel(true)
  assert.equal(resumed.layout.panels.length, 3)
})

test('写真と定期撮影から指定した配置を優先し、以前の写真や構図を混ぜない', async t => {
  const { app, enter, leave } = fixture(t)
  const screen = await enter()
  await screen.editView(0)
  leave()
  const photos = await enter({ mode: '画像', files: ['a.jpg', 'b.png'] })
  assert.equal(photos.editing, null)
  assert.deepEqual(photos.layout.panels.map(p => p.file), ['a.jpg', 'b.png'])
  photos.dropFiles(['ignore.json', 'c.webp'])
  assert.equal(photos.panel.file, 'c.webp')
  leave()
  const scheduled = preset('2列')
  scheduled.panels[0].view = 'back'
  scheduled.panels[1].view = 'front'
  app.state.config.scheduledCollage = scheduled
  const camera = await enter({ mode: '順次撮影' })
  assert.deepEqual(camera.layout.panels.map(p => p.view), ['back', 'front'])
  assert.ok(camera.layout.panels.every(p => !p.file))
  camera.panel.view = 'front'
  assert.equal(scheduled.panels[0].view, 'back')
  await camera.schedule(true)
  assert.equal(camera.error, '')
  assert.equal(app.state.config.scheduledCollage.panels[0].view, 'front')
  await camera.schedule(false)
  assert.equal(app.state.config.scheduledCollage, null)
})

test('撮影中だけ画面切り替えを止め、タブを離れたら配信、監視、退避通知を片付ける', async t => {
  const { app, calls, enter, events, leave } = fixture(t)
  const screen = await enter()
  const frame = Promise.withResolvers()
  api.CaptureTemporaryDolly = () => frame.promise
  const pending = screen.inspect()
  assert.equal(app.multiCameraBusy, true)
  frame.resolve({ differenceMs: 50, backup: 'path.json' })
  await pending
  assert.equal(app.multiCameraBusy, false)
  events.get('collage:parking')('退避を確認')
  const streamFrame = Promise.withResolvers()
  api.SpoutCollage = () => streamFrame.promise
  screen.session.monitor = { ready: true }
  const stream = screen.stream()
  leave()
  assert.equal(events.size, 0)
  streamFrame.resolve({ preview: 'late' })
  await stream
  assert.deepEqual(calls, ['end', 'stop', 'clear'])
  const resumed = await enter()
  assert.equal(resumed.live, false)
  assert.equal(resumed.parkingFeedback, '退避を確認')
  assert.equal(resumed.setup.backup, 'path.json')
  assert.equal(resumed.preview, 'image')
})

test('固定Dollyの間隔・配置・開始をまとめて確定し、撮影時の設定を編集から切り離す', async t => {
  const { app, enter, leave } = fixture(t)
  app.autoCaptureViews.push({ id: 'diagonal', enabled: true, coordinateSpace: 'player_local',
    pose: { position: { x: 2 }, rotation: { y: 45 } } })
  app.state.config.autoCapture.schedule = { enabled: false, captureIntervalSec: 180, maxBatches: 8 }
  let saves = 0
  app.flushConfig = async () => { saves++; return true }
  const screen = await enter()
  screen.use('2列')
  screen.panel.file = 'old.png'
  screen.panel.sender = 'input'
  screen.panel.view = screen.oppositeID
  screen.panel.target = { x: 0.3, y: 0.4 }
  screen.fast = true
  screen.nativeLocal = true
  screen.recoverDark = false
  screen.timing = { captureIntervalSec: 10, captureOnStart: false, initialDelaySec: 5 }
  assert.equal(app.state.config.autoCapture.schedule.captureIntervalSec, 180)
  await screen.schedule(true, true)
  const { autoCapture, scheduledCollage, scheduledSpout } = app.state.config
  assert.equal(screen.error, '')
  assert.equal(saves, 1)
  assert.deepEqual(autoCapture.schedule, { ...screen.timing, enabled: true, maxBatches: 8 })
  assert.equal(scheduledSpout.mode, 'dolly')
  assert.ok(scheduledSpout.fast && scheduledSpout.nativeLocal && !scheduledSpout.skipBackup)
  assert.equal(scheduledSpout.opposite.pose.position.x, -2)
  assert.ok(scheduledCollage.onlyComposite && scheduledCollage.keepDollyPose)
  assert.ok(scheduledCollage.panels.every(p => !p.sender && !p.file))
  screen.panel.target.x = 0.9
  screen.timing.captureIntervalSec = 75
  screen.use('4列')
  assert.equal(scheduledCollage.panels[0].target.x, 0.3)
  assert.equal(scheduledCollage.panels.length, 2)
  assert.equal(autoCapture.schedule.captureIntervalSec, 10)
  leave()
  const scheduled = await enter({ mode: '定期撮影' })
  assert.equal(scheduled.mode, 'Spout')
  assert.equal(scheduled.layout.panels.length, 2)
  assert.ok(scheduled.fast && scheduled.temporary && scheduled.nativeLocal && !scheduled.recoverDark)
  assert.equal(scheduled.timing.captureIntervalSec, 10)
  assert.equal(scheduled.timing.captureOnStart, false)
  assert.equal(scheduled.opposite.pose.position.x, -2)
  assert.ok(!scheduled.autoOpen && !scheduled.autoPrepare)
})

test('一覧にない送信元も指定名で映像確認でき、全枠の受信成功時だけ出力できる', async t => {
  const { app, enter } = fixture(t)
  const layout = preset('2列')
  layout.panels.forEach((p, i) => { p.view = ''; p.sender = 'Camera' + i })
  Object.assign(app.state.config, { scheduledCollage: layout, scheduledSpout: { mode: 'senders' } })
  const requested = []
  api.ListSpoutSenders = async () => ({ senders: [{ name: 'Other' }] })
  api.PreviewSpoutCollage = async layout => {
    requested.push(layout.panels.map(p => p.sender))
    if (requested.length === 1) throw Error('Camera1 の新しいフレームを受信できません')
    return { preview: 'camera-preview', differenceMs: 12 }
  }
  t.after(() => { delete api.PreviewSpoutCollage; delete api.ListSpoutSenders })
  const screen = await enter({ mode: '定期撮影' })
  assert.equal(screen.canInspect, true)
  assert.equal(screen.validSenders, false)
  await screen.inspect()
  assert.match(screen.error, /Camera1/)
  assert.equal(screen.validSenders, false)
  assert.deepEqual(screen.senders, ['Other'])
  assert.equal(await screen.inspect(), true)
  assert.equal(screen.validSenders, true)
  assert.deepEqual(requested, [['Camera0', 'Camera1'], ['Camera0', 'Camera1']])
  assert.deepEqual(screen.senders, ['Other', 'Camera0', 'Camera1'])
  assert.equal(app.state.config.autoCapture.schedule.enabled, undefined)
  screen.panel.sender = ''
  assert.equal(screen.canInspect, false)
  screen.panel.sender = 'Camera2'
  screen.manual = false
  assert.equal(screen.canInspect, false)
  screen.manual = true
  screen.temporary = true
  assert.equal(screen.canInspect, false)
})

test('送信元指定では配信名だけを保持し、停止時はタイマーの設定と配置を残す', async t => {
  const { app, enter, leave } = fixture(t)
  const screen = await enter()
  screen.use('2列')
  screen.temporary = false
  screen.manual = true
  screen.layout.panels.forEach((p, i) => { p.file = 'unused.png'; p.sender = 'Camera' + i })
  await screen.schedule(true, true)
  const config = app.state.config
  assert.equal(screen.error, '')
  assert.deepEqual(config.scheduledSpout, { mode: 'senders' })
  assert.deepEqual(config.scheduledCollage.panels.map(p => p.sender), ['Camera0', 'Camera1'])
  assert.ok(config.scheduledCollage.panels.every(p => !p.view && !p.file))
  leave()
  const reopened = await enter({ mode: '定期撮影' })
  assert.equal(reopened.mode, 'Spout')
  assert.ok(!reopened.temporary && reopened.manual)
  assert.equal(reopened.panel.sender, 'Camera0')
  app.autoCaptureSettings = config.autoCapture
  app.logUserAction = () => {}
  reopened.panel.sender = ''
  reopened.timing.captureIntervalSec = ''
  await reopened.stopTimer()
  assert.equal(config.autoCapture.schedule.enabled, false)
  assert.equal(config.autoCapture.schedule.captureIntervalSec, 300)
  assert.equal(config.scheduledCollage.panels[0].sender, 'Camera0')
  await reopened.schedule(false)
  assert.equal(config.scheduledSpout, null)
  assert.equal(config.scheduledCollage, null)
})

test('不正な間隔・未指定の枠・非対応の割り当てでは開始せず、タブ移動で下書きを保持する', async t => {
  const { app, enter, leave } = fixture(t)
  const screen = await enter()
  for (const seconds of ['', 9, 10.5, 86401]) {
    screen.timing.captureIntervalSec = seconds
    await screen.schedule(true, true)
    assert.match(screen.error, /10〜86400/)
  }
  screen.timing.captureIntervalSec = 86400
  screen.timing.initialDelaySec = -1
  await screen.schedule(true, true)
  assert.match(screen.error, /待ち時間/)
  screen.timing.initialDelaySec = 3
  screen.panel.view = ''
  await nextTick()
  assert.match(screen.timerProblem, /構図/)
  await screen.schedule(true, true)
  assert.match(screen.error, /構図/)
  screen.temporary = false
  screen.manual = true
  await screen.schedule(true, true)
  assert.match(screen.error, /送信元/)
  assert.ok(!app.state.config.autoCapture.schedule.enabled)
  assert.equal(app.state.config.scheduledCollage, undefined)
  leave()
  const returned = await enter()
  assert.equal(returned.timing.captureIntervalSec, 86400)
  leave()
  app.state.config.autoCapture.schedule.captureIntervalSec = 60
  assert.equal((await enter()).timing.captureIntervalSec, 60)
})

test('投稿確認中に定期撮影の結果を受け取っても、取り消した設定を次回の比較に使わない', async t => {
  const { app } = fixture(t)
  app.state.config = { autoCapture: { schedule: { enabled: true }, discord: { enabled: true, includeImages: true } } }
  app.rememberAppliedConfig()
  const before = app.savedConfigJSON
  let confirmations = 0
  app.confirmPosting = async changes => {
    confirmations++
    assert.equal(changes[0].id, 'autoCapture')
    const previous = app.state
    app.state = { ...previous, results: [{ kind: 'autoCapture' }] }
    workspace.watch.state.call(app, app.state, previous)
    return false
  }
  for (let i = 0; i < 2; i++) {
    app.state.config.scheduledCollage = preset('2列')
    app.state.config.scheduledSpout = { mode: 'dolly' }
    app.configDirty = true
    assert.equal(await app.applyConfigChanges(), false)
    assert.equal(app.savedConfigJSON, before)
    assert.equal(JSON.stringify(app.state.config), before)
  }
  assert.equal(confirmations, 2)
})

test('自動プレビューを設定済みでも定期撮影中はタブ再表示で撮影を追加しない', async t => {
  const { app, enter, leave } = fixture(t)
  const screen = await enter()
  screen.autoOpen = true
  await screen.schedule(true, true)
  assert.ok(app.state.config.autoCapture.schedule.enabled)
  leave()
  const resumed = await enter()
  assert.ok(resumed.timerRunning && resumed.autoOpen)
  assert.equal(resumed.opening, false)
  assert.equal(resumed.pending, false)
  assert.equal(resumed.session.openingTimer, undefined)
})

test('前回の位置でDollyを準備し、同じ保持値による再起動はしない', async t => {
  const pose = { position: { x: 1, y: 2, z: 3 }, rotation: { x: 0, y: 30, z: 0 } }
  api.GetLatestPlayerLocalBasis = async () => ({
    source: 'avatar_osc', fresh: false, status: 'last_known', updatedAt: '2026-01-01T00:00:00Z', pose
  })
  t.after(() => { delete api.GetLatestPlayerLocalBasis })
  const prepared = []
  const ctx = {
    session: {}, mode: 'Spout', autoPrepare: true, dollyReady: true, follow: true,
    views: [{ id: 'front', coordinateSpace: 'player_local' }], layout: { panels: [{ view: 'front' }] },
    cancelPreparation() {}, prepareDolly(...args) { prepared.push(args) }
  }
  let run
  t.mock.method(globalThis, 'setTimeout', fn => { run = fn; return 1 })
  MultiCameraScreen.methods.queuePreparation.call(ctx)
  await run()
  assert.equal(prepared.length, 1)
  assert.equal(ctx.pending, false)
  ctx.session.monitor = { basis: pose, motion: { pose, since: 0 } }
  assert.equal(await MultiCameraScreen.methods.checkFollow.call(ctx, ctx.session.monitor), false)
  assert.equal(ctx.session.monitor.motion, null)
  assert.match(ctx.followStatus, /前回の位置/)
  assert.equal(prepared.length, 1)
})

test('共通の出力上限を変えた後は復元、履歴、保存レイアウトでも現在の上限を使う', async t => {
  const { app, enter, leave } = fixture(t)
  app.state.config.image = { maxWidth: 1920, maxHeight: 1080 }
  const screen = await enter()
  assert.equal(screen.layout.width, 1920)
  screen.title = '横長'
  screen.save()
  screen.setShape('9:16')
  assert.equal(screen.layout.height, 1080)
  leave()
  app.state.config.image = { maxWidth: 1280, maxHeight: 720 }
  const next = await enter()
  assert.equal(next.layout.width, 405)
  next.travel(true)
  assert.equal(next.layout.width, 1280)
  next.travel(false)
  assert.equal(next.layout.width, 405)
  next.load({ target: { value: '横長' } })
  assert.equal(next.layout.width, 1280)
  assert.equal(next.layout.height, 720)
})
