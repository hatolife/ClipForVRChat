// 構図の配置図と、撮れる絵の予想に使う計算を扱う。
// 座標はUnityと同じく、右が+x、上が+y、正面が+zで、向きは右回りを正とする。

const rad = (degree) => (Number(degree) || 0) * Math.PI / 180
const deg = (radian) => radian * 180 / Math.PI

export function round(value, digits = 3) {
  const scale = 10 ** digits
  return Math.round((Number(value) || 0) * scale) / scale || 0
}

export function normalizeAngle(value) {
  const angle = ((Number(value) || 0) % 360 + 540) % 360 - 180
  return angle === -180 ? 180 : angle
}

export function localToWorld(basis, pose) {
  const yaw = rad(basis.rotation.y)
  const { x, y, z } = pose.position
  return {
    position: {
      x: basis.position.x + x * Math.cos(yaw) + z * Math.sin(yaw),
      y: basis.position.y + y,
      z: basis.position.z - x * Math.sin(yaw) + z * Math.cos(yaw)
    },
    rotation: { x: basis.rotation.x + pose.rotation.x, y: basis.rotation.y + pose.rotation.y, z: basis.rotation.z + pose.rotation.z }
  }
}

export function worldToLocal(basis, pose) {
  const yaw = rad(basis.rotation.y)
  const dx = pose.position.x - basis.position.x
  const dz = pose.position.z - basis.position.z
  return {
    position: {
      x: dx * Math.cos(yaw) - dz * Math.sin(yaw),
      y: pose.position.y - basis.position.y,
      z: dx * Math.sin(yaw) + dz * Math.cos(yaw)
    },
    rotation: { x: pose.rotation.x - basis.rotation.x, y: pose.rotation.y - basis.rotation.y, z: pose.rotation.z - basis.rotation.z }
  }
}

// moveAround は位置を変えても、自分に対する向きの角度を保つ。
export function moveAround(pose, x, z) {
  const before = Math.atan2(-pose.position.x, -pose.position.z)
  const after = Math.atan2(-x, -z)
  const near = Math.hypot(pose.position.x, pose.position.z) < 0.05 || Math.hypot(x, z) < 0.05
  const yaw = near ? pose.rotation.y : normalizeAngle(pose.rotation.y + deg(after - before))
  return {
    position: { ...pose.position, x: round(x, 2), z: round(z, 2) },
    rotation: { ...pose.rotation, y: round(yaw, 1) }
  }
}

export function yawToward(fromX, fromZ, toX, toZ) {
  return round(deg(Math.atan2(toX - fromX, toZ - fromZ)), 1)
}

// aimAtHead は自分の頭へ向けた上下角と向きを返す。
export function aimAtHead(position) {
  const flat = Math.hypot(position.x, position.z)
  return { x: deg(Math.atan2(position.y, flat)), y: deg(Math.atan2(-position.x, -position.z)), z: 0 }
}

export function verticalFov(zoom) {
  return deg(2 * Math.atan(12 / Math.max(1, Number(zoom) || 45)))
}

export function horizontalFov(zoom, aspect = 16 / 9) {
  return deg(2 * Math.atan(Math.tan(rad(verticalFov(zoom)) / 2) * aspect))
}

export function cameraAxes(rotation) {
  const [sx, cx, sy, cy, sz, cz] = [rotation.x, rotation.y, rotation.z].flatMap((value) => [Math.sin(rad(value)), Math.cos(rad(value))])
  return {
    right: [cy * cz + sy * sx * sz, cx * sz, -sy * cz + cy * sx * sz],
    up: [-cy * sz + sy * sx * cz, cx * cz, sy * sz + cy * sx * cz],
    forward: [sy * cx, -sx, cy * cx]
  }
}

// makeProjector は3次元の点を、幅320高さ180の予想図の座標へ写す関数を返す。
export function makeProjector(pose, zoom, width = 320, height = 180) {
  const axes = cameraAxes(pose.rotation)
  const origin = [pose.position.x, pose.position.y, pose.position.z]
  const scale = height / 2 / Math.tan(rad(verticalFov(zoom)) / 2)
  const dot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2]
  return (point) => {
    const delta = point.map((value, index) => value - origin[index])
    const depth = dot(delta, axes.forward)
    return {
      depth,
      x: width / 2 + dot(delta, axes.right) * scale / Math.max(depth, 0.05),
      y: height / 2 - dot(delta, axes.up) * scale / Math.max(depth, 0.05),
      scale: scale / Math.max(depth, 0.05)
    }
  }
}
