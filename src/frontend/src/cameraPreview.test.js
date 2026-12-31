import test from 'node:test'
import assert from 'node:assert/strict'
import { aimAtHead } from './cameraGeometry.js'
import { CameraPreview } from './cameraPreview.js'
import { renderPreview } from './cameraPreviewRaster.js'

function aimed(z, roll = 0) {
  const position = { x: 0, y: 0, z }
  return { position, rotation: { ...aimAtHead(position), z: roll } }
}

// 輪郭のピクセル単位の差に依存せず、人型・床・顔の見え方を調べる。
function coverage({ pixels, width, height }) {
  let body = 0, floor = 0, skin = 0, left = width, top = height
  for (let i = 0; i < pixels.length; i += 4) {
    if (pixels[i + 3] === 255) {
      body++
      if (pixels[i] > pixels[i + 2] + 20) skin++
      left = Math.min(left, i / 4 % width)
      top = Math.min(top, Math.floor(i / 4 / width))
    } else if (pixels[i + 3]) floor++
  }
  return { body, floor, skin, left, top }
}

test('正面は顔が見え、背面では髪の奥に隠れる', () => {
  const front = coverage(renderPreview(aimed(1), 45, true, true))
  const rear = coverage(renderPreview(aimed(-1), 45, true, true))
  assert.ok(front.body > 0 && rear.body > 0)
  assert.ok(front.skin > front.body / 10)
  assert.ok(rear.skin < front.skin / 10)
})

test('人型と床の表示は独立して切り替えられる', () => {
  const render = (player, world) => coverage(renderPreview(aimed(1), 45, player, world))
  const player = render(true, false)
  const world = render(false, true)
  const neither = render(false, false)
  assert.ok(player.body > 0 && player.floor === 0)
  assert.ok(world.floor > 0 && world.body === 0)
  assert.equal(neither.body + neither.floor, 0)
})

test('拡大率と傾きが人型に反映され、カメラの背後には写らない', () => {
  const normal = coverage(renderPreview(aimed(2), 40, true, false))
  const zoom = coverage(renderPreview(aimed(2), 80, true, false))
  const tilted = coverage(renderPreview(aimed(2, 90), 40, true, false))
  assert.ok(zoom.body > normal.body && zoom.top < normal.top)
  assert.ok(tilted.left < normal.left)
  const away = { ...aimed(1), rotation: { x: 0, y: 0, z: 0 } }
  assert.equal(coverage(renderPreview(away, 45, true, false)).body, 0)
})

test('自分に向ける設定は頭を狙い、設定した傾きを保つ', () => {
  const position = { x: -1, y: 1, z: 2 }
  const pose = { position, rotation: { x: 0, y: 0, z: -15 } }
  const camera = CameraPreview.computed.camera
  assert.deepEqual(camera.call({ pose, view: { lookAtMe: true } }), {
    position, rotation: { ...aimAtHead(position), z: -15 }
  })
  assert.equal(camera.call({ pose, view: {} }), pose)
  assert.equal(camera.call({ pose: null, view: { lookAtMe: true } }), null)
})
