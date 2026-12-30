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
