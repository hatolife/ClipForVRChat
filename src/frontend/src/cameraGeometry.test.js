import assert from 'node:assert/strict'
import test from 'node:test'

import { aimAtHead, localToWorld, makeProjector, moveAround, normalizeAngle, verticalFov, worldToLocal } from './cameraGeometry.js'

const pose = (x, y, z, rx = 0, ry = 0, rz = 0) => ({ position: { x, y, z }, rotation: { x: rx, y: ry, z: rz } })
const near = (actual, expected, message) => assert.ok(Math.abs(actual - expected) < 1e-6, `${message}: ${actual} != ${expected}`)

test('プレイヤー基準とワールドの変換が本体側の計算と一致する', () => {
  const world = localToWorld(pose(10, 1, 20, 0, 90), pose(1, 2, 3, 4, 5, 6))
  near(world.position.x, 13, 'x')
  near(world.position.y, 3, 'y')
  near(world.position.z, 19, 'z')
  near(world.rotation.y, 95, 'yaw')
  const local = worldToLocal(pose(10, 1, 20, 0, 90), world)
  near(local.position.x, 1, 'local x')
  near(local.position.z, 3, 'local z')
})

test('カメラを動かしても自分に向けた角度を保つ', () => {
  const moved = moveAround(pose(0, 0, 1, 0, 180), 1, 0)
  assert.deepEqual(moved.position, { x: 1, y: 0, z: 0 })
  assert.equal(moved.rotation.y, -90)
  assert.equal(normalizeAngle(540), 180)
})

test('正面から撮ると頭が中央に写り、自分の右手側が絵の左に来る', () => {
  const project = makeProjector(pose(0, 0, 1, 0, 180), 45)
  const head = project([0, 0, 0])
  near(head.x, 160, 'head x')
  near(head.y, 90, 'head y')
  assert.ok(project([0.2, 0, 0]).x < 160)
  assert.ok(project([0, 0.1, 0]).y < 90)
  assert.ok(project([0, 0, 2]).depth < 0)
})

test('見下ろす角度は正の値になり、拡大率を上げると画角が狭くなる', () => {
  const aim = aimAtHead({ x: 0, y: 1, z: -1 })
  near(aim.x, 45, 'pitch')
  near(aim.y, 0, 'yaw')
  near(makeProjector({ position: { x: 0, y: 1, z: -1 }, rotation: aim }, 45)([0, 0, 0]).y, 90, 'center')
  assert.ok(verticalFov(150) < verticalFov(45))
})
