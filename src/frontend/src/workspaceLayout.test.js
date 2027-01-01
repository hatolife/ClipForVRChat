import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createSSRApp } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { AppNavigation } from './appNavigation.js'
import { CameraScreen } from './cameraScreen.js'
import { CaptureProgress } from './captureProgress.js'
import { AppIcon } from './icons.js'
import { PhotoScreen } from './photoScreen.js'

async function navigation(screen, overrides = {}) {
  const component = createSSRApp(AppNavigation)
  component.provide('app', {
    info: { name: 'ClipForVRChat' }, screen, advice: { label: '確認中', title: '接続を確認しています', level: 'off' },
    captureStatus: { enabled: true, phase: 'capturing' }, captureTarget: '3構図', ...overrides
  })
  component.component('app-icon', AppIcon)
  component.component('capture-progress', CaptureProgress)
  return renderToString(component)
}

test('折りたたみを復元しても画面名、現在地、撮影状況を取得できる', async t => {
  const storage = new Map()
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: key => storage.get(key), setItem: (key, value) => storage.set(key, value) }
  })
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous)
    else delete globalThis.localStorage
  })
  const state = AppNavigation.data()
  assert.equal(state.compact, false)
  AppNavigation.methods.toggle.call(state)
  const html = await navigation('main')
  assert.match(html, /aria-expanded="false"/)
  for (const name of ['写真', 'カメラ', 'マルチカメラ', '自動化', 'クリップボードから追加', '小さな窓に切り替える', '設定、使い方、情報']) {
    assert.ok(html.includes('aria-label="' + name + '"'), name)
  }
  assert.match(html, /aria-label="写真" aria-current="page"/)
  assert.match(html, /3構図/)
  assert.match(html, /撮影中/)
  AppNavigation.methods.toggle.call(state)
  assert.equal(AppNavigation.data().compact, false)
})

test('撮影画面ではカウントダウンを二重に表示せず、合成処理中は画面移動を防ぐ', async () => {
  assert.match(await navigation('multiCamera'), /定期撮影の状況/)
  for (const screen of ['camera', 'automation']) {
    const html = await navigation(screen, { multiCameraBusy: true })
    assert.doesNotMatch(html, /定期撮影の状況/)
    assert.equal((html.match(/aria-current="page"/g) || []).length, 1)
    const modes = html.match(/<nav\b[^>]*>(.*?)<\/nav>/s)[1]
    assert.equal((modes.match(/ disabled/g) || []).length, 4)
  }
  assert.doesNotMatch(await navigation('main', { captureStatus: { enabled: false } }), /定期撮影の状況/)
})

test('静止経路で退避している間だけ各画面からカメラを手元に戻せる', async () => {
  const label = 'aria-label="カメラの退避を解除"'
  for (const screen of ['main', 'camera', 'multiCamera', 'automation', 'connection']) {
    const multiCaptureStatus = { enabled: true, phase: 'waiting', parkingHeld: true }
    const html = await navigation(screen, { multiCaptureStatus })
    assert.ok(html.includes(label), screen)
    assert.match(html, /定期撮影は続き/)
    multiCaptureStatus.parkingHeld = false
    assert.ok(!(await navigation(screen, { multiCaptureStatus })).includes(label), screen)
  }
})

test('2つの撮影を1つの時計にまとめ、撮影中は順番待ちより優先して表示する', async () => {
  const pair = { multiCaptureStatus: { enabled: true, phase: 'queued' } }
  const both = await navigation('main', pair)
  assert.match(both, /カメラ＋マルチ/)
  assert.doesNotMatch(both, /順番待ち/)
  assert.match(both, /撮影中/)
  assert.equal((both.match(/class="nav-timer"/g) || []).length, 1)
  assert.doesNotMatch(await navigation('camera', pair), /定期撮影の状況/)
  assert.match(await navigation('camera', { ...pair, captureStatus: { enabled: false } }), /順番待ち/)
  assert.doesNotMatch(await navigation('automation', pair), /定期撮影の状況/)
})

test('写真の検索ショートカットは一覧のあるときだけ働き、確認中の操作を奪わない', () => {
  const events = []
  const search = { focus: () => events.push('focus'), select: () => events.push('select') }
  const event = { key: 'f', ctrlKey: true, target: {}, preventDefault: () => events.push('prevent') }
  const state = { app: { dialogOpen: false }, $refs: {} }
  PhotoScreen.methods.onKey.call(state, event)
  state.app.dialogOpen = true
  state.$refs.search = search
  PhotoScreen.methods.onKey.call(state, event)
  assert.deepEqual(events, [])
  state.app.dialogOpen = false
  PhotoScreen.methods.onKey.call(state, event)
  assert.deepEqual(events, ['prevent', 'focus', 'select'])
})

test('配置図のカメラは縮小時にもつまめる大きさを保ち、広い図では元の縮尺を使う', () => {
  for (const range of [2.4, 10, 60]) {
    const unit = CameraScreen.computed.unit.call({ range })
    const marker = stageSize => CameraScreen.computed.markerUnit.call({ stageSize, unit, range })
    assert.equal(marker(0), unit)
    assert.equal(marker(520), unit)
    assert.ok(marker(160) * 0.38 * 160 / (range * 2) >= 28)
  }
})
