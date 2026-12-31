import assert from 'node:assert/strict'
import test from 'node:test'

import { captureSummary, connectionAdvice, intervalLabel, isPositionLog, remainingLabel } from './connectionAdvice.js'

const ready = { listening: true, listenPort: 9001, receiving: true, cameraMode: 2, beacon: { fresh: true } }

test('接続の手前から順に、止まっている場所を案内する', () => {
  assert.equal(connectionAdvice(null).level, 'off')
  assert.equal(connectionAdvice({ ...ready, listening: false }).label, '受信できません')
  assert.equal(connectionAdvice({ ...ready, receiving: false }).label, 'VRChatを待っています')
  assert.equal(connectionAdvice({ ...ready, cameraMode: 0, beacon: {} }).label, 'カメラが閉じています')
  assert.equal(connectionAdvice({ ...ready, beacon: { fresh: false } }).label, '自分の位置が不明')
  assert.equal(connectionAdvice({ ...ready, beacon: { fresh: false } }, { fallback: true }).level, 'ok')
  assert.equal(connectionAdvice(ready).level, 'ok')
})

test('次の撮影までの時間と進み具合を示す', () => {
  const now = Date.parse('2026-06-21T22:00:00Z')
  assert.equal(remainingLabel('2026-06-21T22:03:42Z', now), '3:42')
  assert.equal(remainingLabel('2026-06-21T23:03:02Z', now), '1:03:02')
  const waiting = { enabled: true, phase: 'waiting', nextAt: '2026-06-21T22:01:15Z', intervalSec: 300 }
  assert.deepEqual(captureSummary(waiting, now), { text: '1:15', note: '次の撮影まで', ratio: 0.75, running: true })
  const delay = captureSummary({ ...waiting, phase: 'preparing' }, now)
  assert.equal(delay.note, '初回待機の残り')
  assert.equal(delay.text, '1:15')
  assert.equal(captureSummary({ enabled: false }).text, '停止中')
  assert.equal(captureSummary({ enabled: true, phase: 'preparing' }).text, '準備中')
  assert.equal(intervalLabel(300), '5分ごと')
  assert.equal(intervalLabel(90), '1分30秒ごと')
})

test('居場所が分かる記録を見分ける', () => {
  assert.equal(isPositionLog({ address: '/avatar/parameters/avatar_beacon/coord/x' }), true)
  assert.equal(isPositionLog({ address: '/usercamera/Pose' }), true)
  assert.equal(isPositionLog({ address: '/avatar/parameters/Grounded' }), false)
})
