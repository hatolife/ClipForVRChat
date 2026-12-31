import assert from 'node:assert/strict'
import test from 'node:test'

import { hasPlayerBasis, isLastKnownBasis, normalizeAvatarOSCBasisStatus } from './oscText.js'
import { cameraBasis } from './cameraFields.js'

const pose = { position: { x: 2, y: 3, z: -1 }, rotation: { x: 0, y: 50, z: 0 } }
const retained = {
  source: 'avatar_osc', status: 'last_known', fresh: false, pose,
  updatedAt: '2026-01-01T11:00:00Z', lastReceivedAt: '2026-01-01T11:15:00Z'
}

test('位置を保持中は受信成功に見せず、無関係なOSCによる時刻の更新を避ける', () => {
  const status = normalizeAvatarOSCBasisStatus(retained)
  assert.ok(isLastKnownBasis(retained))
  assert.equal(status.available, true)
  assert.equal(status.state, 'last_known')
  assert.equal(status.lastReceivedAt, retained.updatedAt)
  assert.deepEqual(status.position, pose.position)
  assert.equal(status.yaw, 50)
  assert.equal(status.autoFallback, false)
  assert.ok(hasPlayerBasis({ ...retained, status: 'ready', fresh: true }))
  assert.ok(!hasPlayerBasis({ ...retained, status: 'missing' }))
  assert.ok(!hasPlayerBasis({ ...retained, pose: null }))
  assert.ok(!hasPlayerBasis({ ...retained, updatedAt: '' }))
  assert.ok(!hasPlayerBasis({ ...retained, source: 'manual' }))
})

test('ワールド構図は保持した位置を使い、手動基準の設定は優先する', () => {
  const playerLocal = { basisSource: 'avatar_osc' }
  const app = { connection: { beacon: retained }, autoCaptureSettings: { playerLocal } }
  assert.equal(cameraBasis.basis.call({ app }), pose)
  playerLocal.basisSource = 'manual'
  assert.equal(cameraBasis.basis.call({ app }), null)
  playerLocal.calibrated = true
  playerLocal.basisPose = { position: { x: 8 } }
  assert.equal(cameraBasis.basis.call({ app }), playerLocal.basisPose)
})
