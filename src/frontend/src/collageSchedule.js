import { oppositeID, scheduledLayout, scheduleViews } from './collageModel.js'

const clone = value => JSON.parse(JSON.stringify(value))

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

export function scheduleProblem(editor) {
  const { timing, layout, sequential, temporary } = editor
  if (!Number.isInteger(timing.captureIntervalSec) || timing.captureIntervalSec < 10 || timing.captureIntervalSec > 86400) {
    return '撮影間隔は10〜86400秒の整数で指定してください。'
  }
  if (!Number.isSafeInteger(timing.initialDelaySec) || timing.initialDelaySec < 0) return '最初の待ち時間は0秒以上の整数で指定してください。'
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
  if (layout.panels.some(p => p.view === oppositeID) && !editor.app.autoCaptureViews.some(v => v.id === oppositeID)) {
    spout.opposite = clone(editor.views.find(v => v.id === oppositeID))
  }
  return { layout: scheduledLayout(layout), spout }
}
