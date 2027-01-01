export const presets = ['2列', '3列', '4列', '田の字', 'メイン＋2', '斜め分割']

// レイアウトには縦横比を残す。ピクセル数は自動化の「大きさの上限」から毎回求める。
// 端数の丸めが積み重ならないよう、保存時の1px未満の差を吸収する。
export const frameRatios = { '16:9': 16 / 9, '9:16': 9 / 16, '1:1': 1 }

export function frameShape({ width, height }) {
  return Object.keys(frameRatios).find(key => Math.abs(width - height * frameRatios[key]) < 1) || ''
}

export function collageSize(layout, image, shape = frameShape(layout)) {
  const ratio = frameRatios[shape] || layout.width / layout.height
  const widthLimit = image?.maxWidth || layout.width
  const heightLimit = image?.maxHeight || layout.height
  // Goの Layout.Compile と共通の上限。小さな出力でも合成の短辺は64px確保する。
  const height = Math.min(heightLimit, widthLimit / ratio, 4096, 4096 / ratio,
    Math.sqrt(4096 * 2160 / ratio))
  const h = Math.max(height, 64, 64 / ratio)
  const width = Math.round(h * ratio)
  const roundedHeight = Math.round(h)
  if (width * roundedHeight > 4096 * 2160) {
    return { width: Math.floor(h * ratio), height: Math.floor(h) }
  }
  return { width, height: roundedHeight }
}

function panel(path) {
  return { path, file: '', sender: '', view: '', zoom: 1, x: 0, y: 0 }
}

// 位置指定と旧形式の切り抜きは元の枠に対する値。新しい枠では描画側が
// 境界線を除いた領域から中心を求める。素材、構図、拡大率は引き継ぐ。
export function centeredPanel(source, path = source.path) {
  return { ...source, path, target: null, x: 0, y: 0, focusX: 0, focusY: 0, safeCenter: false, areaCenter: false }
}

export function hasCustomCenter(p) {
  return Boolean(p.target || p.x || p.y || p.focusX || p.focusY || p.safeCenter || p.areaCenter)
}

export function split(layout, index, horizontal, position = 0.5, tilt = 0) {
  const source = layout.panels[index]
  if (!source || layout.panels.length >= 7) return
  const path = source.path
  layout.cuts.push({ path, horizontal, position, tilt, width: 6, color: '#ffffff' })
  layout.panels.splice(index, 1, centeredPanel(source, path + '0'), centeredPanel(source, path + '1'))
}

// Promote the sibling subtree, retaining its internal splits and source assignments.
export function remove(layout, index) {
  if (layout.panels.length <= 2) return
  const [leaf] = layout.panels.splice(index, 1)
  const parent = leaf.path.slice(0, -1)
  layout.cuts = layout.cuts.filter(c => c.path !== parent)
  const promote = path => parent + path.slice(parent.length + 1)
  for (const cut of layout.cuts) {
    if (cut.path.startsWith(parent)) cut.path = promote(cut.path)
  }
  layout.panels = layout.panels.map(p => p.path.startsWith(parent) ? centeredPanel(p, promote(p.path)) : p)
}

export function preset(name, old) {
  const layout = { width: 1920, height: 1080, onlyComposite: true, ...old, panels: [panel('')], cuts: [] }
  if (name.endsWith('列')) {
    for (let i = Number(name[0]); i > 1; i--) split(layout, layout.panels.length - 1, false, 1 / i)
  } else {
    split(layout, 0, false, name === 'メイン＋2' ? 0.6 : 0.5)
    if (name === '斜め分割') layout.cuts[0].tilt = 0.35
    else {
      split(layout, 1, true)
      if (name === '田の字') split(layout, 0, true)
    }
  }
  layout.panels = layout.panels.map((p, i) => centeredPanel(old?.panels[i] || p, p.path))
  return layout
}

// 合成元は手元にある画像だけ。Discord の URL や出力用に付けた仮の名前を使わない。
export function collagePhotoPaths(items) {
  return items.flatMap(item => {
    const output = item.localDeleted ? '' : item.outputPath
    const source = item.localDeleted && item.sourcePath === item.outputPath ? '' : item.sourcePath
    const path = [output, source].find(file => file && /[\\/]/.test(file) && /\.(jpe?g|png|webp)$/i.test(file))
    return path ? [path] : []
  })
}

// 写真を選んだときだけ枠を入れ替える。以前の写真が意図せず次の出力に混ざらないようにする。
export function photoLayout(files, previous) {
  const count = Math.max(2, files.length)
  if (count > 7) throw new Error('写真は7枚まで選んでください。')
  const layout = previous?.panels?.length === count ? JSON.parse(JSON.stringify(previous))
    : preset(count === 2 ? '2列' : count === 3 ? 'メイン＋2' : '田の字', previous)
  for (let i = 0; layout.panels.length < count; i++) split(layout, i * 2, false)
  layout.panels.forEach((p, i) => { p.file = files[i] || '' })
  return layout
}

export function scheduleViews(layout, field = 'view') {
  return [...new Set((layout?.panels || []).map(p => p[field]).filter(Boolean))]
}

export function scheduledLayout(layout) {
  if (layout.panels.some(p => !p.view)) throw new Error('全枠に構図を指定してください')
  return { ...layout, panels: layout.panels.map(p => ({ ...p, file: '', sender: '' })), cuts: layout.cuts.map(c => ({ ...c })) }
}

// Path order must match collagePoints in Go. Never substitute a different app's
// feed or a higher numbered camera when a requested VRChat sender is missing.
export function mapDollySenders(panels, names) {
  const numbered = new Map()
  for (const name of names) {
    const match = /^VRC(?:hat)?[ _-]*Sender[ _-]*([1-4])$/i.exec(name.trim())
    if (!match) continue
    const index = Number(match[1])
    numbered.set(index, numbered.has(index) ? '' : name)
  }
  const views = [...new Set(panels.map(p => p.view))]
  return panels.map(p => numbered.get(views.indexOf(p.view) % 4 + 1) || '')
}

export function spoutSources(items) {
  return [...new Set((items || []).map(s => s.name).filter(n => n && !/^ClipForVRChat Collage/i.test(n.trim())))]
}

// Existing selections (including deliberate duplicates) own their slots.
export function fillEmptyViews(panels, views) {
  const available = views.filter(v => v.enabled && v.id)
    .sort((a, b) => (a.sortOrder ?? 0) - (b.sortOrder ?? 0))
  const used = new Set(panels.map(p => p.view).filter(Boolean))
  for (const [i, p] of panels.entries()) {
    if (p.view || p.sender) continue
    const unused = available.find(v => !used.has(v.id))
    p.view = unused ? unused.id : [...used][i % used.size] || ''
    if (p.view) used.add(p.view)
  }
}

// Ignore small head motion and compare yaw across the ±180° seam.
export function headMoved(a, b, distance = 0.12, angle = 8) {
  if (!a || !b) return false
  const delta = Math.hypot(...['x', 'y', 'z'].map(k => a.position[k] - b.position[k]))
  const yaw = Math.abs((a.rotation.y - b.rotation.y) % 360)
  return delta >= distance || Math.min(yaw, 360 - yaw) >= angle
}

export function followStep(session, sample, now) {
  if (sample?.source !== 'avatar_osc' || !sample.fresh || sample.status !== 'ready' || !sample.pose) {
    session.motion = null
    return 'waiting'
  }
  if (!headMoved(session.basis, sample.pose)) {
    session.motion = null
    return 'steady'
  }
  const prior = session.motion
  session.motion = { pose: sample.pose, since: prior?.since ?? now }
  if (!prior || now - session.started < 2500) return 'moving'
  return !headMoved(prior.pose, sample.pose, 0.04, 3) || now - prior.since >= 3000 ? 'reload' : 'moving'
}

export const oppositeID = 'collage-opposite-diagonal'

export function spoutViews(views, edited) {
  if (views.some(v => v.id === oppositeID)) return views
  const diagonal = views.find(v => v.id === 'diagonal' && v.coordinateSpace === 'player_local')
  if (!diagonal && !edited) return views
  const opposite = edited || JSON.parse(JSON.stringify(diagonal))
  if (!edited) {
    opposite.id = oppositeID
    opposite.name = '反対側の斜め（マルチカメラ）'
    opposite.pose.position.x *= -1
    opposite.pose.rotation.y *= -1
    opposite.pose.rotation.z *= -1
    opposite.desktopRoll = -(opposite.desktopRoll || 0)
  }
  // Never enable extra shots for scheduled capture or override a registered fourth view.
  return [...views, { ...opposite, sortOrder: 2147483647,
    enabled: !!diagonal?.enabled && views.filter(v => v.enabled).length === 3 }]
}

// Keep the first occurrence and reserve every existing view before filling
// duplicates, including when a later panel already uses the next preset.
export function distinctViewPlan(panels, views) {
  const used = new Set(panels.map(p => p.view).filter(Boolean))
  const spare = views.filter(v => v.enabled && v.id && !used.has(v.id))
    .sort((a, b) => (a.sortOrder ?? 0) - (b.sortOrder ?? 0))
  const first = new Map()
  const changes = []
  const shared = []
  for (const [i, p] of panels.entries()) {
    if (!p.view) continue
    if (!first.has(p.view)) {
      first.set(p.view, i)
      continue
    }
    shared.push([first.get(p.view) + 1, i + 1])
    if (!spare.length) continue
    const next = spare.shift()
    used.add(next.id)
    changes.push({ index: i, view: next.id, name: next.name || next.id })
  }
  return { changes, shared, count: used.size }
}
