import { makeCameraFigure } from './cameraFigure.js'
import { cameraAxes, makeProjector, verticalFov } from './cameraGeometry.js'

const width = 480
const height = 270
const near = 0.05

// 各画素からの視線を床と交差させる。1 m 間隔の目盛りは遠くほど薄くする。
function drawFloor(pixels, pose, zoom, showPlayer) {
  const { x: originX, y: originY, z: originZ } = pose.position
  const floor = -1.48 - originY
  if (floor >= 0) return
  const { right, up, forward } = cameraAxes(pose.rotation)
  const focal = height / 2 / Math.tan(verticalFov(zoom) * Math.PI / 360)
  for (let y = 0; y < height; y++) {
    const v = height / 2 - y - 0.5
    const dy = forward[1] * focal + up[1] * v
    const dx = forward[0] * focal + up[0] * v
    const dz = forward[2] * focal + up[2] * v
    if (dy - Math.abs(right[1]) * width / 2 >= 0) continue
    for (let x = 0; x < width; x++) {
      const u = x + 0.5 - width / 2
      const t = floor / (dy + right[1] * u)
      if (t <= 0 || t * focal > 30) continue
      const px = originX + (dx + right[0] * u) * t
      const pz = originZ + (dz + right[2] * u) * t
      const line = Math.min(Math.abs(px - Math.round(px)), Math.abs(pz - Math.round(pz)))
      const grid = Math.max(0, 1 - line / (1.6 * t)) * Math.min(1, 7 / (focal * t))
      const shadow = showPlayer ? Math.max(0, 1 - px * px * 4.5 - pz * pz * 9) : 0
      const i = (y * width + x) * 4
      pixels[i] = 64
      pixels[i + 1] = 85
      pixels[i + 2] = 150
      pixels[i + 3] = (25 + 70 * grid) * (1 - t * focal / 30) + 115 * shadow * shadow
    }
  }
}

// 三角形の内側だけを走査し、奥行きの逆数と頂点色を補間する。
// 部位の中心で前後を決めると、横顔に反対側の目が透けたり、髪が顔を覆ったりする。
function triangle(pixels, depth, a, b, c) {
  // 裏を向いた面と、辺が重なり面積を持たない面を除く。
  const area = (b.y - c.y) * (a.x - c.x) + (c.x - b.x) * (a.y - c.y)
  if (area >= -0.00001) return
  const left = Math.max(0, Math.ceil(Math.min(a.x, b.x, c.x)))
  const right = Math.min(width - 1, Math.floor(Math.max(a.x, b.x, c.x)))
  if (left > right) return
  const top = Math.max(0, Math.ceil(Math.min(a.y, b.y, c.y)))
  const bottom = Math.min(height - 1, Math.floor(Math.max(a.y, b.y, c.y)))
  if (top > bottom) return

  const ux = (b.y - c.y) / area, uy = (c.x - b.x) / area
  const vx = (c.y - a.y) / area, vy = (a.x - c.x) / area
  for (let y = top; y <= bottom; y++) {
    let u = (left - c.x) * ux + (y - c.y) * uy
    let v = (left - c.x) * vx + (y - c.y) * vy
    for (let x = left; x <= right; x++, u += ux, v += vx) {
      const w = 1 - u - v
      if (u < -1e-7 || v < -1e-7 || w < -1e-7) continue
      const j = y * width + x
      const z = u / a.depth + v / b.depth + w / c.depth
      if (z <= depth[j]) continue
      depth[j] = z
      const i = j * 4
      pixels[i] = u * a.color[0] + v * b.color[0] + w * c.color[0]
      pixels[i + 1] = u * a.color[1] + v * b.color[1] + w * c.color[1]
      pixels[i + 2] = u * a.color[2] + v * b.color[2] + w * c.color[2]
      pixels[i + 3] = 255
    }
  }
}

// 視点をまたぐ三角形を手前で切り、カメラより後ろの点を除く。
function clipTriangle(pixels, depth, a, b, c, project) {
  const clipped = []
  let prev = c
  for (const point of [a, b, c]) {
    if ((prev.depth < near) !== (point.depth < near)) {
      const t = (near - prev.depth) / (point.depth - prev.depth)
      const mix = (p, q) => p.map((value, i) => value + t * (q[i] - value))
      const cut = project(mix(prev.position, point.position))
      cut.color = mix(prev.color, point.color)
      clipped.push(cut)
    }
    if (point.depth >= near) clipped.push(point)
    prev = point
  }
  for (let j = 2; j < clipped.length; j++) triangle(pixels, depth, clipped[0], clipped[j - 1], clipped[j])
}

let figure
let depth

export function renderPreview(pose, zoom, showPlayer, showWorld) {
  const pixels = new Uint8ClampedArray(width * height * 4)
  if (showWorld) drawFloor(pixels, pose, zoom, showPlayer)
  if (showPlayer) {
    figure ??= makeCameraFigure()
    depth ??= new Float32Array(width * height)
    depth.fill(0)
    const project = makeProjector(pose, zoom, width, height)
    const vertices = figure.points.map((position, i) => {
      const vertex = project(position)
      vertex.position = position
      vertex.color = figure.colors[i]
      return vertex
    })
    const { indices } = figure
    for (let i = 0; i < indices.length; i += 3) {
      const a = vertices[indices[i]], b = vertices[indices[i + 1]], c = vertices[indices[i + 2]]
      if (a.depth >= near && b.depth >= near && c.depth >= near) triangle(pixels, depth, a, b, c)
      else if (a.depth >= near || b.depth >= near || c.depth >= near) clipTriangle(pixels, depth, a, b, c, project)
    }
  }
  return { pixels, width, height }
}
