import assert from 'node:assert/strict'
import test from 'node:test'

import { captureSummary, connectionAdvice, connectionContext, intervalLabel, isPositionLog, remainingLabel } from './connectionAdvice.js'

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

const modeZero = { ...ready, cameraMode: 0 }
const sender = { name: 'VRCSender1', width: 3840, height: 2160 }
const streamConfig = { autoCapture: { capture: { mode: 'stream' }, stream: { spoutAutoSelect: true } } }
const list = { sendersChecked: true, senders: [{ name: 'OBS' }, { name: 'ClipForVRChat Collage' }, sender], checkedAt: 3000 }

test('Mode 0 とVRCSender1の検出を両立させ、映像の受信までは断言しない', () => {
  const context = connectionContext(modeZero, streamConfig, list, 3100)
  const advice = connectionAdvice(modeZero, context)
  assert.equal(context.sender, sender)
  assert.equal(context.camera.text, 'Spout送信元を検出')
  assert.equal(advice.level, 'ok')
  assert.doesNotMatch(JSON.stringify(advice), /閉じ|失敗|開いて|受信済み|撮影できます/)
  assert.match(advice.detail, /映像確認/)
  assert.equal(connectionContext(modeZero, streamConfig, list, 70000).sender, undefined)
})

test('映像受信・配信オン・送信元だけの検出・未確認を区別する', () => {
  for (const [extra, label] of [
    [{ spoutFrameAgeMs: 0, cameraStreaming: false }, 'Spout映像を受信済み'],
    [{ cameraStreaming: true }, 'Spoutオン（OSC応答）'],
    [{ cameraStreaming: false }, 'Spout配信オフ'],
    [{}, 'Spout映像は未確認']
  ]) {
    const status = { ...modeZero, ...extra }
    const context = connectionContext(status, streamConfig)
    assert.equal(context.camera.text, label)
    assert.doesNotMatch(JSON.stringify(connectionAdvice(status, context)), /閉じ|失敗|開いて/)
  }
  const photo = connectionContext(modeZero, { autoCapture: { capture: { mode: 'photo' } } }, list, 3002)
  assert.equal(connectionAdvice(modeZero, photo).label, 'カメラが閉じています')
  assert.equal(connectionContext({ ...ready, cameraMode: undefined }, {}).camera.level, 'off')
})

test('別アプリや合成出力は自動選択の根拠にしない。明示した送信元は優先する', () => {
  const other = { sendersChecked: true, senders: list.senders.slice(0, 2), checkedAt: 1 }
  assert.equal(connectionContext(modeZero, streamConfig, other, 10).sender, undefined)
  const fixed = { autoCapture: { ...streamConfig.autoCapture, stream: { spoutAutoSelect: false, spoutSenderName: 'Source B' } } }
  assert.equal(connectionContext(modeZero, fixed, list, 3002).sender, undefined)
  const source = { name: 'Source B' }
  assert.equal(connectionContext(modeZero, fixed, { ...list, senders: [...list.senders, source] }, 3002).sender, source)
})

test('最後の位置があれば未受信・不明の警告を出さず、新たな受信や切断も正しく扱う', () => {
  const beacon = { source: 'avatar_osc', status: 'last_known', fresh: false, updatedAt: '2026-12-31T00:00:00Z', pose: { position: {}, rotation: {} } }
  const cached = { ...modeZero, beacon }
  const context = connectionContext(cached, streamConfig, list, 3100)
  assert.equal(connectionAdvice(cached, context).label, '前回の位置を使用')
  assert.equal(connectionAdvice({ ...cached, receiving: false }, context).label, 'VRChatを待っています')
  assert.equal(connectionAdvice(modeZero, context).label, 'VRChatと接続中')
  assert.equal(connectionAdvice({ ...cached, beacon: {} }, context).label, '自分の位置が不明')
})

test('基準位置を必要としない定期Spout撮影でAvatarBeaconを要求しない', () => {
  const status = { ...modeZero, beacon: {} }
  const config = {
    multiCamera: { schedule: { enabled: true } },
    autoCapture: { schedule: { enabled: false }, views: [{ id: 'front', coordinateSpace: 'player_local' }] },
    scheduledCollage: { panels: [{ view: 'front', sender: 'VRCSender1' }] }
  }
  const label = scheduledSpout => connectionAdvice(status, connectionContext(status, { ...config, scheduledSpout }, list, 3111)).label
  assert.equal(label({ mode: 'senders' }), 'VRChatと接続中')
  assert.equal(label({ mode: 'dolly', nativeLocal: true }), 'VRChatと接続中')
  assert.equal(label({ mode: 'dolly' }), '自分の位置が不明')
  config.autoCapture.schedule.enabled = true
  assert.equal(label({ mode: 'senders' }), '自分の位置が不明')
  config.autoCapture.schedule.enabled = false
  config.autoCapture.views[0].coordinateSpace = 'world'
  assert.equal(label({ mode: 'dolly' }), 'VRChatと接続中')
})

test('前回の定期撮影で映像が似ていたときだけ、カメラの開閉と区別して写真に案内する', () => {
  const context = connectionContext(modeZero, streamConfig, list, 3100)
  const capture = { enabled: true, unchangedViews: true }
  const advice = connectionAdvice(modeZero, context, capture)
  assert.equal(advice.level, 'warn')
  assert.equal(advice.label, '前回の構図を確認')
  assert.equal(advice.reviewPhotos, true)
  assert.match(advice.detail, /カメラ位置の応答/)
  assert.doesNotMatch(JSON.stringify(advice), /閉じ|失敗|停止/)
  for (const patch of [{ enabled: false }, { lastError: '撮影に失敗' }, { unchangedViews: false }]) {
    assert.equal(connectionAdvice(modeZero, context, { ...capture, ...patch }).level, 'ok')
  }
  assert.equal(connectionAdvice(modeZero, { ...context, fallback: true }, capture).level, 'ok')
  assert.equal(connectionAdvice({ ...modeZero, receiving: false }, context, capture).label, 'VRChatを待っています')
  assert.equal(connectionAdvice({ ...modeZero, beacon: {} }, context, capture).label, '自分の位置が不明')
  assert.equal(connectionAdvice(modeZero, {}, capture).label, 'カメラが閉じています')
})

test('OSCオンよりも実受信と照会結果を優先し、照会失敗や期限切れを0件扱いしない', () => {
  const osc = { ...modeZero, cameraStreaming: true }
  const empty = { sendersChecked: true, checkedAt: 3000 }
  const context = connectionContext(osc, streamConfig, empty, 3010)
  assert.equal(context.camera.kind, 'missing')
  assert.equal(connectionAdvice(osc, context).level, 'warn')
  assert.match(connectionAdvice(osc, context).detail, /Spoutストリーム/)
  assert.equal(connectionContext(osc, streamConfig, list, 3010).camera.kind, 'sender')
  assert.equal(connectionContext({ ...osc, spoutFrameAgeMs: 0 }, streamConfig, empty, 3010).camera.kind, 'frame')
  for (const item of [{ ...list, sendersChecked: false }, { ...empty, checkedAt: 3500 }, { ...empty, checkedAt: -50000 }]) {
    const unverified = connectionContext(osc, streamConfig, item, 3010)
    assert.equal(unverified.checked, false)
    assert.equal(unverified.camera.kind, 'streaming')
    assert.match(connectionAdvice(osc, unverified).title, /未確認/)
  }
  const custom = { autoCapture: { ...streamConfig.autoCapture, stream: { spoutAutoSelect: false, spoutSenderName: 'Source B' } } }
  assert.doesNotMatch(connectionAdvice(osc, connectionContext(osc, custom, list, 3010)).detail, /VRChat/)
})
