import { collageSize, fillEmptyViews, oppositeID, preset, scheduledLayout, scheduleViews, spoutViews } from './collageModel.js'

const clone = value => JSON.parse(JSON.stringify(value))

export const recentKey = 'clip.collage.recent.v1'
export const photoKey = 'clip.collage.photos.v1'

export function recentLayout(key) {
  try {
    const state = JSON.parse(localStorage.getItem(key))
    const l = state?.layout
    if (Array.isArray(l?.panels) && l.panels.length >= 2 && l.panels.length <= 7 &&
        Array.isArray(l.cuts) && l.cuts.length === l.panels.length - 1 &&
        [...l.panels, ...l.cuts].every(p => typeof p?.path === 'string')) return state
  } catch { /* Fall back to the scheduled layout if storage is unavailable. */ }
  return {}
}

// 同じタイマーを使うカメラ画面と自動化画面でも、実際に撮影する入力を示す。
export function scheduleInputs(config) {
  const source = config?.scheduledSpout?.mode === 'senders' ? 'sender' : 'view'
  return scheduleViews(config?.scheduledCollage, source)
}

export function scheduleTarget(config, count) {
  if (!config?.scheduledCollage) return count + '構図'
  if (config.scheduledSpout?.mode === 'senders') return 'Spout合成（送信元' + count + '件）'
  if (config.scheduledSpout?.mode === 'dolly') return '固定Dolly（' + count + '視点）'
  return '順次合成（' + count + '構図）'
}

export function timingDraft(schedule = {}) {
  return {
    captureIntervalSec: schedule.captureIntervalSec ?? 300,
    initialDelaySec: schedule.initialDelaySec ?? 0,
    captureOnStart: schedule.captureOnStart ?? true
  }
}

// 保存済みの撮影方式を復元しても、編集画面を開くだけでカメラは操作しない。
export function scheduledEditor(config) {
  if (!config.scheduledCollage) return null
  const options = config.scheduledSpout
  const manual = options?.mode === 'senders'
  return {
    layout: clone(config.scheduledCollage), mode: options ? 'Spout' : '順次撮影',
    manual, temporary: !manual, nativeLocal: Boolean(options?.nativeLocal),
    backupEnabled: !options?.skipBackup, fastOptIn: Boolean(options?.fast),
    recoverDark: !config.scheduledCollage.keepDollyPose,
    opposite: options?.opposite ? clone(options.opposite) : null
  }
}

export function timingProblem(timing) {
  if (!Number.isInteger(timing.captureIntervalSec) || timing.captureIntervalSec < 10 || timing.captureIntervalSec > 86400) {
    return '撮影間隔は10〜86400秒の整数で指定してください。'
  }
  if (!Number.isSafeInteger(timing.initialDelaySec) || timing.initialDelaySec < 0) return '最初の待ち時間は0秒以上の整数で指定してください。'
  return ''
}

// 写真からの合成は定期撮影に使わない。開いていない編集画面の代わりに、配置だけを読む。
export function cameraDraft(app) {
  const draft = app.multiCameraDraft
  const recent = draft && draft.mode !== '画像' ? draft : recentLayout(recentKey)
  if (recent.layout && ['Spout', '順次撮影'].includes(recent.mode)) return recent
  if (app.state.config.scheduledCollage) return null
  const layout = preset('メイン＋2')
  fillEmptyViews(layout.panels, spoutViews(app.autoCaptureViews))
  return { mode: 'Spout', layout, temporary: true }
}

// 編集画面のプレビュー・自動起動・配信処理は起動せず、撮影条件を復元する。
export function scheduleEditor(state, app, timing, resize = true) {
  const layout = { ...state.layout }
  if (resize) Object.assign(layout, collageSize(layout, app.state.config.image))
  const views = spoutViews(app.autoCaptureViews, state.opposite)
  const sequential = state.mode === '順次撮影'
  return {
    layout, timing, views, registeredViews: app.autoCaptureViews, sequential,
    viewsReady: layout.panels.every(p => p.view && views.some(v => v.id === p.view)),
    temporary: !sequential && (state.temporary ?? !state.manual),
    paired: !sequential && !state.manual && scheduleViews(layout).length > 4,
    nativeLocal: state.nativeLocal === true, backupEnabled: state.backupEnabled !== false,
    recoverDark: state.recoverDark !== false, fast: state.fastOptIn === true
  }
}

export function scheduleProblem(editor) {
  const { timing, layout, sequential, temporary } = editor
  const problem = timingProblem(timing)
  if (problem) return problem
  if (sequential || temporary) {
    if (!editor.viewsReady) return 'すべての枠に構図を指定してください。'
    if (sequential && layout.panels.some(p => p.view === oppositeID)) return '順次撮影では「反対側の斜め」の代わりに登録済みの構図を選んでください。'
  } else {
    if (editor.paired) return '5視点以上の切り替えには「撮影時だけDollyを起動」をオンにしてください。'
    if (layout.panels.some(p => !p.sender?.trim())) return 'すべての枠にSpoutの送信元を指定してください。'
  }
  return ''
}

// 手動操作で編集を続けても、次の適用まで撮影中の構図・切り抜き位置を変えない。
export function schedulePlan(editor) {
  const problem = scheduleProblem(editor)
  if (problem) throw new Error(problem)
  const layout = clone(editor.layout)
  if (editor.sequential) return { layout: scheduledLayout(layout), spout: null }
  layout.onlyComposite = true
  if (!editor.temporary) {
    layout.panels = layout.panels.map(p => ({ ...p, file: '', view: '' }))
    return { layout, spout: { mode: 'senders' } }
  }
  layout.keepDollyPose = !editor.recoverDark
  const spout = { mode: 'dolly', nativeLocal: editor.nativeLocal, fast: editor.fast, skipBackup: !editor.backupEnabled }
  if (layout.panels.some(p => p.view === oppositeID) && !editor.registeredViews.some(v => v.id === oppositeID)) {
    spout.opposite = clone(editor.views.find(v => v.id === oppositeID))
  }
  return { layout: scheduledLayout(layout), spout }
}
