import { hasPlayerBasis, isLastKnownBasis } from './oscText.js'
import { markRaw } from 'vue'
import { api } from './appApi.js'
import { collageSize, frameRatios, frameShape, centeredPanel, hasCustomCenter, collagePhotoPaths, photoLayout, distinctViewPlan, spoutViews, oppositeID, fillEmptyViews, followStep, preset, presets, remove, split, scheduledLayout, mapDollySenders, spoutSources } from './collageModel.js'
import { schedulePlan, scheduledEditor, scheduleProblem, timingDraft } from './collageSchedule.js'
import { webhookFor } from './automationRules.js'
import { intervalLabel } from './connectionAdvice.js'
import { panelRegions } from './collageGeometry.js'
import { cameraBasis, CameraFields, cameraPose } from './cameraFields.js'
import { CameraPreview } from './cameraPreview.js'

const presetLayouts = presets.map(name => ({ name, cuts: preset(name).cuts }))
const storageKey = 'clip.collage.v1'
const recentKey = 'clip.collage.recent.v1'
const photoKey = 'clip.collage.photos.v1'

function recentLayout(key) {
  try {
    const state = JSON.parse(localStorage.getItem(key))
    const l = state?.layout
    if (Array.isArray(l?.panels) && l.panels.length >= 2 && l.panels.length <= 7 &&
        Array.isArray(l.cuts) && l.cuts.length === l.panels.length - 1 &&
        [...l.panels, ...l.cuts].every(p => typeof p?.path === 'string')) return state
  } catch { /* Fall back to the scheduled layout if storage is unavailable. */ }
  return {}
}

const clone = value => JSON.parse(JSON.stringify(value))

function discordPost(config, automated, subject = '') {
  if (!webhookFor(config, automated ? 'autoCapture' : 'manual')) return 'Discordの投稿先が未設定'
  const target = automated && config.autoCapture.discord.webhookUrl ? '自動撮影用' : 'ふだんの投稿先'
  return subject + 'Discordに投稿（' + target + '）'
}

function hasCustomSources(panels) {
  const expected = mapDollySenders(panels, [...new Set(panels.map(p => p.sender).filter(Boolean))])
  return panels.some((p, i) => p.sender && (!p.view || p.sender !== expected[i]))
}

export const MultiCameraScreen = {
  name: 'MultiCameraScreen',
  inject: ['app'],
  components: { CameraFields, CameraPreview },
  data() {
    const request = this.app.multiCameraRequest
    const resume = request ? null : this.app.multiCameraDraft
    const config = this.app.state.config
    const files = request?.files || []
    const saved = resume || recentLayout(request?.mode === '画像' ? photoKey : recentKey)
    const editSchedule = request?.mode === '定期撮影' || request?.mode === '順次撮影'
    const fromSchedule = editSchedule || (!request && !resume && (!saved.layout || config.autoCapture?.schedule?.enabled))
    const recent = (fromSchedule && scheduledEditor(config)) || saved
    const mode = request && !editSchedule ? request.mode : recent.mode || (editSchedule ? '順次撮影' : 'Spout')
    const initial = files.length ? photoLayout(files, recent.layout) : clone(recent.layout || preset('メイン＋2'))
    Object.assign(initial, collageSize(initial, config.image))
    const timing = timingDraft(config.autoCapture?.schedule)
    const timingBase = JSON.stringify(timing)
    const manual = recent.manual ?? hasCustomSources(initial.panels)
    if (mode !== '画像' && !manual && !resume) fillEmptyViews(initial.panels, spoutViews(this.app.autoCaptureViews, recent.opposite))
    return {
      // Timer handles and receiver sessions use object identity to reject late replies.
      session: markRaw({ revision: 0, closed: false, previewing: false }),
      timing: resume?.timingBase === timingBase ? resume.timing : timing, savingSchedule: false,
      editing: resume?.editing || null, editBase: resume?.editBase || '', editError: '', savingView: false,
      mapping: [], missing: [], picking: false, timingExpanded: resume?.timingExpanded ?? (timing.initialDelaySec !== 0 || !timing.captureOnStart), guides: resume?.guides ?? false, opening: false,
      autoOpen: recent.autoOpen === true, undoStack: resume?.undoStack || [], redoStack: resume?.redoStack || [], showNumbers: resume?.showNumbers ?? true, fast: recent.fastOptIn === true, lastSenders: [],
      presets, presetIcons: { '2列': 'cols2', '3列': 'cols3', '4列': 'cols4', '田の字': 'quad', 'メイン＋2': 'grid', '斜め分割': 'tilt' },
      oppositeID, layout: initial, manual, autoPrepare: recent.autoPrepare === true,
      follow: recent.follow !== false, followStatus: '', pending: false, preparedKey: '',
      mode, active: !files.length && initial.panels[recent.active] ? recent.active : 0,
      divider: initial.cuts[recent.divider] ? recent.divider : 0, preview: '', message: '', error: '',
      history: [], senders: [], opposite: recent.opposite || null, saved: {}, title: recent.title || '', storageError: '',
      nativeLocal: recent.nativeLocal === true, autoLoop: recent.autoLoop !== false, monitoring: false, loopStatus: '', searching: false, setup: resume?.setup || null, dollyStatus: '', backupEnabled: recent.backupEnabled !== false, temporary: recent.temporary ?? !manual,
      recoverDark: recent.recoverDark !== false,
      live: false, busy: !!resume?.editing, metrics: '', parkingFeedback: resume?.parkingFeedback || '',
      frameRatios
    }
  },
  computed: {
    scheduled() { return Boolean(this.app.state.config.scheduledCollage) },
    timerRunning() { return Boolean(this.app.state.config.autoCapture.schedule.enabled) },
    timerStatus() {
      if (!this.timerRunning && !this.scheduled) return 'カメラと共通'
      const interval = intervalLabel(this.app.state.config.autoCapture.schedule.captureIntervalSec)
      return this.app.captureTarget + ' ・ ' + interval
    },
    timerProblem() { return this.mode === '画像' ? '' : scheduleProblem(this) },
    firstShot() {
      if (this.timerRunning || this.timerProblem || this.mode === '画像') return ''
      const timing = this.timing
      const delay = timing.initialDelaySec + (timing.captureOnStart ? 0 : timing.captureIntervalSec)
      return delay ? '初回は' + delay + '秒後。' : '開始時にも撮影。'
    },
    timerHint() {
      if (this.mode === '画像') return '画像の編集中も撮影を続けます。'
      const { config } = this.app.state
      const { discord } = config.autoCapture
      const subject = this.sequential ? (this.layout.onlyComposite ? '合成画像のみを' : '両方を') : ''
      const post = discord.enabled && discord.includeImages ? '・' + discordPost(config, true, subject) : ''
      if (this.sequential) return '「自動撮影」で各構図と合成画像を保存' + post + '。'
      const output = '「自動撮影」で合成画像を保存' + post
      if (!this.temporary) return output + '。指定した送信元だけを受信します。'
      return output + '。' + (this.backupEnabled ? '毎回Dolly経路をバックアップし、撮影後に退避します。' : '毎回Dolly経路を上書きし、撮影後に退避します。')
    },
    navigationLocked() { return this.savingSchedule || this.savingView || (this.busy && !this.editing) },
    ...cameraBasis,
    outputHint() {
      const config = this.app.state.config
      const posting = this.sequential ? config.autoCapture.discord.enabled && config.autoCapture.discord.includeImages : config.output.uploadDiscord
      const local = this.sequential || config.output.saveLocal
      const actions = [local && '端末に保存', posting && discordPost(config, this.sequential)].filter(Boolean)
      return (this.mode === 'Spout' ? '単発撮影は' : '') + (this.sequential ? '「自動撮影」' : '「手で入れた画像」') + 'の設定で' + (actions.join('・') || '保存先を選んでください') + '。'
    },
    views() {
      const source = this.app.autoCaptureViews
      return spoutViews(source, this.opposite)
    },
    previewHint() {
      if (this.mode === 'Spout' && this.temporary && !this.viewsReady) return '「構図と送信元」で各枠の構図を選択してください。'
      if (!this.missing.length) return ''
      if (this.missing.length === this.layout.panels.length) {
        if (this.mode === 'Spout' && this.canInspect) return '「映像確認」で撮影前にプレビューできます。保存・投稿はしません。'
        if (this.mode === '画像') return ''
      }
      return '枠' + this.missing.join('、') + 'は調整用です。グリッドとガイドは出力されません。'
    },
    activePreset() {
      const cuts = this.layout.cuts
      return presetLayouts.find(layout => layout.cuts.length === cuts.length &&
        layout.cuts.every((c, i) => c.path === cuts[i].path && c.horizontal === cuts[i].horizontal &&
          c.position === cuts[i].position && c.tilt === cuts[i].tilt))?.name
    },
    customCenters() { return this.layout.panels.some(hasCustomCenter) },
    placement() {
      const m = this.mapping[this.active]
      return this.panel.target || { x: m?.panelX ?? .5, y: m?.panelY ?? .5 }
    },
    panel() { return this.layout.panels[this.active] },
    line() { return this.layout.cuts[this.divider] },
    shotKey() { return JSON.stringify([this.mode, ...this.layout.panels.map(p => p.view)]) },
    viewCount() { return new Set(this.layout.panels.map(p => p.view).filter(Boolean)).size },
    viewPlan() { return distinctViewPlan(this.layout.panels, this.views) },
    sharedPairs() { return this.viewPlan.shared.map(([a,b]) => '枠' + a + 'と' + b).join('、') },
    regions() { return panelRegions(this.layout) },
    sequential() { return this.mode === '順次撮影' },
    paired() { return this.mode === 'Spout' && !this.manual && this.viewCount > 4 },
    passNumbers() {
      const views = [...new Set(this.layout.panels.map(p => p.view))]
      return this.layout.panels.map(p => views.indexOf(p.view) < 4 ? 1 : 2)
    },
    dollyReady() { return this.viewsReady },
    viewsReady() {
      return this.layout.panels.every(p => this.views.some(v => v.id === p.view && p.view))
    },
    canInspect() {
      // 一覧に出ない保存済みの送信元も、名前を指定すれば受信できる場合がある。
      return this.validSenders || (this.manual && !this.temporary && this.layout.panels.every(p => p.sender?.trim()))
    },
    validSenders() {
      if (this.temporary) return this.viewsReady
      if (this.paired && (!this.monitoring || this.preparedKey !== this.shotKey)) return false
      const names = new Set(this.layout.panels.map(p => p.sender))
      return [...names].every(n => n && this.senders.includes(n))
    },
    frameShape() { return frameShape(this.layout) }
  },
  watch: {
    navigationLocked: {
      flush: 'sync',
      handler(value) { this.app.multiCameraBusy = value }
    },
    shotKey() {
      this.lastSenders = []
      if (this.mode === 'Spout' && this.autoPrepare && !this.manual && this.dollyReady) this.queuePreparation()
      else this.endMonitoring()
    },
    autoPrepare(enabled) {
      this.remember()
      if (enabled) { this.manual = false; this.queuePreparation() }
      else this.cancelPreparation()
    },
    autoOpen: 'remember', fast: 'remember', temporary: 'remember', backupEnabled: 'remember', follow: 'remember', manual: 'remember',
    active: 'remember', divider: 'remember', nativeLocal: 'remember', autoLoop: 'remember', title: 'remember', recoverDark: 'remember',
    layout: { deep: true, handler() { this.remember(); this.refresh() } },
    mode() {
      this.cancelOpening()
      this.picking = false
      this.preview = ''
      this.refresh()
      if (this.sequential || (this.mode === 'Spout' && !this.manual)) fillEmptyViews(this.layout.panels, this.views)
      if (this.mode === 'Spout') {
        this.sources()
      }
    }
  },
  beforeUnmount() {
    this.app.multiCameraDraft = clone({
      ...this.editorState(), mode: this.mode, editing: this.editing, editBase: this.editBase,
      timing: this.timing, timingExpanded: this.timingExpanded, timingBase: JSON.stringify(timingDraft(this.app.state.config.autoCapture?.schedule)),
      undoStack: this.undoStack, redoStack: this.redoStack, showNumbers: this.showNumbers,
      guides: this.guides, parkingFeedback: this.parkingFeedback, setup: this.setup
    })
    this.remember()
    this.session.closed = true
    this.session.unsubscribeParking?.()
    window.removeEventListener('keydown', this.onKey)
    this.cancelOpening()
    clearTimeout(this.session.timer)
    this.endMonitoring()
    if (this.live) {
      this.live = false
      void api.StopCollageStream().catch(() => {})
    }
    void api.ClearCollagePreview().catch(() => {})
    this.app.multiCameraBusy = false
  },
  async mounted() {
    this.app.multiCameraRequest = null
    this.app.multiCameraDraft = null
    window.addEventListener('keydown', this.onKey)
    this.session.unsubscribeParking = window.runtime?.EventsOn?.('collage:parking', message => {
      if (!this.session.closed) this.parkingFeedback = message
    })
    void this.renderPreview()
    if (this.mode === 'Spout') void this.sources()
    if (!this.editing && !this.timerRunning && this.mode === 'Spout' && this.autoOpen && (this.temporary || this.manual)) {
      this.opening = true
      this.session.openingTimer = setTimeout(async () => {
        this.opening = false
        if (this.session.closed || this.timerRunning || this.mode !== 'Spout' || !this.autoOpen || this.busy || this.live || this.pending) return
        if (this.validSenders) await this.inspect()
      }, 1100)
    } else if (!this.editing && !this.timerRunning) this.queuePreparation(this.autoOpen)
    try {
      this.saved = JSON.parse(localStorage.getItem(storageKey) || '{}')
      this.history = [...new Set(collagePhotoPaths(await this.app.loadHistory() || []))]
    } catch (e) { this.error = String(e) }
  },
  methods: {
    ...cameraPose,
    onKey(event) {
      if (this.app.dialogOpen) return
      if (this.editing) {
        if (event.key === 'Escape') this.closeView()
        return
      }
      if (event.key === 'Escape') this.picking = false
      if (!(event.ctrlKey || event.metaKey) || event.altKey || event.target.closest?.('textarea,input[type=text],input:not([type]),[contenteditable]')) return
      const key = event.key.toLowerCase()
      if (key !== 'z' && key !== 'y') return
      event.preventDefault()
      this.travel(key === 'z' && !event.shiftKey)
    },
    dropFiles(paths) {
      if (this.live || this.busy || this.app.dialogOpen) return
      if (this.mode !== '画像') {
        this.app.showToast('写真を配置するには「画像」に切り替えてください。')
        return
      }
      const files = paths.filter(p => /\.(png|jpe?g|webp)$/i.test(p))
      if (!files.length) return
      this.checkpoint()
      files.slice(0, this.layout.panels.length - this.active).forEach((file, i) => {
        this.layout.panels[this.active + i].file = file
      })
    },
    cancelOpening() {
      clearTimeout(this.session.openingTimer)
      this.opening = false
    },
    togglePicking() {
      this.cancelOpening()
      this.picking = !this.picking
      if (this.picking) this.$refs.stage?.scrollIntoView({ block: 'nearest' })
    },
    selectPoint(i, event) {
      if (this.busy || this.live) return
      this.cancelOpening()
      this.active = i
      if (!this.picking || !this.mapping[i]) return
      // The polygon bounds use the same panel-local axes as the renderer.
      const rect = event.currentTarget.getBoundingClientRect()
      if (!rect.width || !rect.height) return
      const unit = v => Math.max(0, Math.min(1, v))
      this.checkpoint()
      this.placeCenter({
        x: unit((event.clientX - rect.left) / rect.width),
        y: unit((event.clientY - rect.top) / rect.height)
      })
    },
    placeCenter(target) {
      Object.assign(this.panel, { target, x: 0, y: 0, focusX: 0, focusY: 0 })
      this.picking = false
      this.guides = true
    },
    setPlacement(k, event) {
      this.placeCenter({ ...this.placement, [k]: Number(event.target.value) / 100 })
    },
    resetCenter() {
      this.checkpoint()
      this.picking = false
      this.guides = true
      Object.assign(this.panel, centeredPanel(this.panel), { zoom: 1 })
    },
    resetCenters() {
      if (!this.customCenters || this.busy || this.live) return
      this.cancelOpening()
      this.checkpoint()
      this.picking = false
      this.layout.panels = this.layout.panels.map(p => centeredPanel(p))
    },
    setCenterMode(event) {
      this.checkpoint()
      this.placeCenter(null)
      this.panel.safeCenter = event.target.value === 'safe'
      this.panel.areaCenter = event.target.value === 'area'
    },
    snapshot() {
      const { layout, active, divider, manual, title } = this
      return clone({ layout, active, divider, manual, title })
    },
    checkpoint() {
      this.undoStack.push(this.snapshot())
      if (this.undoStack.length > 60) this.undoStack.shift()
      this.redoStack.length = 0
    },
    beginAdjustment(event) {
      if (!['range', 'color'].includes(event.target.type) || this.session.adjusting === event.target) return
      this.cancelOpening()
      this.checkpoint()
      this.session.adjusting = event.target
    },
    endAdjustment() { this.session.adjusting = null },
    travel(back) {
      const from = back ? this.undoStack : this.redoStack
      if (this.busy || this.live || !from.length) return
      this.cancelOpening()
      this.picking = false
      this.endAdjustment()
      const to = back ? this.redoStack : this.undoStack
      to.push(this.snapshot())
      Object.assign(this, from.pop())
      Object.assign(this.layout, collageSize(this.layout, this.app.state.config.image))
      if (this.temporary) this.manual = false
      if (this.session.monitor) this.session.monitor.manual = this.manual
    },
    cancelPreparation() {
      clearTimeout(this.session.prepareTimer)
      this.session.prepareTimer = null
      if (this.pending) this.dollyStatus = ''
      this.pending = false
    },
    queuePreparation(previewPair = false) {
      this.cancelPreparation()
      if (this.session.closed || this.mode !== 'Spout' || this.temporary || !this.autoPrepare || this.manual || !this.dollyReady || this.live) return
      this.pending = true
      const run = async () => {
        const ticket = this.session.prepareTimer
        if (this.session.closed || !this.pending) return
        if (this.searching || this.busy) { this.queuePreparation(previewPair); return }
        const local = this.layout.panels.some(p => this.views.some(v => v.id === p.view && v.coordinateSpace === 'player_local'))
        if (!this.nativeLocal && local) {
          try {
            const snapshot = await api.GetLatestPlayerLocalBasis()
            if (this.session.closed || this.session.prepareTimer !== ticket) return
            if (snapshot.source === 'avatar_osc' && !hasPlayerBasis(snapshot)) {
              this.dollyStatus = 'AvatarBeacon受信待ち。受信すると自動で準備します。'
              this.session.prepareTimer = setTimeout(run, 1200)
              return
            }
          } catch (e) {
            if (this.session.prepareTimer !== ticket) return
            this.pending = false
            this.dollyStatus = String(e)
            return
          }
        }
        this.pending = false
        if (!this.busy && !this.live && this.mode === 'Spout') void this.prepareDolly(true, false, false, previewPair)
      }
      this.session.prepareTimer = setTimeout(run, 850)
    },
    editorState() {
      const { layout, active, divider, title, autoLoop, nativeLocal, autoPrepare, follow, manual, opposite, backupEnabled, temporary, fast, autoOpen } = this
      return { mode: this.mode, layout, active, divider, title, autoLoop, nativeLocal, autoPrepare, follow, manual, opposite, backupEnabled, temporary, fastOptIn: fast, autoOpen, recoverDark: this.recoverDark }
    },
    remember() {
      try {
        const key = this.mode === '画像' ? photoKey : recentKey
        localStorage.setItem(key, JSON.stringify(this.editorState()))
        this.storageError = ''
      } catch { this.storageError = 'この端末に配置を自動保存できません。' }
    },
    async editView(index) {
      if (!this.views.length) return
      this.active = index
      this.picking = false
      this.cancelOpening()
      this.busy = true
      await this.endMonitoring()
      this.editError = ''
      this.editBase = JSON.stringify(this.views.find(v => v.id === this.panel.view) || this.views[0])
      this.editing = JSON.parse(this.editBase)
      await this.$nextTick()
      this.$refs.editor?.focus()
    },
    closeView() {
      if (this.savingView) return
      this.editing = null
      this.editBase = ''
      this.busy = false
      this.refresh()
    },
    async saveView() {
      const view = this.editing
      this.savingView = true
      try {
        if (view.id === oppositeID) this.opposite = view
        else await this.app.saveCollageView(view, this.editBase)
        if (this.panel.view !== view.id) {
          this.checkpoint()
          this.panel.sender = ''
          this.panel.view = view.id
        }
        this.remember()
        this.savingView = false
        this.closeView()
        await this.$nextTick()
        this.message = view.id === oppositeID ? 'マルチカメラ用の構図をこの端末に保存しました。' : 'カメラの構図を保存しました。'
        this.queuePreparation()
      } catch (e) { this.editError = String(e) }
      finally { this.savingView = false }
    },
    replace(next) {
      this.cancelOpening()
      this.picking = false
      this.active = this.divider = 0
      this.layout = Object.assign(next, collageSize(next, this.app.state.config.image))
    },
    setShape(shape) {
      this.checkpoint()
      Object.assign(this.layout, collageSize(this.layout, this.app.state.config.image, shape))
    },
    use(name) {
      this.checkpoint()
      const next = preset(name, this.layout)
      if (this.mode === '順次撮影' || (this.mode === 'Spout' && !this.manual)) fillEmptyViews(next.panels, this.views)
      this.replace(next)
    },
    divide(horizontal, tilt = 0) {
      if (this.layout.panels.length >= 7) return
      this.cancelOpening()
      this.picking = false
      this.checkpoint()
      split(this.layout, this.active, horizontal, 0.5, tilt)
      if (this.mode === '順次撮影' || (this.mode === 'Spout' && !this.manual)) {
        Object.assign(this.layout.panels[this.active + 1], { view: '', sender: '' })
        fillEmptyViews(this.layout.panels, this.views)
      }
      this.divider = this.layout.cuts.length - 1
    },
    drop() {
      this.checkpoint()
      remove(this.layout, this.active)
      this.replace(this.layout)
    },
    save() {
      try {
        const updated = { ...this.saved, [this.title.trim()]: { ...clone(this.layout), manual: this.manual } }
        localStorage.setItem(storageKey, JSON.stringify(updated))
        this.saved = updated
        this.message = 'レイアウトを保存しました'
      } catch (e) { this.error = String(e) }
    },
    load(event) {
      if (!event.target.value) return
      this.checkpoint()
      this.title = event.target.value
      const saved = clone(this.saved[this.title])
      this.manual = !this.temporary && (saved.manual ?? hasCustomSources(saved.panels))
      this.replace(saved)
      event.target.value = ''
    },
    async choose() {
      const target = this.panel
      try {
        const file = await api.ChooseCollageFile()
        if (file) { this.checkpoint(); target.file = file }
      }
      catch (e) { this.error = String(e) }
    },
    async separateViews() {
      const { changes } = this.viewPlan
      if (!changes.length) return
      this.checkpoint()
      this.manual = false
      for (const change of changes) {
        const panel = this.layout.panels[change.index]
        panel.view = change.view
        panel.sender = ''
      }
      await this.$nextTick()
      if (!this.autoPrepare && !this.temporary) this.dollyStatus = '構図を変更しました。「撮影準備」で反映してください。'
    },
    async autoSetup() {
      this.cancelOpening()
      if (this.busy || this.live || !this.views.some(v => v.enabled)) return
      this.busy = true
      this.lastSenders = []
      try {
        this.fillViews()
        await this.$nextTick()
        this.cancelPreparation()
        if (this.temporary) {
          if (await this.inspect()) this.dollyStatus = 'おまかせ設定完了 ・ ' + this.viewCount + '視点を確認しました。保存・投稿はしていません。'
        } else {
          await this.prepareDolly(true, false, true, true)
        }
      } finally { this.busy = false }
    },
    fillViews() {
      this.checkpoint()
      this.manual = false
      const choices = this.views.filter(v => v.enabled).sort((a,b) => (a.sortOrder ?? 0) - (b.sortOrder ?? 0))
      if (!choices.length) return
      this.layout.panels.forEach((p, i) => {
        p.view = choices[i % choices.length].id
        p.sender = ''
      })
      this.dollyStatus = ''
      this.queuePreparation()
    },
    async detect() {
      const status = await api.ListSpoutSenders()
      this.app.rememberSpoutStatus(status)
      this.senders = spoutSources(status.senders)
      return status.message
    },
    async sources(assign = false) {
      if (this.searching || this.temporary) return
      this.searching = true
      try {
        const message = await this.detect()
        if (this.session.closed || this.mode !== 'Spout' || this.temporary) return
        const panels = this.layout.panels
        if (assign || panels.every(p => !p.sender)) {
          if (!assign && this.senders.length === 1 && !this.autoPrepare && !this.paired) this.share(this.senders[0])
          else if (this.dollyReady) { if (this.session.monitor) this.session.monitor.manual = false; this.manual = false; this.assignDetected() }
          else if (this.senders.length === 1 && !panels.some(p => p.view)) {
            this.share(this.senders[0])
          }
        }
        await this.$nextTick()
        this.message = message
      } catch (e) { this.error = String(e) }
      finally { this.searching = false }
    },
    share(sender) {
      this.layout.panels.forEach(p => { p.sender = sender })
    },
    assignDetected() {
      const names = mapDollySenders(this.layout.panels, this.senders)
      this.layout.panels.forEach((p, i) => { p.sender = names[i] })
      return names.every(Boolean)
    },
    endMonitoring() {
      this.cancelPreparation()
      this.followStatus = this.preparedKey = ''
      if (!this.session.monitor) return
      clearTimeout(this.session.monitor.timer)
      this.session.monitor = null
      this.monitoring = false
      this.loopStatus = this.dollyStatus = ''
      return api.EndCollageLoop().catch(e => { this.error = String(e) })
    },
    changeView(panel) {
      if (this.sequential) return
      panel.sender = ''
      this.manual = false
      this.dollyStatus = ''
    },
    manualSender() {
      this.cancelPreparation()
      this.manual = true
      if (this.session.monitor) { this.session.monitor.manual = true; this.session.monitor.ready = false }
    },
    async checkFollow(session) {
      if (!this.follow || !session.basis || session.manual) {
        this.followStatus = this.follow && !session.basis && !this.nativeLocal ? '手動基準・ワールド構図は固定' : ''
        return false
      }
      const sample = await api.GetLatestPlayerLocalBasis()
      if (this.session.closed || this.session.monitor !== session || !this.follow || session.manual || this.pending || this.busy || this.searching) return false
      const action = followStep(session, sample, performance.now())
      this.followStatus = isLastKnownBasis(sample) ? '前回の位置と向きを使用中' :
        action === 'waiting' ? 'AvatarBeacon受信待ち ・ 前の構図を維持' :
        action === 'steady' ? '頭の位置・向きを追従中' : '移動を検出しました'
      if (action !== 'reload') return false
      this.followStatus = '全視点を更新中…'
      await this.prepareDolly(true, true)
      return true
    },
    async watchSenders(session) {
      if (this.session.closed || this.session.monitor !== session) return
      try {
        if (this.searching || this.busy || this.pending) return
        if (session.ready && await this.checkFollow(session)) return
        if (this.session.closed || this.session.monitor !== session || this.pending || this.busy || this.searching) return
        if (session.ready && performance.now() < session.nextScan) return
        session.nextScan = performance.now() + 3500
        const [status, loop] = await Promise.all([
          api.ListSpoutSenders(), this.autoLoop ? api.CollageLoopStatus() : ''
        ])
        if (this.session.closed || this.session.monitor !== session || this.searching || this.busy || this.pending) return
        this.loopStatus = loop
        this.app.rememberSpoutStatus(status)
        this.senders = spoutSources(status.senders)
        const panels = this.layout.panels
        const names = session.manual ? panels.map(p => p.sender) : mapDollySenders(panels, this.senders)
        const missing = names.some(name => !name || !this.senders.includes(name))
        if (missing) {
          const disconnect = session.ready && this.live
          session.ready = false
          if (disconnect) await api.StopCollageStream()
          if (this.session.closed || this.session.monitor !== session) return
          if (session.hadInputs) {
            session.hadInputs = false
            await api.ClearCollagePreview()
            this.refresh()
          }
          const found = new Set(names.filter(n => n && this.senders.includes(n))).size
          this.dollyStatus = 'Sender ' + found + '/' + (this.paired ? 4 : this.viewCount) + ' ・ 自動再接続中。VRChatのSpoutをオンにし、Dollyの時間ベース・複数配信と再生状態を確認してください。'
          return
        }
        session.hadInputs = true
        const changed = panels.some((p, i) => p.sender !== names[i])
        if (session.ready && !changed) return
        session.ready = false
        if (changed && this.live) {
          await api.StopCollageStream()
          if (this.session.closed || this.session.monitor !== session) return
        }
        if (changed) panels.forEach((p, i) => { p.sender = names[i] })
        this.dollyStatus = 'Senderを検出しました。映像を確認中…'
        await this.$nextTick()
        if (this.session.closed || this.session.monitor !== session) return
        if (this.paired && session.previewPair) {
          session.previewPair = false
          if (!await this.inspect()) {
            session.ready = true
            this.dollyStatus = '映像確認に失敗しました。設定を確認して再試行してください。'
            return
          }
        }
        if (!this.live && !this.paired && !(await this.inspect())) {
          this.dollyStatus = '映像の受信を再試行中…'
          return
        }
        if (this.session.monitor !== session) return
        session.ready = true
        this.dollyStatus = this.paired ? '撮影準備完了 ・ 4台で2回撮影します。「映像確認」で2回分をプレビューできます。' : '撮影準備完了 ・ ' + new Set(names).size + '視点。映像で構図を確認してください。'
      } catch (e) {
        if (this.session.monitor === session) {
          session.ready = false
          this.dollyStatus = 'Senderを再確認中… ' + String(e)
        }
      } finally {
        if (!this.session.closed && this.session.monitor === session) {
          session.timer = setTimeout(() => this.watchSenders(session), session.ready ? 550 : 1500)
        }
      }
    },
    async setTemporary(enabled) {
      this.cancelOpening()
      if (!enabled) {
        this.temporary = false
        this.dollyStatus = ''
        void this.sources()
        this.queuePreparation()
        return
      }
      this.cancelPreparation()
      if (this.app.dollyRunning) return this.parkDolly()
      await this.endMonitoring()
      this.temporary = true
      this.manual = false
      fillEmptyViews(this.layout.panels, this.views)
      this.dollyStatus = ''
    },
    async parkDolly() {
      this.cancelOpening()
      this.parkingFeedback = ''
      this.busy = true
      this.error = ''
      try {
        await this.endMonitoring()
        this.dollyStatus = 'Dollyを退避しています…'
        const backup = await api.ParkCollageDolly(this.backupEnabled)
        if (backup) this.setup = { backup: this.setup?.backup || backup }
        this.app.dollyRunning = false
        this.temporary = true
        this.manual = false
        this.dollyStatus = 'Dollyを停止し、退避を指示しました。カメラは開いたままです。'
      } catch (e) {
        this.dollyStatus = ''
        this.error = String(e)
      } finally { this.busy = false }
    },
    async captureSpout(preview) {
      const layout = { ...this.layout, keepDollyPose: !this.recoverDark }
      if (this.temporary) {
        this.parkingFeedback = ''
        this.dollyStatus = 'Dollyを準備して撮影し、終了後に退避します…'
        try {
          const frame = await api.CaptureTemporaryDolly(layout, this.views, this.nativeLocal, this.backupEnabled, preview, this.fast)
          this.lastSenders = frame.senders || []
          if (frame.backup) this.setup = { backup: frame.backup }
          return frame
        } finally { this.dollyStatus = '' }
      }
      if (this.paired || (!this.manual && this.monitoring && this.setup?.path && this.preparedKey === this.shotKey && this.recoverDark)) {
        return api.CaptureDollyPair(layout, this.setup.path, preview, this.fast)
      }
      return preview ? api.PreviewSpoutCollage(this.layout) : api.SpoutCollage(this.layout, false)
    },
    async inspect() {
      this.cancelOpening()
      clearTimeout(this.session.timer)
      this.busy = true
      this.error = this.message = this.metrics = ''
      this.session.revision++
      try {
        const names = this.manual && !this.temporary ? this.layout.panels.map(p => p.sender) : []
        const frame = await this.captureSpout(true)
        if (names.length) this.senders = [...new Set([...this.senders, ...names])]
        this.preview = frame.preview
        this.metrics = ['受信差 ' + frame.differenceMs + ' ms', frame.dollyFeedback].filter(Boolean).join(' ・ ')
        return true
      } catch (e) {
        this.error = String(e)
        this.lastSenders = []
        await api.ClearCollagePreview()
      } finally {
        this.busy = false
        if (!this.session.closed) void this.renderPreview()
      }
    },
    async prepareDolly(start, tracking = false, restart = false, previewPair = false) {
      this.cancelPreparation()
      // Explicit preparation must also work after a stop in VRChat itself.
      const previous = start && !restart && this.session.monitor && !this.session.monitor.manual ? this.setup : null
      const originalBackup = restart && this.session.monitor && this.setup?.backup
      this.busy = true
      this.session.revision++
      this.error = this.message = this.dollyStatus = ''
      if (start) this.metrics = this.preparedKey = ''
      try {
        const ids = this.layout.panels.map(p => p.view)
        if (start) {
          if (previous) {
            clearTimeout(this.session.monitor.timer)
            this.session.monitor.ready = false
            if (this.live) await api.StopCollageStream()
          } else await this.endMonitoring()
        }
        this.dollyStatus = previous ? 'カメラ経路を更新しています…' : start ? 'Dollyを停止して構図を設定しています…' : 'JSONを書き出しています…'
        const result = await api.PrepareCollageDolly(ids, start, !this.backupEnabled, this.autoLoop, this.views, this.nativeLocal, previous?.path || '')
        if (previous) result.backup = previous.backup
        else if (originalBackup) result.backup = originalBackup
        this.setup = result
        if (start && !result.warning) this.app.dollyRunning = true
        if (!start) {
          this.dollyStatus = '経路を保存しました。パスをコピーしてVRChatのDollyで読み込めます。'
          return
        }
        if (this.setup.warning) {
          await this.endMonitoring()
          this.dollyStatus = this.setup.warning
          return
        }
        this.manual = false
        if (!tracking) this.share('')
        this.dollyStatus = '再生指示を送信しました。Senderを検出中…'
        this.monitoring = true
        this.preparedKey = this.shotKey
        this.session.monitor = { ready: false, manual: false, previewPair, basis: result.basis, started: performance.now() }
        this.followStatus = ''
        const session = this.session.monitor
        session.timer = setTimeout(() => this.watchSenders(session), 300)
      } catch (e) {
        if (start) await this.endMonitoring()
        this.dollyStatus = String(e)
      }
      finally { this.busy = false }
    },
    async stopDolly() {
      this.cancelPreparation()
      try {
        this.busy = true
        await this.endMonitoring()
        await api.StopCollageDolly()
        this.app.dollyRunning = false
        this.dollyStatus = 'Dollyに停止指示を送りました。'
      } catch (e) { this.dollyStatus = String(e) }
      finally { this.busy = false }
    },
    async copyPath(path) {
      try { await api.CopyText(path); this.message = 'パスをコピーしました' }
      catch (e) { this.error = String(e) }
    },
    refresh() {
      clearTimeout(this.session.timer)
      this.session.revision++
      this.error = this.message = this.metrics = ''
      if (!this.session.previewing && !this.navigationLocked) this.session.timer = setTimeout(() => this.renderPreview(), 0)
    },
    async renderPreview() {
      if (this.session.closed || this.live || this.navigationLocked || this.session.previewing) return
      const request = this.session.revision
      this.session.previewing = true
      const l = clone(this.layout)
      if (this.mode !== '画像') l.panels.forEach(p => { p.file = '' })
      try {
        const result = await api.PreviewCollageEdit(l, this.mode, this.manual)
        if (!this.session.closed && !this.live && !this.navigationLocked && (request === this.session.revision || this.session.adjusting)) {
          this.preview = result.preview
          this.mapping = result.mapping
          this.missing = result.missing
        }
      } catch (e) { if (!this.session.closed && request === this.session.revision) { this.preview = ''; this.error = String(e) } }
      finally {
        this.session.previewing = false
        if (!this.session.closed && request !== this.session.revision) this.session.timer = setTimeout(() => this.renderPreview(), 0)
      }
    },
    async schedule(apply, start = false) {
      if (this.savingSchedule || this.busy || this.live || this.mode === '画像') return
      this.cancelOpening()
      this.savingSchedule = this.busy = true
      this.error = ''
      try {
        const plan = apply ? schedulePlan(this) : { layout: null, spout: null }
        const timing = apply ? { ...this.timing } : null
        if (start && timing) timing.enabled = true
        if (apply) await api.PreviewCollage(plan.layout)
        if (await this.app.applyScheduledCollage(plan.layout, plan.spout, timing)) {
          this.timing = timingDraft(this.app.state.config.autoCapture.schedule)
        }
      } catch (e) { this.error = String(e) }
      finally { this.busy = this.savingSchedule = false }
    },
    async stopTimer() {
      if (this.savingSchedule || !this.timerRunning) return
      this.savingSchedule = true
      try { await this.app.toggleAutoCapture() }
      finally { this.savingSchedule = false }
    },
    async exportImage() {
      this.cancelOpening()
      this.busy = true
      this.error = this.message = ''
      this.session.revision++
      try {
        let result
        if (this.sequential) {
          await this.endMonitoring()
          const sender = mapDollySenders([{ view: 'main' }], this.senders)[0]
          const results = await api.CaptureCollage(scheduledLayout(this.layout), this.views, sender, this.app.dollyRunning)
          this.app.dollyRunning = false
          result = results.find(item => item.error) || results.at(-1)
          this.preview = result?.thumbnail || ''
        } else if (this.mode === 'Spout') {
          const frame = await this.captureSpout(false)
          result = frame.result
          this.preview = frame.preview
          this.metrics = ['受信差 ' + frame.differenceMs + ' ms', frame.dollyFeedback].filter(Boolean).join(' ・ ')
        } else result = await api.ExportCollage(this.layout)
        this.app.state.history = await this.app.loadHistory()
        this.history = [...new Set(collagePhotoPaths(this.app.state.history || []))]
        if (!result || result.error) throw new Error(result?.error || '撮影結果がありません。')
        if (this.mode === '画像') this.preview = this.preview || result.thumbnail
        this.message = [result.outputPath, result.url].filter(Boolean).join(' / ')
      } catch (e) {
        this.error = String(e)
        if (this.mode === 'Spout') await api.ClearCollagePreview()
      }
      finally {
        this.busy = false
        if (this.mode === 'Spout' && !this.session.closed) void this.renderPreview()
      }
    },
    async stream() {
      this.live = true
      this.error = this.message = this.preview = ''
      this.session.revision++
      let start = performance.now(), frames = 0
      while (this.live && !this.session.closed) {
        if (this.session.monitor && !this.session.monitor.ready) {
          await new Promise(resolve => setTimeout(resolve, 300))
          continue
        }
        try {
          const frame = await api.SpoutCollage(this.layout, true)
          if (!this.live || this.session.closed) break
          this.preview = frame.preview
          this.error = ''
          frames++
          const elapsed = performance.now() - start
          this.metrics = (1000 * frames / elapsed).toFixed(1) + ' fps ・ 受信差 ' + frame.differenceMs + ' ms'
          if (elapsed > 2000) { start = performance.now(); frames = 0 }
        } catch (e) {
          this.error = String(e) + '（再接続中）'
          this.preview = this.metrics = ''
          await new Promise(resolve => setTimeout(resolve, 1500))
        }
      }
      if (this.session.closed) return
      try { await api.StopCollageStream() }
      catch (e) { this.error = String(e) }
      finally { this.busy = false }
    },
    stop() { this.busy = true; this.live = false }
  },
  template: `
    <section class="collage" aria-label="マルチカメラ">
    <header class="cl-toolbar">
      <h2>マルチカメラ</h2>
      <fieldset :disabled="busy || live" class="cl-modes" aria-label="合成する素材">
        <button v-for="m in ['Spout','順次撮影','画像']" :key="m" :aria-pressed="m===mode" :class="{picked:m===mode}" @click="mode=m">{{m==='順次撮影'?'順次撮影（1台）':m}}</button>
      </fieldset>
      <span class="cl-description">複数の構図や写真を1枚にまとめる</span>
      <small role="status" :class="{failure:storageError,notice:app.toast && !storageError}" :title="storageError || app.toast || ''">{{storageError || app.toast || '配置は自動保存'}}</small>
    </header>
    <div class="cl-body">
      <section class="cl-preview" aria-label="プレビューと撮影">
        <div ref="stage" class="cl-stage">
          <div class="cl-canvas" :style="{'--ratio':layout.width/layout.height}">
            <img v-if="preview" :src="preview" alt="合成プレビュー">
            <span v-else>{{error ? 'プレビューなし' : '準備中…'}}</span>
            <template v-if="!live">
              <template v-if="guides || picking">
                <span v-for="m in mapping" class="cl-center" :style="{left:100*m.centerX+'%',top:100*m.centerY+'%'}"></span>
              </template>
              <svg aria-hidden="true" :viewBox="'0 0 '+layout.width+' '+layout.height" preserveAspectRatio="none">
                <template v-for="(r,i) in regions">
                  <polygon v-if="r" :points="r.points" :class="{selected:showNumbers && i===active, picking}" vector-effect="non-scaling-stroke" @click="selectPoint(i,$event)"/>
                </template>
              </svg>
              <template v-for="(r,i) in regions">
                <button v-if="r && showNumbers && !picking" class="cl-badge" :class="{picked:i===active}" :disabled="busy" :aria-label="'枠'+(i+1)+'を選択'"
                  :style="{'--badge-x':r.x*100+'%','--badge-y':r.y*100+'%'}" @click="active=i">{{i+1}}</button>
              </template>
            </template>
          </div>
        </div>
        <div class="cl-row cl-actions">
          <button v-if="mode==='Spout'" class="with-icon" :disabled="busy || live || pending || !canInspect" @click="inspect"><app-icon name="screen" />映像確認</button>
          <button class="with-icon cl-primary" :disabled="busy || live || (sequential ? !viewsReady : mode==='Spout' && (pending || !validSenders))" @click="exportImage"><app-icon :name="mode==='画像' ? 'photos' : 'camera'" />{{editing?'構図を編集中':busy && !savingSchedule?'処理中…':mode==='画像'?'合成して出力':sequential?'1台で順次撮影して出力':paired?'2回撮影して出力':'1組撮影して出力'}}</button>
          <button v-if="mode==='Spout' && !paired && !temporary" :disabled="busy || (!live && (pending || !validSenders))" :class="{ 'danger-button': live }" @click="live ? stop() : stream()">{{live?'配信停止':'Spout配信開始'}}</button>
          <small v-if="metrics">{{metrics}}</small>
        </div>
        <p>{{outputHint}}</p>
        <output aria-live="polite" :class="{failure:error}">{{error || message}}</output>
        <div v-if="picking && !live" class="cl-row cl-guides">
          <small>画像の中心を置きたい場所を枠内でクリックしてください。</small>
          <button :disabled="busy" @click="picking=false">位置指定をキャンセル</button>
        </div>
        <small v-if="!busy && !live && previewHint">{{previewHint}}</small>
        <small v-if="paired">4台で4＋{{viewCount-4}}視点 ・ 静止画専用 ・ {{fast?'高速切替・受信差の目標は約0.5秒':'通常切替・固定待機は約1.2秒'}}</small>
        <template v-if="sequential">
          <p><strong>{{viewCount}}視点を1台で順次撮影</strong>（VRC+不要）。同じ構図は1回だけ撮影します。異なる構図は撮影時刻がずれます。</p>
          <label><input type="checkbox" :disabled="busy" v-model="layout.onlyComposite">合成画像のみ投稿</label>
        </template>
        <p v-if="mode==='画像'">画像をドロップすると選択枠から順に配置します。同じ画像を複数の枠に指定できます。</p>
        <template v-if="mode==='Spout'">
          <div class="cl-row cl-backup">
            <label><input type="checkbox" v-model="backupEnabled" :disabled="busy || live">既存のDolly経路をバックアップ</label>
            <small :class="{failure:!backupEnabled}">{{backupEnabled?'保存失敗時は中止します。':'既存の経路を上書きします。'}}</small>
          </div>
          <output v-if="opening || dollyStatus" aria-live="polite">{{opening ? 'まもなく自動で映像を確認します。保存・投稿はしません。' : dollyStatus}}</output>
          <details class="cl-options cl-shooting">
            <summary>撮影の詳細<span>Dolly{{temporary?'を撮影時だけ起動':'を常時利用'}}{{fast?' ・ 高速':''}}</span></summary>
            <label v-if="temporary || manual"><input type="checkbox" :disabled="busy || live || timerRunning" v-model="autoOpen" @change="cancelOpening">開いたら映像確認{{timerRunning ? '（定期撮影中は休止）' : ''}}</label>
            <div class="cl-row cl-quick">
              <button class="with-icon" :disabled="busy || live || searching || !views.some(v=>v.enabled)" @click="autoSetup"><app-icon name="settings" />おまかせ設定・映像確認</button>
              <small>有効な構図を順に配置し、Dollyを再起動してSenderを割り当てます。保存・投稿なし。</small>
            </div>
            <label><input type="checkbox" v-model="fast" :disabled="busy || live">高速撮影（5〜7視点の経路切替を短縮）</label>
            <small>VRChat側のSpoutをオンにし、Dollyを時間ベース・Linear・イージングなし・複数配信にしてください。高速撮影は2組の静止経路を切り替えます。映像が切り替わらない場合は後半だけ通常の待ち時間で再取得します。</small>
            <label v-if="!manual"><input type="checkbox" v-model="recoverDark" :disabled="busy || live">固定Dollyで暗転した枠を再撮影</label>
            <small v-if="!manual && recoverDark">ほかの枠が明るく一部がほぼ黒いとき、前35cm・上45cmで再撮影します。上向きで枠全体がほぼ黒いときは真上57cmを先に試します。改善した画像だけを使い、登録位置や露出は変えません。位置を固定する場合はオフにしてください。</small>
            <div class="cl-row">
                <label><input type="checkbox" :checked="temporary" @change="setTemporary($event.target.checked)" :disabled="busy || live">撮影時だけDollyを起動</label>
                <button @click="parkDolly" :disabled="busy || live">Dollyを停止して退避</button>
                <label><input type="checkbox" v-model="autoPrepare" :disabled="busy || live">{{temporary?'常時利用に切り替えたら自動準備':'自動撮影準備'}}</label>
                <label v-if="!temporary"><input type="checkbox" v-model="follow" :disabled="nativeLocal">AvatarBeacon追従</label>
                <small>{{pending ? '撮影準備を開始します…' : manual ? '送信元を手動指定中' : followStatus}}</small>
            </div>
            <small v-if="temporary">映像確認・出力後は100m下の経路を読み込み、カメラ本体に退避位置を送ります。カメラは開いたままです。常時プレビュー・配信はチェックを外してください。</small>
            <output v-if="temporary && parkingFeedback" class="cl-parking" aria-live="polite"><strong>直近の退避時</strong><br>{{parkingFeedback}}</output>
          </details>
        </template>
        <details v-if="mode==='Spout'" class="cl-options cl-sources" :open="!temporary || !viewsReady">
          <summary>構図と送信元<span>{{layout.panels.length}}枠 / {{viewCount}}視点{{manual?' ・ 手動指定中':''}}</span></summary>
          <fieldset :disabled="busy || live" class="cl-dolly">
            <div class="cl-row" v-if="sharedPairs">
              <small>{{sharedPairs}}は同じ構図です。</small>
              <button v-if="viewPlan.changes.length && viewsReady" :disabled="searching" @click="separateViews">
                {{viewPlan.count}}視点に変更
              </button>
              <small v-if="viewPlan.changes.length && viewsReady">{{viewPlan.changes.map(c => '枠'+(c.index+1)+' → '+c.name).join('、')}}</small>
              <small v-else-if="viewsReady">視点を増やすには別の構図を有効にしてください。</small>
            </div>
            <div v-for="(p,i) in layout.panels" :key="p.path" class="cl-map">
              <button :class="{picked:active===i}" @click="active=i">{{i+1}}</button>
              <select :aria-label="'枠'+(i+1)+'の構図'" @change.capture="checkpoint" v-model="p.view" @change="changeView(p)">
                <option value="">構図なし</option><option v-for="v in views" :value="v.id">{{v.name || v.id}}</option>
              </select>
              <small v-if="temporary">{{paired ? passNumbers[i]+'回目 ・ ' : ''}}{{lastSenders[i] || '撮影時に割り当て'}}</small>
              <small v-else-if="paired">{{passNumbers[i]}}回目 ・ {{p.sender || '検出待ち'}}</small>
              <select v-else :aria-label="'枠'+(i+1)+'の送信元'" @change.capture="checkpoint" v-model="p.sender" @change="manualSender">
                <option value="">送信元を選択</option>
                <option v-if="p.sender && !senders.includes(p.sender)" :value="p.sender" disabled>{{p.sender}}（一覧外）</option>
                <option v-for="name in senders">{{name}}</option>
              </select>
              <button :aria-label="'枠'+(i+1)+'の構図を編集'" :disabled="!views.length" @click="editView(i)">編集</button>
            </div>
            <div class="cl-row">
              <button @click="fillViews" :disabled="!views.some(v => v.enabled)">有効な構図を順に配置</button>
              <template v-if="!temporary">
                <button v-if="paired" @click="checkpoint();manualSender();share('')">送信元を手動指定</button>
                <button @click="sources()" :disabled="searching">更新</button>
                <button @click="checkpoint();sources(true)" :disabled="searching || !dollyReady">再割り当て</button>
                <button v-if="!paired" @click="checkpoint();manualSender();share(senders.length===1 ? senders[0] : panel.sender)" :disabled="senders.length!==1 && !senders.includes(panel.sender)">全枠で共有</button>
              </template>
            </div>
            <small v-if="!temporary && senders.length===1">1つの映像を各枠で拡大・移動できます。別の角度は「順次撮影」で撮れます。</small>
            <small v-else>Dollyは同時に4視点まで。5〜7視点は自動割り当てで2回に分けます。OBS入力は ClipForVRChat Collage です。</small>
            <details class="cl-options"><summary>Camera Dolly 連携（VRC+）・詳細</summary>
              <p>VRChatでOSCを有効にし、Dollyを時間ベースにし、複数視点ではストリーミングを「複数」にしてください。全枠に構図を選ぶと、同じ構図は1視点にまとめます。追加カメラのズームは枠側で調整してください。</p>
              <p v-if="!temporary">「撮影準備」でDollyを自動停止し、構図ごとに経路を作って再生します。事前の停止は不要です。</p>
              <label>プレイヤー基準の構図<select v-model="nativeLocal" :disabled="monitoring">
                <option :value="false">通常撮影と同じ基準（推奨）</option>
                <option :value="true">Dollyのローカル座標</option>
              </select></label>
              <small>{{nativeLocal ? 'VRChat側の原点を使います。Y=0が足元になる場合があります。' : temporary ? '撮影時の頭または手動基準の高さがY=0です。' : '頭または手動基準の高さがY=0です。追従はAvatarBeaconの位置と左右の向きに合わせて経路を再生し直すため、一時的に映像が途切れます。'}} 自分を注視・スムージングはオフにします。</small>
              <template v-if="!temporary">
                <label><input type="checkbox" v-model="autoLoop" :disabled="monitoring">自動ループ（約60秒の終了通知で再生）</label>
                <small>VRChatの「繰り返す」も利用できます。確実に停止するには「Dolly停止」を押してください。</small>
                <div class="cl-row">
                  <button :disabled="!dollyReady || searching" @click="prepareDolly(true, false, true)">撮影準備</button>
                  <button v-if="viewCount<=4" :disabled="!dollyReady || monitoring" @click="prepareDolly(false)">JSON保存</button>
                  <button @click="stopDolly">Dolly停止</button>
                </div>
                <small v-if="loopStatus">{{loopStatus}}</small>
              </template>
            </details>
            <div v-if="setup" class="cl-row">
              <button v-if="setup.path" :title="setup.path" @click="copyPath(setup.path)">経路パスをコピー</button>
              <button v-if="setup.backup" :title="setup.backup" @click="copyPath(setup.backup)">バックアップ先をコピー</button>
            </div>
          </fieldset>
        </details>
      </section>
      <aside v-if="editing" ref="editor" tabindex="-1" class="cl-editor camera-props" aria-label="枠の構図を編集">
        <strong>枠{{active+1}} ・ {{editing.name || editing.id}}</strong>
        <camera-preview :view="editing" :pose="localPose(editing)" />
        <small>撮れる絵の予想です。{{ editing.id === oppositeID ? 'この端末の「マルチカメラ」だけに反映します。' : '保存するとカメラ画面と定期撮影にも反映します。' }}</small>
        <camera-fields :view="editing" :basis="basis" :disabled="savingView" />
        <output v-if="editError" class="failure">{{editError}}</output>
        <div class="cl-row">
          <button :disabled="savingView" @click="closeView">キャンセル</button>
          <button class="cl-primary" :disabled="savingView" @click="saveView">構図を保存</button>
        </div>
      </aside>
      <fieldset v-else class="cl-controls" :disabled="busy || live" @input.capture="beginAdjustment" @change.capture="endAdjustment" @focusout="endAdjustment">
        <div class="cl-row">
          <h3>レイアウト<span class="count-label">{{layout.panels.length}} / 7枠</span></h3>
          <button title="元に戻す（Ctrl+Z）" aria-label="元に戻す" class="plain-icon" :disabled="!undoStack.length" @click="travel(true)"><app-icon name="undo" /></button>
          <button title="やり直す（Ctrl+Y / Ctrl+Shift+Z）" aria-label="やり直す" class="plain-icon" :disabled="!redoStack.length" @click="travel(false)"><app-icon name="redo" /></button>
        </div>
        <div class="cl-presets">
          <button v-for="p in presets" :key="p" class="with-icon" :class="{picked:activePreset===p}" :aria-pressed="activePreset===p" @click="use(p)"><app-icon :name="presetIcons[p]" />{{p}}</button>
        </div>
        <div class="cl-row cl-centering">
          <label><input type="checkbox" v-model="guides">中心ガイド</label>
          <button class="with-icon quiet" :disabled="!customCenters" title="拡大率を保ち、すべての枠の位置指定と切り抜き位置を解除します" @click="resetCenters"><app-icon name="refresh" />全枠を中央に戻す</button>
        </div>
        <div class="cl-row cl-section"><h3>枠を選択</h3><label><input type="checkbox" v-model="showNumbers">枠番号を表示</label></div>
        <div class="cl-row cl-panels">
          <button v-for="(p,i) in layout.panels" :key="p.path" :class="{picked:i===active}" :aria-pressed="i===active" :aria-label="'枠'+(i+1)" @click="active=i">{{i+1}}</button>
        </div>
        <template v-if="mode==='画像'">
          <div class="cl-row"><button @click="choose">画像を選択</button><select aria-label="履歴" @change.capture="checkpoint" @change="panel.file=$event.target.value;$event.target.value=''"><option value="" disabled selected>履歴から</option><option v-for="path in history" :value="path">{{path}}</option></select></div>
          <small>{{panel.file || '未選択'}}</small>
        </template>
        <div v-else class="cl-row cl-view">
          <select :aria-label="sequential?'構図':'選択枠の構図'" @change.capture="checkpoint" v-model="panel.view" @change="changeView(panel)">
            <option value="">{{sequential?'選択':'構図なし'}}</option><option v-for="v in views" :value="v.id">{{v.name || v.id}}</option>
          </select>
          <button class="with-icon cl-edit" :aria-label="'枠'+(active+1)+'の構図を編集'" :disabled="!views.length" @click="editView(active)"><app-icon name="camera" />編集</button>
        </div>
        <div class="cl-split">
          <button :disabled="layout.panels.length>=7" @click="divide(false)">左右に分割</button>
          <button :disabled="layout.panels.length>=7" @click="divide(true)">上下に分割</button>
          <button :disabled="layout.panels.length>=7" @click="divide(false,0.65)">斜めに分割</button>
          <button class="plain-icon danger-button" title="枠を削除" aria-label="枠を削除" :disabled="layout.panels.length<=2" @click="drop"><app-icon name="trash" /></button>
        </div>
        <details class="cl-options cl-position" @toggle="!$event.target.open && (picking=false)">
          <summary>拡大・位置調整<span>枠{{active+1}}</span></summary>
          <button :disabled="!mapping.length" :class="{picked:picking}" :aria-pressed="picking" @click="togglePicking">{{picking?'位置指定をキャンセル':'画像の中心を置く位置を指定'}}</button>
          <label class="cl-slider"><span>拡大率</span><input type="range" min="1" max="6" step=".01" v-model.number="panel.zoom"><span>{{panel.zoom}}×</span></label>
          <label v-if="layout.cuts.some(c=>c.tilt)">枠の中心
            <select :value="panel.target?'manual':panel.safeCenter?'safe':panel.areaCenter?'area':'auto'" @change="setCenterMode">
              <option v-if="panel.target" value="manual" disabled>位置指定</option>
              <option value="auto">自動（左右の幅・重心）</option>
              <option value="safe">端から最も離れた点</option>
              <option value="area">面積重心</option>
            </select>
          </label>
          <label v-for="k in ['x','y']" :key="k" class="cl-slider"><span>{{k==='x'?'配置 X':'配置 Y'}}</span><input type="range" min="0" max="100" step=".1" :value="placement[k]*100" @input="setPlacement(k,$event)"><span>{{Math.round(placement[k]*1000)/10}}%</span></label>
          <button class="quiet" @click="resetCenter">この枠の配置を初期化</button>
          <details class="cl-options"><summary>切り抜き位置</summary>
            <label v-for="k in ['x','y']">{{k==='x'?'左右':'上下'}}<input type="range" min="-1" max="1" step=".01" v-model.number="panel[k]">{{panel[k]}}</label>
          </details>
        </details>
        <details class="cl-options cl-lines">
          <summary>境界線</summary>
          <label>分割<select v-model="divider"><option v-for="(c,i) in layout.cuts" :value="i">{{i+1}} ・ {{c.tilt?'斜め':c.horizontal?'上下':'左右'}}（枠 {{layout.panels.map((p,j)=>p.path.startsWith(c.path)?j+1:null).filter(Boolean).join(',')}}）</option></select></label>
          <label>位置<input type="range" min=".05" max=".95" step=".01" v-model.number="line.position">{{Math.round(line.position*100)}}%</label>
          <label>傾斜<input type="range" min="-1" max="1" step=".01" v-model.number="line.tilt">{{line.tilt}}</label>
          <label>太さ<input type="range" min="0" max="100" v-model.number="line.width">{{line.width}}px</label>
          <label>色<input type="color" v-model="line.color">{{line.color}}</label>
        </details>
        <details class="cl-options cl-saved">
          <summary>縦横比・レイアウトの保存と読込</summary>
          <label>縦横比<select :value="frameShape" @change="setShape($event.target.value)">
            <option v-if="!frameShape" value="" disabled>保存した比率</option>
            <option v-for="(_,shape) in frameRatios" :key="shape" :value="shape">{{shape}}</option>
          </select></label>
          <small>合成は {{layout.width}} × {{layout.height}} px。「自動化」の大きさの上限に合わせます。</small>
          <div class="cl-row"><input aria-label="レイアウト名" placeholder="レイアウト名" v-model="title" maxlength="48"><button @click="save" :disabled="!title.trim()">保存</button>
          <select aria-label="読込" @change="load"><option value="">読込</option><option v-for="(_,name) in saved">{{name}}</option></select></div>
        </details>
      </fieldset>
    </div>
    <section v-if="mode !== '画像' || timerRunning" class="cl-timer" aria-label="定期撮影">
      <div class="cl-timer-main">
        <div class="cl-timer-heading"><strong>定期撮影</strong><small>{{timerStatus}}</small></div>
        <capture-progress />
        <fieldset v-if="mode !== '画像'" :disabled="busy || live || savingSchedule" class="cl-timing">
          <label>間隔<input type="number" aria-label="撮影間隔（秒）" min="10" max="86400" step="1" v-model.number="timing.captureIntervalSec">秒</label>
          <button class="with-icon" :aria-expanded="timingExpanded" :class="{picked:timingExpanded}" @click="timingExpanded=!timingExpanded"><app-icon name="settings" />初回の設定</button>
        </fieldset>
        <button v-if="timerRunning" class="with-icon danger-button cl-stop-timer" :disabled="savingSchedule" @click="stopTimer"><app-icon name="stop" />定期撮影を停止</button>
        <button v-else class="with-icon" :disabled="busy || live || savingSchedule || pending || !!timerProblem" @click="schedule(true,true)"><app-icon name="timer" />定期撮影を開始</button>
      </div>
      <fieldset v-if="mode !== '画像'" v-show="timingExpanded" :disabled="busy || live || savingSchedule" class="cl-timing cl-initial">
        <label>初回待機<input type="number" aria-label="最初の待ち時間（秒）" min="0" step="1" v-model.number="timing.initialDelaySec">秒</label>
        <label><input type="checkbox" v-model="timing.captureOnStart">開始時にも撮影</label>
      </fieldset>
      <div class="cl-timer-info">
        <small :class="{failure:timerProblem}">{{timerProblem || firstShot + timerHint}}</small>
        <button v-if="mode !== '画像'" :disabled="busy || live || savingSchedule || pending || !!timerProblem" @click="schedule(true)">定期撮影に適用</button>
        <button v-if="scheduled && mode !== '画像'" :disabled="busy || live || savingSchedule" @click="schedule(false)" :title="timerRunning?'通常の構図で定期撮影を続けます':'通常の構図に戻します'">合成を解除</button>
      </div>
      <small v-if="timerRunning && app.captureStatus?.lastError" role="status" class="failure cl-timer-error">前回の撮影 ・ {{app.captureStatus.lastError}}</small>
    </section>
    </section>
  `
}
