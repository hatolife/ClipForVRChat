import { collageSize, frameShape, centeredPanel, collagePhotoPaths, hasCustomCenter, photoLayout, scheduleViews } from './collageModel.js'
import { panelRegions } from './collageGeometry.js'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { distinctViewPlan, spoutViews, headMoved, followStep, fillEmptyViews, preset, presets, remove, split, scheduledLayout, spoutSources, mapDollySenders } from './collageModel.js'

function check(layout) {
  const leaves = new Set([''])
  for (const cut of layout.cuts) {
    assert.ok(leaves.delete(cut.path))
    leaves.add(cut.path + '0')
    leaves.add(cut.path + '1')
  }
  assert.deepEqual([...leaves].sort(), layout.panels.map(p => p.path))
}

test('all collage presets support recursive splitting and sibling promotion within 2–7 panels', () => {
  for (const name of presets) {
    const l = preset(name)
    check(l)
    for (let i = 0; i < 7; i++) split(l, 1, i % 2 === 0)
    assert.equal(l.panels.length, 7)
    check(l)
    for (let i = 0; i < 7; i++) {
      remove(l, 0)
      check(l)
    }
    assert.equal(l.panels.length, 2)
  }
})

test('レイアウトを作り直すと位置指定・旧形式の切り抜きだけが解除される', () => {
  const old = preset('4列')
  old.panels.forEach((p, i) => Object.assign(p, {
    file: i + '.png', view: 'v' + i, sender: 'sender' + i, zoom: 2.5,
    target: { x: 0.8, y: 0.1 }, x: -0.4, y: 0.2, focusX: 0.3, focusY: -0.15,
    safeCenter: true, areaCenter: true
  }))
  const before = structuredClone(old)
  for (const name of presets) {
    preset(name, old).panels.forEach((p, i) => {
      assert.equal(hasCustomCenter(p), false)
      assert.equal(p.file, i + '.png')
      assert.equal(p.view, 'v' + i)
      assert.equal(p.sender, 'sender' + i)
      assert.equal(p.zoom, 2.5)
    })
  }
  assert.deepEqual(old, before)
  for (const key of ['target', 'x', 'y', 'focusX', 'focusY', 'safeCenter', 'areaCenter']) {
    assert.ok(hasCustomCenter({ [key]: old.panels[0][key] }))
  }
})

test('分割した2枠と削除で広がった枠だけを自動中央に戻す', () => {
  const layout = preset('メイン＋2')
  layout.panels.forEach((p, i) => Object.assign(p, { view: 'v' + i, target: { x: .3, y: .2 }, zoom: 2 }))
  const before = structuredClone(layout.panels)
  split(layout, 1, false, .5, .65)
  assert.deepEqual(layout.panels, [before[0], centeredPanel(before[1], '100'), centeredPanel(before[1], '101'), before[2]])
  layout.panels[1].x = -0.7
  layout.panels[2].target = { x: .9, y: .8 }
  remove(layout, 3)
  assert.deepEqual(layout.panels, [before[0], centeredPanel(before[1], '10'), centeredPanel(before[1], '11')])
  check(layout)
})

test('schedule snapshots are independent and never carry local photos or sender names', () => {
  const l = preset('2列')
  assert.throws(() => scheduledLayout(l))
  l.panels.forEach(p => Object.assign(p, { file: 'a.png', sender: 'cam', view: 'front' }))
  const copy = scheduledLayout(l)
  l.cuts[0].tilt = 0.5
  assert.equal(copy.cuts[0].tilt, 0)
  assert.equal(copy.panels[0].file, '')
  assert.equal(copy.panels[0].sender, '')
  assert.equal(copy.panels[1].view, 'front')
})

test('Dolly follows first occurrence of each composition, ignores unrelated outputs and preserves holes', () => {
  const panels = ['side', 'face', 'side', 'back'].map(view => ({ view }))
  const names = spoutSources(['VRCSender3', 'ClipForVRChat Collage_1', 'VRC Sender 1', 'OBS'].map(name => ({ name })))
  assert.deepEqual(names, ['VRCSender3', 'VRC Sender 1', 'OBS'])
  assert.deepEqual(mapDollySenders(panels, names), ['VRC Sender 1', '', 'VRC Sender 1', 'VRCSender3'])
  assert.deepEqual(mapDollySenders(panels, [...names, 'VRCSender2']), ['VRC Sender 1', 'VRCSender2', 'VRC Sender 1', 'VRCSender3'])
  assert.equal(mapDollySenders(panels, [...names, 'VRCSender1'])[0], '')
})

test('auto placement fills a fourth camera, preserves edits and uses a fifth for sequential capture', () => {
  const views = ['off', 'a', 'b', 'c', 'd', 'e'].map(id => ({ id, enabled: id !== 'off' }))
  let l = preset('メイン＋2')
  fillEmptyViews(l.panels, views)
  assert.deepEqual(l.panels.map(p => p.view), ['a', 'b', 'c'])
  l = preset('田の字', l)
  fillEmptyViews(l.panels, views)
  assert.deepEqual(l.panels.map(p => p.view), ['a', 'b', 'c', 'd'])
  split(l, 0, true)
  l.panels[1].view = ''
  fillEmptyViews(l.panels, views)
  assert.equal(new Set(l.panels.map(p => p.view)).size, 5)
  const custom = [{ view: 'd' }, { view: 'd' }, { sender: 'cam' }, {}]
  fillEmptyViews(custom, views)
  assert.deepEqual(custom.map(p => p.view), ['d', 'd', undefined, 'a'])
})

test('tracking filters jitter, stale data and yaw wrap, and limits continuous reloads', () => {
  const pose = (x, y) => ({position:{x, y:1.6, z:0}, rotation:{y}})
  const s = { basis: pose(0, 179), started: 0 }
  const step = (now, x, y, fresh = true) => followStep(s, {source:'avatar_osc', status:'ready', fresh, pose:pose(x,y)}, now)
  assert.equal(step(3000, 0.02, -179), 'steady')
  assert.equal(step(3500, 0, 90), 'moving')
  assert.equal(step(4000, 0, 90, false), 'waiting')
  assert.equal(step(4500, 0, 90), 'moving')
  assert.equal(step(5000, 0, 90), 'reload')
  assert.equal(step(5100, 0, 179), 'steady')
  assert.equal(step(6000, 1, 179), 'moving')
  assert.equal(step(9000, 4, 179), 'reload')
  assert.ok(headMoved(s.basis, pose(0.25, 179)))
})

test('default fourth Spout angle mirrors the diagonal without modifying user views', () => {
  const views = ['front','back','diagonal'].map(id => ({id, enabled:true, coordinateSpace:'player_local',
    pose:{position:{x:0.8},rotation:{y:-145,z:3}}}))
  const options = spoutViews(views)
  assert.equal(options[3].pose.position.x, -0.8)
  assert.equal(options[3].pose.rotation.y, 145)
  assert.equal(options[3].pose.rotation.z, -3)
  assert.equal(views[2].pose.position.x, 0.8)
  const l = preset('田の字')
  fillEmptyViews(l.panels, options)
  assert.equal(l.panels[3].view, options[3].id)
  views.push({id:'custom',enabled:true})
  l.panels[3].view = ''
  fillEmptyViews(l.panels, spoutViews(views))
  assert.equal(l.panels[3].view, 'custom')
})

test('four panels with two diagonal shots share Sender2 until only the duplicate is replaced', () => {
  const panels = ['front','diagonal','back','diagonal'].map(view => ({ view }))
  const names = [1,2,3,4].map(i => 'VRCSender' + i)
  const views = ['front','back','diagonal','opposite'].map(id => ({ id, enabled: true }))
  const plan = distinctViewPlan(panels, views)
  assert.deepEqual(plan.shared, [[2,4]])
  assert.deepEqual(mapDollySenders(panels, names), [names[0],names[1],names[2],names[1]])
  assert.deepEqual(plan.changes, [{ index: 3, view: 'opposite', name: 'opposite' }])
  panels[3].view = plan.changes[0].view
  assert.deepEqual(mapDollySenders(panels, names), names)
  assert.equal(distinctViewPlan(panels, views).changes.length, 0)
})

test('distinct view plan respects later assignments, disabled views and sequential capture', () => {
  const panels = ['a','a','b','a','a'].map(view => ({ view }))
  const views = ['a','b','off','c','d','e'].map(id => ({ id, enabled: id !== 'off' }))
  assert.deepEqual(distinctViewPlan(panels,views).changes.map(c => c.view), ['c','d','e'])
  assert.equal(distinctViewPlan(panels,views.slice(0,3)).changes.length, 0)
})

test('number badges stay in the correct panel through nested and diagonal splits', () => {
  for (const [width, height] of [[1080,1920], [1920,1080], [1080,1080]]) {
    const l = preset('メイン＋2')
    Object.assign(l, {width,height})
    const [a,b,c] = panelRegions(l)
    assert.ok(a.x < 0.6 && b.x > 0.6 && c.x > 0.6 && b.y < 0.5 && c.y > 0.5)
    for (const tilt of [-0.6,0.6]) {
      split(l,0,false,0.5,tilt)
      const [left,right] = panelRegions(l)
      const side = p => p.x / (0.6 - 3/width) - 0.5 - tilt * (p.y - 0.5)
      assert.ok(side(left) < 0 && side(right) > 0)
      remove(l,1)
      assert.deepEqual(panelRegions(l),[a,b,c])
    }
  }
})

test('two passes reuse numbered cameras in first-occurrence order, including repeated views', () => {
  const names = [1,2,3,4].map(i => 'VRCSender' + i)
  const map = ids => mapDollySenders([...ids].map(view => ({view})), names)
  const [a,b,c,d] = names
  assert.deepEqual(map('abcdefg'), [a,b,c,d,a,b,c])
  assert.deepEqual(map('aabcede'), [a,a,b,c,d,a,d])
  assert.deepEqual(map('abcdeef'), [a,b,c,d,a,a,b])
})

test('写真からは端末上の出力を優先し、削除済みの出力や仮のファイル名を渡さない', () => {
  assert.deepEqual(collagePhotoPaths([
    { outputPath: 'C:\\out\\a.PNG', sourcePath: 'C:\\in\\a.jpg' },
    { sourcePath: '/photo/b.webp', outputPath: '/photo/d.jpg', localDeleted: true },
    { sourcePath: '/photo/c.jpg', outputPath: '/photo/c.jpg', localDeleted: true },
    { sourcePath: 'collage.png' }, { url: 'https://example.org/a.png' }
  ]), ['C:\\out\\a.PNG', '/photo/b.webp'])
})

test('選んだ枚数に合わせて2〜7枠にし、前回の写真は混ぜない', () => {
  const previous = photoLayout(['a', 'b'])
  for (let count = 1; count <= 7; count++) {
    const files = Array.from({ length: count }, (_, i) => String(i))
    const layout = photoLayout(files, previous)
    assert.equal(layout.panels.length, Math.max(2, count))
    assert.deepEqual(layout.panels.map(p => p.file).filter(Boolean), files)
    assert.equal(panelRegions(layout).length, layout.panels.length)
  }
  assert.throws(() => photoLayout(Array(8)), /7枚/)
  assert.deepEqual(previous.panels.map(p => p.file), ['a', 'b'])
  assert.deepEqual(scheduleViews({ panels: [{ view: 'a' }, { view: 'a' }, { view: 'b' }] }), ['a', 'b'])
})

test('合成サイズは自動化の上限内で縦横比を維持し、読込や再計算を繰り返しても変わらない', () => {
  const limits = { maxWidth: 2048, maxHeight: 2048 }
  const layout = preset('2列')
  assert.deepEqual(collageSize(layout, limits), { width: 2048, height: 1152 })
  assert.deepEqual(collageSize(layout, limits, '9:16'), { width: 1152, height: 2048 })
  assert.deepEqual(collageSize(layout, limits, '1:1'), { width: 2048, height: 2048 })
  assert.deepEqual(collageSize(layout, { maxWidth: 8192, maxHeight: 720 }), { width: 1280, height: 720 })
  for (const shape of ['16:9', '9:16', '1:1']) {
    for (const maxWidth of [1, 63, 64, 199, 511, 1024, 3840, 4096, 8192]) {
      for (const maxHeight of [1, 113, 719, 1080, 1267, 2160, 8192]) {
        const image = { maxWidth, maxHeight }
        const size = collageSize(layout, image, shape)
        assert.equal(frameShape(size), shape)
        assert.deepEqual(collageSize(size, image), size)
        assert.ok(size.width >= 64 && size.height >= 64 && Math.max(size.width, size.height) <= 4096)
        assert.ok(size.width * size.height <= 4096 * 2160)
        if (Math.min(maxWidth, maxHeight) >= 114) assert.ok(size.width <= maxWidth && size.height <= maxHeight)
      }
    }
  }
})
