import assert from 'node:assert/strict'
import test from 'node:test'
import { newAutoCaptureView, oscForwardTargetIsSelf, withAutoCaptureDefaults, withCameraViewDefaults } from './autoCaptureSettings.js'

test('設定にない項目だけを補う', () => {
  const config = { autoCapture: { schedule: { captureOnStart: false }, idle: { view: { zoom: 60 } } } }
  const settings = withAutoCaptureDefaults(config)
  assert.equal(settings, config.autoCapture)
  assert.equal(settings.schedule.captureOnStart, false)
  assert.equal(settings.idle.view.zoom, 60)
  assert.equal(settings.idle.view.pose.position.y, -5)
  assert.equal(settings.restore.fallback.zoom, 45)
})

test('類似判定と原本の移動は既定でオフ。Photoの保存見送りでのみ明示した設定を残す', () => {
  const settings = withAutoCaptureDefaults({})
  assert.deepEqual(settings.similarity, { mode: 'off', thresholdPercent: 2, recyclePhotoOriginals: false })
  const config = { autoCapture: settings }
  settings.capture.mode = 'photo'
  settings.similarity = { mode: 'all', thresholdPercent: 0, recyclePhotoOriginals: true }
  assert.equal(withAutoCaptureDefaults(config).similarity.thresholdPercent, 0)
  assert.equal(settings.similarity.recyclePhotoOriginals, true)
  settings.capture.mode = 'stream'
  assert.equal(withAutoCaptureDefaults(config).similarity.recyclePhotoOriginals, false)
  settings.capture.mode = 'photo'
  assert.equal(withAutoCaptureDefaults(config).similarity.recyclePhotoOriginals, false)
  for (const mode of ['discord', 'off', 'unknown']) {
    settings.similarity = { mode, thresholdPercent: 2, recyclePhotoOriginals: true }
    assert.equal(withAutoCaptureDefaults(config).similarity.recyclePhotoOriginals, false)
  }
  settings.similarity = { mode: 'all', thresholdPercent: 80, recyclePhotoOriginals: true }
  assert.equal(withAutoCaptureDefaults(config).similarity.recyclePhotoOriginals, false)
})

test('構図を並び順に揃え、新しい構図へ重ならないIDを付ける', () => {
  const views = withCameraViewDefaults([{ id: 'b', sortOrder: 2 }, { id: 'view', sortOrder: 1 }])
  assert.deepEqual(views.map((view) => view.id), ['view', 'b'])
  const view = newAutoCaptureView(views, { coordinateSpace: 'player_local' })
  assert.equal(view.id, 'view-2')
  assert.equal(view.sortOrder, 2)
  assert.equal(view.coordinateSpace, 'player_local')
})

test('自分の受信ポートへの転送を見分ける', () => {
  const osc = { vrcHost: '127.0.0.1', appOutPort: 9001 }
  assert.equal(oscForwardTargetIsSelf(osc, { host: 'localhost', port: 9001 }), true)
  assert.equal(oscForwardTargetIsSelf(osc, { host: '127.0.0.1', port: 9101 }), false)
})
