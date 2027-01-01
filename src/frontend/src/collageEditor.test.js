import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createRenderer, createSSRApp, h, nextTick, reactive } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { AppIcon } from './icons.js'
import { preset } from './collageModel.js'
import { CaptureProgress } from './captureProgress.js'

// Vueのマウント、監視、破棄を実行する。画面の描画とWails呼び出しはテスト内に閉じる。
const api = {}
globalThis.window = new EventTarget()
window.go = { main: { App: api } }
const { MultiCameraScreen } = await import('./collageEditor.js')
const { CaptureSchedule } = await import('./captureSchedule.js')
const { AutomationPanel } = await import('./automationPanel.js')
const { workspace } = await import('./workspace.js')
const renderer = createRenderer({
  createElement: () => ({}), insert() {}, remove() {}, parentNode: () => null, nextSibling: () => null
})

test('共通の予定が届いた瞬間からの残り時間を表示し、片方の追加でずれない', async t => {
  const app = reactive({ captureStatus: null, multiCaptureStatus: null })
  let clock = Date.parse('2027-01-01T00:00:00Z')
  t.mock.method(Date, 'now', () => clock)
  const component = renderer.createApp({ ...CaptureProgress, render: () => h('div') }, { shared: true })
  component.provide('app', app)
  window.setInterval = () => 1
  window.clearInterval = () => {}
  const row = component.mount({})
  t.after(() => { component.unmount(); delete window.setInterval; delete window.clearInterval })
  clock += 450
  app.multiCaptureStatus = { phase: 'waiting', enabled: true, nextAt: new Date(clock + 300000).toISOString(), intervalSec: 300 }
  await nextTick()
  assert.equal(row.summary.text, '5:00')
  app.captureStatus = { ...app.multiCaptureStatus }
  await nextTick()
  assert.equal(row.summary.text, '5:00')
  app.captureStatus.phase = 'queued'
  app.multiCaptureStatus.phase = 'capturing'
  await nextTick()
  assert.equal(row.summary.text, '撮影中')
  app.multiCaptureStatus.enabled = false
  await nextTick()
  assert.equal(row.summary.text, '順番待ち')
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
    state: reactive({ config: { autoCapture: { schedule: {}, discord: {} }, multiCamera: { schedule: {}, actions: {} } } }), autoCaptureViews: [{ id: 'front', enabled: true, zoom: 45 }, { id: 'back', enabled: true, zoom: 60 }],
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
  const mount = async (view, props = {}) => {
    component = renderer.createApp({ ...view, render: () => h('section') }, props)
    component.provide('app', app)
    const screen = component.mount({})
    await nextTick()
    return screen
  }
  const enter = async (request = null) => {
    leave()
    app.multiCameraRequest = request
    return mount(MultiCameraScreen)
  }
  const automation = async (fromEditor = true) => {
    leave()
    app.scheduleFromEditor = fromEditor
    return mount(CaptureSchedule)
  }
  t.after(leave)
  return { app, calls, enter, automation, events, leave }
}

test('初回は有効な構図を割り当て、撮影・設定保存なしで映像確認と単発撮影を選べる', async t => {
  const { app, enter, calls } = fixture(t)
  app.autoCaptureViews.unshift({ id: 'disabled', enabled: false })
  app.autoCaptureViews.push({ id: 'side', enabled: true })
  const screen = await enter()
  assert.equal(screen.activePreset, 'メイン＋2')
  assert.deepEqual(screen.layout.panels.map(p => p.view), ['front', 'back', 'side'])
  assert.ok(screen.temporary && screen.backupEnabled && screen.canInspect && screen.validSenders)
  assert.doesNotMatch(MultiCameraScreen.template, /撮影間隔（秒）|定期撮影を開始|aria-label="解像度"|従来/)
  assert.equal(screen.customCenters, false)
  assert.equal(screen.opening, false)
  assert.deepEqual(calls, [])
})

test('初回の設定を閉じても、撮影タイミングと単発・定期それぞれの投稿先が分かる', async t => {
  const { app, automation, enter } = fixture(t)
  const config = app.state.config
  config.output = { saveLocal: true, uploadDiscord: true }
  config.discord = { webhookUrl: 'https://example.invalid/secret' }
  config.autoCapture.discord = { enabled: true, includeImages: true, webhookUrl: 'https://example.invalid/secret-two' }
  config.autoCapture.similarity = reactive({ mode: 'all' })
  config.multiCamera.uploadDiscord = true
  const screen = await enter()
  assert.match(screen.outputHint, /Discordに投稿（ふだんの投稿先）/)
  const timer = await automation(false)
  assert.equal(timer.timerProblem, '')
  assert.equal(timer.timingExpanded, false)
  assert.match(timer.timerHint, /Discordに投稿（自動撮影用）/)
  assert.match(timer.timerHint, /似た写真は保存・投稿を省きます/)
  assert.doesNotMatch(screen.outputHint, /似た写真/)
  assert.match(MultiCameraScreen.computed.outputHint.call({ app, sequential: true, mode: '順次撮影' }), /「カメラの定期撮影」/)
  assert.doesNotMatch(timer.timerHint + screen.outputHint, /secret/)
  assert.equal(timer.firstShot, '開始時にも撮影。')
  timer.timing.initialDelaySec = 15
  assert.equal(timer.firstShot, '初回は15秒後。')
  timer.timing.captureOnStart = false
  assert.equal(timer.firstShot, '初回は315秒後。')
  timer.draft.mode = '順次撮影'
  assert.match(timer.timerHint, /合成画像のみをDiscordに投稿（自動撮影用）/)
  assert.match(timer.timerHint, /似た写真は保存・投稿を省きます/)
  config.autoCapture.similarity.mode = 'discord'
  assert.match(timer.timerHint, /似た写真は投稿だけ省きます/)
  config.autoCapture.similarity.mode = 'off'
  assert.doesNotMatch(timer.timerHint, /似た写真/)
  config.autoCapture.discord.enabled = false
  assert.match(timer.timerHint, /Discordに投稿/)
  config.autoCapture.similarity.mode = 'all'
  assert.match(timer.timerHint, /似た写真は保存・投稿を省きます/)
  timer.choose('draft')
  config.autoCapture.discord.webhookUrl = ''
  config.discord.webhookUrl = ''
  timer.draft.layout.onlyComposite = false
  assert.match(timer.timerHint, /Discordの投稿先が未設定/)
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
  const { app, automation, enter, leave } = fixture(t)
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
  const timer = await automation()
  await timer.apply()
  assert.equal(timer.error, '')
  assert.equal(app.state.config.scheduledCollage.panels[0].view, 'front')
  const normal = await automation(false)
  await normal.apply()
  assert.equal(app.state.config.scheduledCollage.panels[0].view, 'front')
  assert.equal(app.state.config.scheduledCollage.panels[1].view, 'front')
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
  const { app, automation, enter, leave } = fixture(t)
  app.autoCaptureViews.push({ id: 'diagonal', enabled: true, coordinateSpace: 'player_local',
    pose: { position: { x: 2 }, rotation: { y: 45 } } })
  app.state.config.multiCamera.schedule = { enabled: false, captureIntervalSec: 180, maxBatches: 8 }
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
  const timer = await automation()
  timer.timing = { captureIntervalSec: 10, captureOnStart: false, initialDelaySec: 5 }
  assert.equal(app.state.config.multiCamera.schedule.captureIntervalSec, 180)
  await timer.apply('multi')
  const { multiCamera, scheduledCollage, scheduledSpout } = app.state.config
  assert.equal(timer.error, '')
  assert.equal(saves, 1)
  assert.deepEqual(multiCamera.schedule, { ...timer.timing, enabled: true, maxBatches: 8 })
  assert.equal(scheduledSpout.mode, 'dolly')
  assert.ok(scheduledSpout.fast && scheduledSpout.nativeLocal && !scheduledSpout.skipBackup)
  assert.equal(scheduledSpout.opposite.pose.position.x, -2)
  assert.ok(scheduledCollage.onlyComposite && scheduledCollage.keepDollyPose)
  assert.ok(scheduledCollage.panels.every(p => !p.sender && !p.file))
  timer.draft.layout.panels[0].target.x = 0.9
  timer.timing.captureIntervalSec = 75
  const next = await enter()
  next.use('4列')
  assert.equal(scheduledCollage.panels[0].target.x, 0.3)
  assert.equal(scheduledCollage.panels.length, 2)
  assert.equal(multiCamera.schedule.captureIntervalSec, 10)
  leave()
  const scheduled = await enter({ mode: '定期撮影' })
  assert.equal(scheduled.mode, 'Spout')
  assert.equal(scheduled.layout.panels.length, 2)
  assert.ok(scheduled.fast && scheduled.temporary && scheduled.nativeLocal && !scheduled.recoverDark)
  assert.equal(multiCamera.schedule.captureIntervalSec, 10)
  assert.equal(multiCamera.schedule.captureOnStart, false)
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
  assert.equal(app.state.config.multiCamera.schedule.enabled, undefined)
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
  const { app, automation, enter, leave } = fixture(t)
  const screen = await enter()
  screen.use('2列')
  screen.temporary = false
  screen.manual = true
  screen.layout.panels.forEach((p, i) => { p.file = 'unused.png'; p.sender = 'Camera' + i })
  const timer = await automation()
  await timer.apply('multi')
  const config = app.state.config
  assert.equal(timer.error, '')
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
  const next = await automation()
  next.timing.captureIntervalSec = ''
  await next.stop('multi')
  assert.equal(config.multiCamera.schedule.enabled, false)
  assert.equal(config.multiCamera.schedule.captureIntervalSec, 300)
  assert.equal(config.scheduledCollage.panels[0].sender, 'Camera0')
  next.timing.captureIntervalSec = 300
  const camera = await automation(false)
  await camera.apply('camera')
  assert.equal(config.autoCapture.schedule.enabled, true)
  assert.equal(config.multiCamera.schedule.enabled, false)
  assert.equal(config.scheduledSpout.mode, 'senders')
  assert.equal(config.scheduledCollage.panels[0].sender, 'Camera0')
  app.ask = async () => true
  await (await automation(false)).forgetLayout()
  assert.equal(config.scheduledCollage, null)
  assert.equal(config.autoCapture.schedule.enabled, true)
})

test('不正な間隔・未指定の枠・非対応の割り当てでは開始せず、タブ移動で下書きを保持する', async t => {
  const { app, automation, enter, leave } = fixture(t)
  await enter()
  const screen = await automation()
  for (const seconds of ['', 9, 10.5, 86401]) {
    screen.timing.captureIntervalSec = seconds
    await screen.apply('multi')
    assert.match(screen.error, /10〜86400/)
  }
  screen.timing.captureIntervalSec = 86400
  screen.timing.initialDelaySec = -1
  await screen.apply('multi')
  assert.match(screen.error, /待ち時間/)
  screen.timing.initialDelaySec = 3
  screen.draft.layout.panels[0].view = ''
  await nextTick()
  assert.match(screen.timerProblem, /構図/)
  await screen.apply('multi')
  assert.match(screen.error, /構図/)
  screen.draft.temporary = false
  screen.draft.manual = true
  await screen.apply('multi')
  assert.match(screen.error, /送信元/)
  assert.ok(!app.state.config.multiCamera.schedule.enabled)
  assert.equal(app.state.config.scheduledCollage, undefined)
  leave()
  const returned = await automation(false)
  assert.equal(returned.timing.captureIntervalSec, 86400)
  leave()
  app.state.config.autoCapture.schedule.captureIntervalSec = 60
  assert.equal((await automation(false)).timing.captureIntervalSec, 60)
})

test('投稿確認中に定期撮影の結果を受け取っても、取り消した設定を次回の比較に使わない', async t => {
  const { app } = fixture(t)
  app.state.config = { autoCapture: { schedule: { enabled: true }, discord: { enabled: true, includeImages: true } }, multiCamera: { schedule: { enabled: true }, uploadDiscord: true } }
  app.rememberAppliedConfig()
  const before = app.savedConfigJSON
  let confirmations = 0
  app.confirmPosting = async changes => {
    confirmations++
    assert.equal(changes[0].id, 'multiCamera')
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
  const { app, automation, enter, leave } = fixture(t)
  const screen = await enter()
  screen.autoOpen = true
  const timer = await automation()
  await timer.apply('multi')
  assert.ok(app.state.config.multiCamera.schedule.enabled)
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

test('自動化では投稿先の変更を取り消すと配置もタイマーも元に戻る。撮影開始は同時に1回だけ', async t => {
  const { app, enter, automation } = fixture(t)
  const config = app.state.config
  config.multiCamera.schedule = { enabled: false, captureIntervalSec: 180 }
  config.autoCapture.discord = { enabled: true, includeImages: true }
  config.multiCamera.uploadDiscord = true
  config.discord = { webhookUrl: 'https://example.invalid/test' }
  const screen = await enter()
  screen.use('2列')
  const targets = []
  app.navigateTo = view => targets.push(view)
  screen.openSchedule()
  assert.deepEqual(targets, ['automation'])
  assert.equal(app.scheduleFromEditor, true)
  const timer = await automation(app.scheduleFromEditor)
  assert.ok(timer.timingExpanded)
  assert.equal(timer.source, 'draft')
  assert.equal(app.scheduleFromEditor, false)
  timer.timing.captureIntervalSec = 15
  app.rememberAppliedConfig()
  let accepted = false, saves = 0
  const saved = app.savedConfigJSON
  app.commitConfig = () => { app.configDirty = true }
  app.flushConfig = () => app.applyConfigChanges()
  app.confirmPosting = async changes => {
    assert.match(changes[0].detail, /固定Dolly/)
    return accepted
  }
  api.ApplyConfig = async config => { saves++; return config }
  t.after(() => { delete api.ApplyConfig })
  await timer.apply('multi')
  assert.equal(app.savedConfigJSON, saved)
  assert.equal(JSON.stringify(app.state.config), saved)
  assert.equal(saves, 0)
  assert.equal(app.multiCameraBusy, false)
  assert.equal(timer.source, 'draft')
  accepted = true
  await Promise.all([timer.apply('multi'), timer.apply('multi')])
  assert.equal(saves, 1)
  assert.equal(app.state.config.scheduledCollage.panels.length, 2)
  assert.equal(app.state.config.multiCamera.schedule.captureIntervalSec, 15)
  assert.equal(app.state.config.multiCamera.schedule.enabled, true)
})

test('適用中の配置と編集中の配置を区別し、上限の変更だけで構図を置き換えない', async t => {
  const { app, enter, automation } = fixture(t)
  const config = app.state.config
  config.image = { maxWidth: 1920, maxHeight: 1080 }
  const screen = await enter()
  screen.use('2列')
  await (await automation()).apply('multi')
  const next = await enter()
  next.use('田の字')
  const timer = await automation(false)
  assert.equal(timer.source, 'applied')
  assert.equal(timer.editor.layout.panels.length, 2)
  timer.timing.captureIntervalSec = 90
  await timer.apply()
  assert.equal(config.multiCamera.schedule.enabled, true)
  assert.equal(config.scheduledCollage.panels.length, 2)
  timer.choose('draft')
  assert.equal(timer.editor.layout.panels.length, 4)
  AutomationPanel.methods.setValue.call({ config, commit() {} }, 'image.maxWidth', 1280)
  assert.equal(config.scheduledCollage.panels.length, 2)
  assert.equal(config.scheduledCollage.width, 1280)
  assert.equal(config.scheduledCollage.height, 720)
  await timer.apply()
  assert.equal(config.scheduledCollage.panels.length, 4)
  assert.equal(config.scheduledCollage.width, 1280)
  assert.equal(config.scheduledCollage.height, 720)
  assert.equal(config.multiCamera.schedule.enabled, true)
  const camera = await automation(false)
  camera.timing.captureIntervalSec = 130
  await camera.apply('camera')
  assert.equal(config.autoCapture.schedule.enabled, true)
  assert.equal(config.autoCapture.schedule.captureIntervalSec, 90)
  assert.equal(camera.timing.captureIntervalSec, 130)
  await camera.apply()
  assert.equal(config.autoCapture.schedule.captureIntervalSec, 130)
  assert.equal(config.scheduledCollage.panels.length, 4)
  assert.equal(config.scheduledSpout.mode, 'dolly')
  assert.equal(config.multiCamera.schedule.enabled, true)
  assert.equal(config.multiCamera.schedule.captureIntervalSec, 130)
})

test('自動化から初めてマルチカメラを選べる。画像モードの素材は次の撮影に引き継がない', async t => {
  const { app, enter, automation, calls } = fixture(t)
  const timer = await automation(false)
  assert.equal(timer.source, 'draft')
  timer.choose('draft')
  assert.equal(timer.timerProblem, '')
  assert.ok(timer.editor.temporary)
  assert.equal(timer.editor.layout.panels.length, 3)
  assert.deepEqual(calls, [])
  await enter({ mode: '画像', files: ['a.jpg', 'b.jpg'] })
  const next = await automation(false)
  next.choose('draft')
  await next.apply()
  assert.equal(app.state.config.scheduledCollage.panels.length, 3)
  assert.ok(app.state.config.scheduledCollage.panels.every(p => !p.file))
  assert.equal(Boolean(app.state.config.multiCamera.schedule.enabled), false)
})

test('編集途中の構図を適用せず、保存済み設定の復元と不正なレイアウトでの中止ができる', async t => {
  const { app, enter, automation } = fixture(t)
  const screen = await enter()
  await screen.editView(0)
  const timer = await automation()
  await timer.apply('multi')
  assert.match(timer.error, /編集中/)
  assert.equal(app.state.config.scheduledCollage, undefined)
  const next = await enter()
  next.closeView()
  const test = await automation()
  api.PreviewCollage = async () => { throw Error('境界線が枠を隠しています') }
  await test.apply('multi')
  assert.match(test.error, /境界線/)
  assert.equal(app.multiCameraBusy, false)
  assert.equal(app.state.config.scheduledCollage, undefined)
  assert.equal(Boolean(app.state.config.multiCamera.schedule.enabled), false)
})

test('定期撮影のスイッチは画像の表に各1つだけ。時刻と撮影結果は表の下にまとめる', async t => {
  const { app, automation } = fixture(t)
  app.webhookMissingSources = []
  app.captureTarget = '2構図'
  app.multiCaptureTarget = '固定Dolly（3視点）'
  app.state.config.image = { maxWidth: 2048, maxHeight: 2048 }
  app.state.config.autoCapture.output = {}
  const clock = await automation(false)
  await clock.apply('both')
  app.captureStatus = { enabled: true, phase: 'waiting', lastNotice: '似た写真を省きました' }
  app.multiCaptureStatus = { enabled: true, phase: 'waiting', lastError: '送信元が見つかりません' }
  const render = async () => {
    const panel = createSSRApp(AutomationPanel)
    panel.provide('app', app)
    panel.component('app-icon', AppIcon)
    panel.component('capture-progress', CaptureProgress)
    return renderToString(panel)
  }
  const html = await render()
  const table = html.match(/<table .*?<\/table>/s)[0]
  assert.equal((html.match(/class="switch"/g) || []).length, 4)
  for (const label of ['カメラの定期撮影', 'マルチカメラの定期撮影']) {
    const inputs = html.match(new RegExp('<input [^>]*aria-label="' + label + '"[^>]*>', 'g'))
    assert.equal(inputs.length, 1)
    assert.ok(table.includes(inputs[0]) && inputs[0].includes('checked'))
  }
  assert.match(table, /構図を編集/)
  assert.match(table, /配置を編集/)
  assert.doesNotMatch(html, /上の「定期撮影」|両方を開始|両方を停止|初回待機/)
  assert.equal((html.match(/aria-label="撮影間隔（秒）"/g) || []).length, 1)
  assert.equal((html.match(/class="capture-progress/g) || []).length, 1)
  assert.match(html, /似た写真を省きました/)
  assert.match(html, /送信元が見つかりません/)
  app.isSettings = true
  const settings = await render()
  assert.doesNotMatch(settings, /撮影間隔（秒）|構図を編集|配置を編集/)
  assert.match(settings, /5分ごと、2構図/)
})

test('表のスイッチで4通りの選択を確定し、撮影を止めても投稿や画像処理の指定を保持する', async t => {
  const { app, automation } = fixture(t)
  const config = app.state.config
  config.multiCamera.uploadDiscord = true
  config.autoCapture.discord = { enabled: true, includeImages: true }
  config.automation = { autoCapture: { resize: true, copyUrl: false, detectQr: true } }
  config.multiCamera.actions = { resize: false, copyUrl: true, detectQr: false }
  const actions = () => JSON.stringify([config.automation, config.autoCapture.discord, config.multiCamera.actions, config.multiCamera.uploadDiscord])
  const before = actions()
  const schedule = await automation(false)
  const panel = { ...AutomationPanel.methods, config, app, $refs: { schedule } }
  const change = async (id, camera, multi) => {
    const event = { currentTarget: { checked: !panel.enabled({ id }) } }
    await panel.toggleSource({ id }, event)
    assert.equal(schedule.camera, camera)
    assert.equal(schedule.multi, multi)
    assert.equal(actions(), before)
  }
  await change('multiCamera', false, true)
  await change('autoCapture', true, true)
  await change('multiCamera', true, false)
  await change('autoCapture', false, false)
  assert.equal(config.scheduledCollage.panels.length, 3)
  assert.equal(config.autoCapture.schedule.captureIntervalSec, 300)
})

test('画像の表から選択した配置で撮影を開始し、間隔が不正でも停止できる', async t => {
  const { app, enter, automation } = fixture(t)
  const screen = await enter()
  screen.use('2列')
  const timer = await automation()
  const source = { id: 'multiCamera' }
  const panel = { ...AutomationPanel.methods, app, config: app.state.config, $refs: { schedule: timer } }
  app.multiCaptureTarget = '配置は未保存'
  assert.equal(panel.detail(source), app.multiCaptureTarget)
  let focused = false
  timer.focusProblem = () => { focused = true }
  timer.timing.captureIntervalSec = 2
  const event = { currentTarget: { checked: true } }
  panel.toggleSource(source, event)
  assert.equal(event.currentTarget.checked, false)
  assert.equal(focused, true)
  assert.ok(!timer.running)
  timer.timing.captureIntervalSec = 45
  await panel.toggleSource(source, event)
  assert.ok(timer.running)
  assert.equal(panel.config.scheduledCollage.panels.length, 2)
  assert.equal(panel.config.scheduledSpout.mode, 'dolly')
  assert.equal(timer.schedule.captureIntervalSec, 45)
  app.autoCaptureSettings = panel.config.autoCapture
  app.logUserAction = () => {}
  timer.timing.captureIntervalSec = 1
  await panel.toggleSource(source, event)
  assert.equal(event.currentTarget.checked, true)
  assert.ok(!timer.running)
  assert.equal(timer.schedule.captureIntervalSec, 45)
})

test('共通の撮影間隔と両方の開始を一度に確定し、キャンセルでは片方も開始しない', async t => {
  const { app, automation } = fixture(t)
  const cfg = app.state.config
  cfg.autoCapture.schedule = { enabled: false, captureIntervalSec: 300 }
  cfg.multiCamera.schedule = { enabled: false, captureIntervalSec: 300 }
  cfg.autoCapture.discord = { enabled: true, includeImages: true }
  cfg.multiCamera.uploadDiscord = true
  cfg.discord = { webhookUrl: 'https://example.invalid/test' }
  const clock = await automation(false)
  clock.timing = { captureIntervalSec: 60, initialDelaySec: 4, captureOnStart: true }
  app.rememberAppliedConfig()
  app.commitConfig = () => { app.configDirty = true }
  app.flushConfig = () => app.applyConfigChanges()
  const asks = [], saves = []
  app.confirmPosting = async changes => {
    asks.push(changes.map(c => c.id))
    return asks.length > 1
  }
  api.ApplyConfig = async config => { saves.push(config); return config }
  t.after(() => { delete api.ApplyConfig })
  await clock.apply('both')
  assert.equal(saves.length, 0)
  assert.equal(clock.running, false)
  assert.equal(app.state.config.scheduledCollage, undefined)
  assert.equal(clock.timing.captureIntervalSec, 60)
  await Promise.all([clock.apply('both'), clock.apply('both')])
  assert.deepEqual(asks, [['autoCapture', 'multiCamera'], ['autoCapture', 'multiCamera']])
  assert.equal(saves.length, 1)
  const saved = saves[0]
  assert.deepEqual(saved.autoCapture.schedule, { ...clock.timing, enabled: true })
  assert.deepEqual(saved.multiCamera.schedule, saved.autoCapture.schedule)
  assert.equal(saved.scheduledCollage.panels.length, 3)
  assert.ok(clock.camera && clock.multi)
  clock.timing.captureIntervalSec = 0
  await clock.stop()
  assert.equal(saves.length, 2)
  assert.equal(clock.running, false)
  assert.equal(saves[1].multiCamera.schedule.captureIntervalSec, 60)
  assert.equal(saves[1].autoCapture.schedule.captureIntervalSec, 60)
})

test('マルチカメラの編集に問題があってもカメラだけを開始できる', async t => {
  const { app, automation } = fixture(t)
  const clock = await automation()
  clock.draft.editing = true
  await clock.apply('both')
  assert.match(clock.error, /編集中/)
  assert.ok(!clock.running)
  await clock.toggle('camera')
  assert.ok(clock.camera && !clock.multi)
  assert.equal(app.state.config.scheduledCollage, undefined)
  await clock.toggle('camera')
  assert.ok(!clock.running)
})
