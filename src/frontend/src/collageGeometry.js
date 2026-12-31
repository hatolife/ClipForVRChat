// Clip each convex panel with the same line and border width as Layout.Compile.
// Work in output pixels so portrait and landscape cuts have the same meaning.
function clip(polygon, distance) {
  const out = []
  let a = polygon.at(-1)
  for (const b of polygon) {
    const da = distance(a), db = distance(b)
    if ((da < 0) !== (db < 0)) {
      const t = da / (da - db)
      out.push([a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t])
    }
    if (db >= 0) out.push(b)
    a = b
  }
  return out
}

export function panelRegions({ width, height, panels, cuts }) {
  const shapes = new Map([['', [[0,0], [width,0], [width,height], [0,height]]]])
  for (const cut of cuts) {
    const shape = shapes.get(cut.path)
    if (!shape?.length) continue
    const u = cut.horizontal ? 1 : 0, v = 1 - u
    const xs = shape.map(p => p[u]), ys = shape.map(p => p[v])
    const left = Math.min(...xs), top = Math.min(...ys)
    const w = Math.max(...xs) - left, h = Math.max(...ys) - top
    if (w <= 0 || h <= 0) continue
    const slope = cut.tilt * w / h
    const gap = cut.width * Math.hypot(1, slope) / 2
    const d = p => p[u] - left - w * cut.position - slope * (p[v] - top - h / 2)
    shapes.set(cut.path + '0', clip(shape, p => -d(p) - gap))
    shapes.set(cut.path + '1', clip(shape, p => d(p) - gap))
  }
  return panels.map(panel => {
    const shape = shapes.get(panel.path)
    if (!shape?.length) return null
    // An interior point biased toward the upper left, even in triangular cells.
    const score = p => p[0] / width + p[1] / height
    const corner = shape.reduce((a, b) => score(a) <= score(b) ? a : b)
    const anchor = axis => corner[axis] * 0.55 + shape.reduce((n,p) => n + p[axis], 0) / shape.length * 0.45
    return { x: anchor(0) / width, y: anchor(1) / height, points: shape.map(p => p.join(',')).join(' ') }
  })
}
