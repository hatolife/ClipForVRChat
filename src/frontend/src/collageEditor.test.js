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
    state: { config: {} }, autoCaptureViews: [{ id: 'front', enabled: true, zoom: 45 }, { id: 'back', enabled: true, zoom: 60 }],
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
