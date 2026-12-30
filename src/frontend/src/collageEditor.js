import { createApp } from 'vue/dist/vue.esm-bundler.js'
import { collagePhotoPaths, photoLayout, distinctViewPlan, spoutViews, oppositeID, fillEmptyViews, followStep, preset, presets, remove, split, scheduledLayout, mapDollySenders, spoutSources } from './collageModel.js'
import { panelRegions } from './collageGeometry.js'
import './collage.css'
import { cameraBasis, CameraFields, cameraPose } from './cameraFields.js'
import { CameraPreview } from './cameraPreview.js'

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

function hasCustomSources(panels) {
  const expected = mapDollySenders(panels, [...new Set(panels.map(p => p.sender).filter(Boolean))])
  return panels.some((p, i) => p.sender && (!p.view || p.sender !== expected[i]))
}

// 終了時に定期撮影への変更だけを返す。undefined は変更なし、null は合成の解除。
export function openCollage(api, workspace, mode, files) {
  const draft = workspace.state.config
  let finish, nextSchedule
  const finished = new Promise(resolve => { finish = resolve })
  const dialog = document.createElement('dialog')
  dialog.className = 'collage'
  dialog.setAttribute('aria-label', 'コラージュカメラ')
  let timer, revision = 0, closed = false, previewing = false
  // 写真の選択で、カメラ用の構図・Dolly の設定を上書きしない。
  const layoutKey = mode === '画像' ? photoKey : recentKey
  const recent = recentLayout(layoutKey)
  let monitor, prepareTimer, openingTimer, adjusting, unsubscribeParking, dollyRunning = false
  const previous = mode === '順次撮影' ? draft.scheduledCollage : recent.layout
  const initial = files.length ? photoLayout(files, recent.layout)
    : clone(previous || draft.scheduledCollage || preset('メイン＋2'))
  const manual = recent.manual ?? hasCustomSources(initial.panels)
  if (mode !== '画像' && !manual) fillEmptyViews(initial.panels, spoutViews(workspace.autoCaptureViews, recent.opposite))
  const app = createApp({
    components: { CameraFields, CameraPreview },
    data: () => ({
      editing: null, editError: '', savingView: false,
      mapping: [], missing: [], picking: false, guides: false, opening: false,
      autoOpen: recent.autoOpen === true, undoStack: [], redoStack: [], showNumbers: true, fast: recent.fastOptIn === true, lastSenders: [],
      presets, oppositeID, layout: initial, manual, autoPrepare: recent.autoPrepare === true,
      follow: recent.follow !== false, followStatus: '', pending: false, preparedKey: '',
      mode, active: !files.length && initial.panels[recent.active] ? recent.active : 0,
      divider: initial.cuts[recent.divider] ? recent.divider : 0, preview: '', message: '', error: '',
      history: [], senders: [], opposite: recent.opposite || null, saved: {}, title: recent.title || '', storageError: '',
      nativeLocal: recent.nativeLocal === true, autoLoop: recent.autoLoop !== false, monitoring: false, loopStatus: '', searching: false, setup: null, dollyStatus: '', backupEnabled: recent.backupEnabled !== false, temporary: recent.temporary ?? !manual,
      recoverDark: recent.recoverDark !== false,
      live: false, busy: false, metrics: '', parkingFeedback: '', scheduled: !!draft.scheduledCollage,
      size: ['1280×720', '1920×1080', '1080×1920', '1080×1080', '3840×2160']
    }),
    computed: {
      app() { return workspace },
      ...cameraBasis,
      outputHint() {
        const config = workspace.state.config
        const posting = this.sequential ? config.autoCapture.discord.enabled && config.autoCapture.discord.includeImages : config.output.uploadDiscord
        const local = this.sequential || config.output.saveLocal
        const actions = [local && '端末に保存', posting && 'Discordに投稿'].filter(Boolean)
        return (this.sequential ? '自動撮影' : '手で入れた画像') + 'の設定で' + (actions.join('・') || '保存先を選んでください') + '。'
      },
      views() {
        const source = workspace.autoCaptureViews
        return spoutViews(source, this.opposite)
      },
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
      validSenders() {
        if (this.temporary) return this.viewsReady
        if (this.paired && (!this.monitoring || this.preparedKey !== this.shotKey)) return false
        const names = new Set(this.layout.panels.map(p => p.sender))
        return [...names].every(n => n && this.senders.includes(n))
      },
      resolution: {
        get() { return this.layout.width + '×' + this.layout.height },
        set(v) { this.checkpoint(); [this.layout.width, this.layout.height] = v.split('×').map(Number) }
      }
    },
    watch: {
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
    async mounted() {
      unsubscribeParking = window.runtime?.EventsOn?.('collage:parking', message => {
        if (!closed) this.parkingFeedback = message
      })
      void this.renderPreview()
      if (this.mode === 'Spout') void this.sources()
      if (this.mode === 'Spout' && this.autoOpen && (this.temporary || this.manual)) {
        this.opening = true
        openingTimer = setTimeout(async () => {
          this.opening = false
          if (closed || this.mode !== 'Spout' || !this.autoOpen || this.busy || this.live || this.pending) return
          if (this.validSenders) await this.inspect()
        }, 1100)
      } else this.queuePreparation(this.autoOpen)
      try {
        this.saved = JSON.parse(localStorage.getItem(storageKey) || '{}')
        this.history = [...new Set(collagePhotoPaths(await workspace.loadHistory() || []))]
      } catch (e) { this.error = String(e) }
    },
    methods: {
      ...cameraPose,
      cancelOpening() {
        clearTimeout(openingTimer)
        this.opening = false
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
        this.placeCenter(null)
        Object.assign(this.panel, { safeCenter: false, areaCenter: false, zoom: 1 })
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
        if (!['range', 'color'].includes(event.target.type) || adjusting === event.target) return
        this.cancelOpening()
        this.checkpoint()
        adjusting = event.target
      },
      endAdjustment() { adjusting = null },
      travel(back) {
        const from = back ? this.undoStack : this.redoStack
        if (this.busy || this.live || !from.length) return
        this.endAdjustment()
        const to = back ? this.redoStack : this.undoStack
        to.push(this.snapshot())
        Object.assign(this, from.pop())
        if (this.temporary) this.manual = false
        if (monitor) monitor.manual = this.manual
      },
      cancelPreparation() {
        clearTimeout(prepareTimer)
        prepareTimer = null
        if (this.pending) this.dollyStatus = ''
        this.pending = false
      },
      queuePreparation(previewPair = false) {
        this.cancelPreparation()
        if (closed || this.mode !== 'Spout' || this.temporary || !this.autoPrepare || this.manual || !this.dollyReady || this.live) return
        this.pending = true
        const run = async () => {
          const ticket = prepareTimer
          if (closed || !this.pending) return
          if (this.searching || this.busy) { this.queuePreparation(previewPair); return }
          const local = this.layout.panels.some(p => this.views.some(v => v.id === p.view && v.coordinateSpace === 'player_local'))
          if (!this.nativeLocal && local) {
            try {
              const snapshot = await api.GetLatestPlayerLocalBasis()
              if (closed || prepareTimer !== ticket) return
              if (snapshot.source === 'avatar_osc' && (!snapshot.fresh || snapshot.status !== 'ready')) {
                this.dollyStatus = 'AvatarBeacon受信待ち。受信すると自動で準備します。'
                prepareTimer = setTimeout(run, 1200)
                return
              }
            } catch (e) {
              if (prepareTimer !== ticket) return
              this.pending = false
              this.dollyStatus = String(e)
              return
            }
          }
          this.pending = false
          if (!this.busy && !this.live && this.mode === 'Spout') void this.prepareDolly(true, false, false, previewPair)
        }
        prepareTimer = setTimeout(run, 850)
      },
      remember() {
        try {
          const { layout, active, divider, title, autoLoop, nativeLocal, autoPrepare, follow, manual, opposite, backupEnabled, temporary, fast, autoOpen } = this
          localStorage.setItem(layoutKey, JSON.stringify({ layout, active, divider, title, autoLoop, nativeLocal, autoPrepare, follow, manual, opposite, backupEnabled, temporary, fastOptIn: fast, autoOpen, recoverDark: this.recoverDark }))
          this.storageError = ''
        } catch { this.storageError = 'この端末に配置を自動保存できません。' }
      },
      async editView(index) {
        if (!this.views.length) return
        this.active = index
        this.cancelOpening()
        this.busy = true
        await this.endMonitoring()
        this.editError = ''
        this.editing = clone(this.views.find(v => v.id === this.panel.view) || this.views[0])
        await this.$nextTick()
        this.$refs.editor.showModal()
      },
      closeView() {
        if (this.savingView) return
        this.$refs.editor.close()
        this.editing = null
        this.busy = false
        this.refresh()
      },
      async saveView() {
        const view = this.editing
        this.savingView = true
        try {
          if (view.id === oppositeID) this.opposite = view
          else await workspace.saveCollageView(view)
          if (this.panel.view !== view.id) {
            this.checkpoint()
            this.panel.sender = ''
            this.panel.view = view.id
          }
          this.remember()
          this.savingView = false
          this.closeView()
          await this.$nextTick()
          this.message = view.id === oppositeID ? 'コラージュ用の構図をこの端末に保存しました。' : 'カメラの構図を保存しました。'
          this.queuePreparation()
        } catch (e) { this.editError = String(e) }
        finally { this.savingView = false }
      },
      close() { dialog.close() },
      replace(next) { this.active = this.divider = 0; this.layout = next },
      use(name) {
        this.checkpoint()
        const next = preset(name, this.layout)
        if (this.mode === '順次撮影' || (this.mode === 'Spout' && !this.manual)) fillEmptyViews(next.panels, this.views)
        this.replace(next)
      },
      divide(horizontal, tilt = 0) {
        this.checkpoint()
        split(this.layout, this.active, horizontal, 0.5, tilt)
        if (this.mode === '順次撮影' || (this.mode === 'Spout' && !this.manual)) {
          Object.assign(this.layout.panels[this.active + 1], { view: '', sender: '' })
          fillEmptyViews(this.layout.panels, this.views)
        }
        this.divider = this.layout.cuts.length - 1
      },
      drop() { this.checkpoint(); remove(this.layout, this.active); this.active = this.divider = 0 },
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
        this.senders = spoutSources(status.senders)
        return status.message
      },
      async sources(assign = false) {
        if (this.searching || this.temporary) return
        this.searching = true
        try {
          const message = await this.detect()
          if (closed || this.mode !== 'Spout' || this.temporary) return
          const panels = this.layout.panels
          if (assign || panels.every(p => !p.sender)) {
            if (!assign && this.senders.length === 1 && !this.autoPrepare && !this.paired) this.share(this.senders[0])
            else if (this.dollyReady) { if (monitor) monitor.manual = false; this.manual = false; this.assignDetected() }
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
        if (!monitor) return
        clearTimeout(monitor.timer)
        monitor = null
        this.monitoring = false
        this.loopStatus = this.dollyStatus = ''
        return api.EndCollageLoop().catch(e => { this.error = String(e) })
      },
      manualSender() {
        this.cancelPreparation()
        this.manual = true
        if (monitor) { monitor.manual = true; monitor.ready = false }
      },
      async checkFollow(session) {
        if (!this.follow || !session.basis || session.manual) {
          this.followStatus = this.follow && !session.basis && !this.nativeLocal ? '手動基準・ワールド構図は固定' : ''
          return false
        }
        const sample = await api.GetLatestPlayerLocalBasis()
        if (closed || monitor !== session || !this.follow || session.manual || this.pending || this.busy || this.searching) return false
        const action = followStep(session, sample, performance.now())
        this.followStatus = action === 'waiting' ? 'AvatarBeacon受信待ち ・ 前の構図を維持' :
          action === 'steady' ? '頭の位置・向きを追従中' : '移動を検出しました'
        if (action !== 'reload') return false
        this.followStatus = '全視点を更新中…'
        await this.prepareDolly(true, true)
        return true
      },
      async watchSenders(session) {
        if (closed || monitor !== session) return
        try {
          if (this.searching || this.busy || this.pending) return
          if (session.ready && await this.checkFollow(session)) return
          if (closed || monitor !== session || this.pending || this.busy || this.searching) return
          if (session.ready && performance.now() < session.nextScan) return
          session.nextScan = performance.now() + 3500
          const [status, loop] = await Promise.all([
            api.ListSpoutSenders(), this.autoLoop ? api.CollageLoopStatus() : ''
          ])
          if (closed || monitor !== session || this.searching || this.busy || this.pending) return
          this.loopStatus = loop
          this.senders = spoutSources(status.senders)
          const panels = this.layout.panels
          const names = session.manual ? panels.map(p => p.sender) : mapDollySenders(panels, this.senders)
          const missing = names.some(name => !name || !this.senders.includes(name))
          if (missing) {
            const disconnect = session.ready && this.live
            session.ready = false
            if (disconnect) await api.StopCollageStream()
            if (closed || monitor !== session) return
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
            if (closed || monitor !== session) return
          }
          if (changed) panels.forEach((p, i) => { p.sender = names[i] })
          this.dollyStatus = 'Senderを検出しました。映像を確認中…'
          await this.$nextTick()
          if (closed || monitor !== session) return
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
          if (monitor !== session) return
          session.ready = true
          this.dollyStatus = this.paired ? '撮影準備完了 ・ 4台で2回撮影します。「映像確認」で2回分をプレビューできます。' : '撮影準備完了 ・ ' + new Set(names).size + '視点。映像で構図を確認してください。'
        } catch (e) {
          if (monitor === session) {
            session.ready = false
            this.dollyStatus = 'Senderを再確認中… ' + String(e)
          }
        } finally {
          if (!closed && monitor === session) {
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
        if (dollyRunning) return this.parkDolly()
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
          dollyRunning = false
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
        clearTimeout(timer)
        this.busy = true
        this.error = this.message = this.metrics = ''
        revision++
        try {
          const frame = await this.captureSpout(true)
          this.preview = frame.preview
          this.metrics = ['受信差 ' + frame.differenceMs + ' ms', frame.dollyFeedback].filter(Boolean).join(' ・ ')
          return true
        } catch (e) {
          this.error = String(e)
          this.lastSenders = []
          await api.ClearCollagePreview()
        } finally {
          this.busy = false
          if (!closed) void this.renderPreview()
        }
      },
      async prepareDolly(start, tracking = false, restart = false, previewPair = false) {
        this.cancelPreparation()
        // Explicit preparation must also work after a stop in VRChat itself.
        const previous = start && !restart && monitor && !monitor.manual ? this.setup : null
        const originalBackup = restart && monitor && this.setup?.backup
        this.busy = true
        revision++
        this.error = this.message = this.dollyStatus = ''
        if (start) this.metrics = this.preparedKey = ''
        try {
          const ids = this.layout.panels.map(p => p.view)
          if (start) {
            if (previous) {
              clearTimeout(monitor.timer)
              monitor.ready = false
              if (this.live) await api.StopCollageStream()
            } else await this.endMonitoring()
          }
          this.dollyStatus = previous ? 'カメラ経路を更新しています…' : start ? 'Dollyを停止して構図を設定しています…' : 'JSONを書き出しています…'
          const result = await api.PrepareCollageDolly(ids, start, !this.backupEnabled, this.autoLoop, this.views, this.nativeLocal, previous?.path || '')
          if (previous) result.backup = previous.backup
          else if (originalBackup) result.backup = originalBackup
          this.setup = result
          if (start && !result.warning) dollyRunning = true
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
          monitor = { ready: false, manual: false, previewPair, basis: result.basis, started: performance.now() }
          this.followStatus = ''
          const session = monitor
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
          dollyRunning = false
          this.dollyStatus = 'Dollyに停止指示を送りました。'
        } catch (e) { this.dollyStatus = String(e) }
        finally { this.busy = false }
      },
      async copyPath(path) {
        try { await api.CopyText(path); this.message = 'パスをコピーしました' }
        catch (e) { this.error = String(e) }
      },
      refresh() {
        clearTimeout(timer)
        revision++
        this.error = this.message = this.metrics = ''
        if (!previewing && !this.busy) timer = setTimeout(() => this.renderPreview(), 0)
      },
      async renderPreview() {
        if (closed || this.live || this.busy || previewing) return
        const request = revision
        previewing = true
        const l = clone(this.layout)
        if (this.mode !== '画像') l.panels.forEach(p => { p.file = '' })
        try {
          const result = await api.PreviewCollageEdit(l, this.mode, this.manual)
          if (!closed && !this.live && !this.busy && (request === revision || adjusting)) {
            this.preview = result.preview
            this.mapping = result.mapping
            this.missing = result.missing
          }
        } catch (e) { if (request === revision) { this.preview = ''; this.error = String(e) } }
        finally {
          previewing = false
          if (!closed && request !== revision) timer = setTimeout(() => this.renderPreview(), 0)
        }
      },
      sequentialLayout() {
        if (this.layout.panels.some(p => p.view === oppositeID)) {
          throw new Error('定期撮影には「反対側の斜め」の代わりに登録済みの構図を選んでください。')
        }
        return scheduledLayout(this.layout)
      },
      async schedule(enabled) {
        try {
          if (enabled && !this.viewsReady) throw new Error('全枠に登録済みの構図を指定してください。')
          const next = enabled ? this.sequentialLayout() : null
          if (next) {
            this.busy = true
            await api.PreviewCollage(next)
          }
          nextSchedule = next
          this.close()
        } catch (e) { this.error = String(e) }
        finally { this.busy = false }
      },
      async exportImage() {
        this.cancelOpening()
        this.busy = true
        this.error = this.message = ''
        revision++
        try {
          let result
          if (this.sequential) {
            await this.endMonitoring()
            const sender = mapDollySenders([{ view: 'main' }], this.senders)[0]
            const results = await api.CaptureCollage(scheduledLayout(this.layout), this.views, sender, dollyRunning)
            dollyRunning = false
            result = results.find(item => item.error) || results.at(-1)
            this.preview = result?.thumbnail || ''
          } else if (this.mode === 'Spout') {
            const frame = await this.captureSpout(false)
            result = frame.result
            this.preview = frame.preview
            this.metrics = ['受信差 ' + frame.differenceMs + ' ms', frame.dollyFeedback].filter(Boolean).join(' ・ ')
          } else result = await api.ExportCollage(this.layout)
          workspace.state.history = await workspace.loadHistory()
          this.history = [...new Set(collagePhotoPaths(workspace.state.history || []))]
          if (!result || result.error) throw new Error(result?.error || '撮影結果がありません。')
          if (this.mode === '画像') this.preview = this.preview || result.thumbnail
          this.message = [result.outputPath, result.url].filter(Boolean).join(' / ')
        } catch (e) {
          this.error = String(e)
          if (this.mode === 'Spout') await api.ClearCollagePreview()
        }
        finally {
          this.busy = false
          if (this.mode === 'Spout' && !closed) void this.renderPreview()
        }
      },
      async stream() {
        this.live = true
        this.error = this.message = this.preview = ''
        revision++
        let start = performance.now(), frames = 0
        while (this.live && !closed) {
          if (monitor && !monitor.ready) {
            await new Promise(resolve => setTimeout(resolve, 300))
            continue
          }
          try {
            const frame = await api.SpoutCollage(this.layout, true)
            if (!this.live || closed) break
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
        await api.StopCollageStream()
        this.busy = false
      },
      stop() { this.busy = true; this.live = false }
    },
    template: `
      <header><strong>コラージュカメラ</strong><span>最大7枠</span><small :class="{failure:storageError}">{{storageError || '配置は自動保存されます'}}</small><button @click="close" :disabled="busy">閉じる</button></header>
      <main>
        <section>
          <fieldset :disabled="busy || live" class="cl-row">
            <button v-for="m in ['画像','順次撮影','Spout']" :class="{picked:m===mode}" @click="mode=m">{{m==='順次撮影'?'順次撮影（1台）':m}}</button>
            <select aria-label="解像度" v-model="resolution"><option v-for="s in size">{{s}}</option></select>
          </fieldset>
          <template v-if="mode==='Spout'">
            <div class="cl-row cl-quick">
              <button class="picked" :disabled="busy || live || searching || !views.some(v=>v.enabled)" @click="autoSetup">おまかせ設定・映像確認</button>
              <small>有効な構図を順に配置し、Dollyを再起動してSenderを割り当てます。保存・投稿なし。</small>
            </div>
            <div class="cl-row">
              <label v-if="temporary || manual"><input type="checkbox" :disabled="busy || live" v-model="autoOpen" @change="cancelOpening">開いたら映像確認</label>
              <label><input type="checkbox" v-model="backupEnabled" :disabled="busy || live">既存のDolly経路をバックアップ</label>
              <small>{{backupEnabled?'保存失敗時は中止します。':'オフのため既存経路を上書きします。'}}</small>
            </div>
            <details class="cl-options">
              <summary>Dolly設定 ・ {{temporary?'撮影時だけ起動':'常時利用'}} ・ {{fast?'高速撮影':'通常撮影'}}</summary>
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
            <output aria-live="polite">{{opening ? 'まもなく自動で映像を確認します。保存・投稿はしません。' : dollyStatus}}</output>
          </template>
          <div class="cl-stage" :class="{'cl-compact':mode==='Spout'}">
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
                    :style="{left:r.x*100+'%',top:r.y*100+'%'}" @click="active=i">{{i+1}}</button>
                </template>
              </template>
            </div>
          </div>
          <div v-if="!live" class="cl-row">
            <button :disabled="busy || !mapping.length" :class="{picked:picking}" @click="picking=!picking">{{picking?'位置指定をキャンセル':'画像の中心を置く位置を指定'}}</button>
            <label><input type="checkbox" v-model="guides">中心ガイド</label>
            <small>{{picking?'画像の中心を置きたい場所を枠内でクリックしてください。':metrics}}</small>
          </div>
          <small v-if="missing.length && !busy && !live">枠{{missing.join('、')}}は調整用グリッドです。グリッドとガイドは出力されません。</small>
          <small v-if="live">{{metrics}}</small>
          <small v-if="paired">4台で4＋{{viewCount-4}}視点 ・ 静止画専用 ・ {{fast?'高速切替・受信差の目標は約0.5秒':'通常切替・固定待機は約1.2秒'}}</small>
          <template v-if="sequential">
            <p><strong>{{viewCount}}視点を1台で順次撮影</strong>（VRC+不要）。同じ構図は1回だけ撮影します。異なる構図は撮影時刻がずれます。</p>
            <label><input type="checkbox" :disabled="busy" v-model="layout.onlyComposite">合成画像のみ投稿</label>
          </template>
          <p v-if="mode==='画像'">画像をドロップすると選択枠から順に配置します。同じ画像を複数の枠に指定できます。</p>
          <p>{{outputHint}}</p>
          <div class="cl-row">
            <button v-if="mode==='Spout'" :disabled="busy || live || pending || !validSenders" @click="inspect">映像確認</button>
            <button class="picked" :disabled="busy || live || (sequential ? !viewsReady : mode==='Spout' && (pending || !validSenders))" @click="exportImage">{{busy?'処理中…':mode==='画像'?'合成して出力':sequential?'1台で順次撮影して出力':paired?'2回撮影して出力':'1組撮影して出力'}}</button>
            <button v-if="mode==='Spout' && !paired && !temporary" :disabled="busy || (!live && (pending || !validSenders))" @click="live ? stop() : stream()">{{live?'配信停止':'Spout配信開始'}}</button>
          </div>
          <output aria-live="polite" :class="{failure:error}">{{error || message}}</output>
          <fieldset v-if="mode==='Spout'" :disabled="busy || live" class="cl-dolly">
            <strong>構図と送信元　{{layout.panels.length}}枠 / {{viewCount}}視点</strong>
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
              <select :aria-label="'枠'+(i+1)+'の構図'" @change.capture="checkpoint" v-model="p.view" @change="p.sender='';manual=false;dollyStatus=''">
                <option value="">構図なし</option><option v-for="v in views" :value="v.id">{{v.name || v.id}}</option>
              </select>
              <small v-if="temporary">{{paired ? passNumbers[i]+'回目 ・ ' : ''}}{{lastSenders[i] || '撮影時に割り当て'}}</small>
              <small v-else-if="paired">{{passNumbers[i]}}回目 ・ {{p.sender || '検出待ち'}}</small>
              <select v-else :aria-label="'枠'+(i+1)+'の送信元'" @change.capture="checkpoint" v-model="p.sender" @change="manualSender">
                <option value="">送信元を選択</option>
                <option v-if="p.sender && !senders.includes(p.sender)" :value="p.sender" disabled>{{p.sender}}（未検出）</option>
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
              <option :value="true">Dollyローカル（従来）</option>
            </select></label>
            <small>{{nativeLocal ? 'VRChat側の原点を使います。Y=0が足元になる場合があります。' : temporary ? '撮影時の頭または手動基準の高さがY=0です。' : '頭または手動基準の高さがY=0です。追従はAvatarBeaconの位置と左右の向きに合わせて経路を再生し直すため、一時的に映像が途切れます。'}} 自分を注視・スムージングはオフにします。</small>
            <template v-if="!temporary">
              <label><input type="checkbox" v-model="autoLoop" :disabled="monitoring">自動ループ（約60秒の終了通知で再生）</label>
              <small>VRChatの「繰り返す」も利用できます。確実に停止するには「Dolly停止」を押してください。</small>
              <div class="cl-row">
                <button class="picked" :disabled="!dollyReady || searching" @click="prepareDolly(true, false, true)">撮影準備</button>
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
        </section>
        <fieldset class="cl-controls" :disabled="busy || live" @input.capture="beginAdjustment" @change.capture="endAdjustment" @focusout="endAdjustment">
          <div class="cl-row">
            <h3>レイアウト</h3>
            <button title="Ctrl+Z" :disabled="!undoStack.length" @click="travel(true)">元に戻す</button>
            <button title="Ctrl+Y / Ctrl+Shift+Z" :disabled="!redoStack.length" @click="travel(false)">やり直す</button>
          </div>
          <div class="cl-row"><button v-for="p in presets" @click="use(p)">{{p}}</button></div>
          <div class="cl-row"><input aria-label="レイアウト名" placeholder="レイアウト名" v-model="title" maxlength="48"><button @click="save" :disabled="!title.trim()">保存</button>
          <select aria-label="読込" @change="load"><option value="">読込</option><option v-for="(_,name) in saved">{{name}}</option></select></div>
          <div class="cl-row"><h3>枠を選択</h3><label><input type="checkbox" v-model="showNumbers">枠番号を表示</label></div>
          <button v-if="mode!=='画像'" :disabled="!views.length" @click="editView(active)">枠{{active+1}}の構図を編集</button>
          <div class="cl-row"><button v-for="(p,i) in layout.panels" :class="{picked:i===active}" @click="active=i">{{i+1}}</button></div>
          <div class="cl-row"><button :disabled="layout.panels.length>=7" @click="divide(false)">左右に分割</button><button :disabled="layout.panels.length>=7" @click="divide(true)">上下に分割</button><button :disabled="layout.panels.length>=7" @click="divide(false,0.65)">斜めに分割</button><button :disabled="layout.panels.length<=2" @click="drop">削除</button></div>
          <template v-if="mode==='画像'">
            <div class="cl-row"><button @click="choose">画像を選択</button><select aria-label="履歴" @change.capture="checkpoint" @change="panel.file=$event.target.value;$event.target.value=''"><option value="" disabled selected>履歴から</option><option v-for="path in history" :value="path">{{path}}</option></select></div>
            <small>{{panel.file || '未選択'}}</small>
          </template>
          <label v-else-if="mode==='順次撮影'">構図<select @change.capture="checkpoint" v-model="panel.view"><option value="">選択</option><option v-for="v in views" :value="v.id">{{v.name || v.id}}</option></select></label>

          <label>拡大率<input type="range" min="1" max="6" step=".01" v-model.number="panel.zoom">{{panel.zoom}}×</label>
          <label v-if="layout.cuts.some(c=>c.tilt)">枠の中心
            <select :value="panel.target?'manual':panel.safeCenter?'safe':panel.areaCenter?'area':'auto'" @change="setCenterMode">
              <option v-if="panel.target" value="manual" disabled>位置指定</option>
              <option value="auto">自動（左右の幅・重心）</option>
              <option value="safe">端から最も離れた点</option>
              <option value="area">面積重心</option>
            </select>
          </label>
          <label v-for="k in ['x','y']">{{k==='x'?'配置 X':'配置 Y'}}<input type="range" min="0" max="100" step=".1" :value="placement[k]*100" @input="setPlacement(k,$event)">{{Math.round(placement[k]*1000)/10}}%</label>
          <button @click="resetCenter">この枠の配置を初期化</button>
          <details class="cl-options"><summary>切り抜き位置（従来）</summary>
            <label v-for="k in ['x','y']">{{k==='x'?'左右':'上下'}}<input type="range" min="-1" max="1" step=".01" v-model.number="panel[k]">{{panel[k]}}</label>
          </details>
          <h3>境界線</h3>
          <label>分割<select v-model="divider"><option v-for="(c,i) in layout.cuts" :value="i">{{i+1}} ・ {{c.tilt?'斜め':c.horizontal?'上下':'左右'}}（枠 {{layout.panels.map((p,j)=>p.path.startsWith(c.path)?j+1:null).filter(Boolean).join(',')}}）</option></select></label>
          <label>位置<input type="range" min=".05" max=".95" step=".01" v-model.number="line.position">{{Math.round(line.position*100)}}%</label>
          <label>傾斜<input type="range" min="-1" max="1" step=".01" v-model.number="line.tilt">{{line.tilt}}</label>
          <label>太さ<input type="range" min="0" max="100" v-model.number="line.width">{{line.width}}px</label>
          <label>色<input type="color" v-model="line.color">{{line.color}}</label>
          <template v-if="mode==='順次撮影'">
            <h3>自動撮影</h3>
            <p>適用すると、定期撮影では枠に割り当てた構図を使います。撮影の開始と停止はカメラ画面で行います。</p>
            <div class="cl-row"><button :disabled="!viewsReady" @click="schedule(true)">定期撮影に適用</button><button v-if="scheduled" @click="schedule(false)">解除</button></div>
          </template>
        </fieldset>
      </main>
      <dialog ref="editor" class="cl-editor camera-props" aria-label="枠の構図を編集" @cancel.prevent="closeView">
        <template v-if="editing">
          <strong>枠{{active+1}} ・ {{editing.name || editing.id}}</strong>
          <camera-preview :view="editing" :pose="localPose(editing)" />
          <small>撮れる絵の予想です。{{ editing.id === oppositeID ? 'この端末のコラージュだけに反映します。' : '保存するとカメラ画面と定期撮影にも反映します。' }}</small>
          <camera-fields :view="editing" :basis="basis" :disabled="savingView" />
          <output v-if="editError" class="failure">{{editError}}</output>
          <div class="cl-row">
            <button :disabled="savingView" @click="closeView">キャンセル</button>
            <button class="picked" :disabled="savingView" @click="saveView">構図を保存</button>
          </div>
        </template>
      </dialog>
    `
  })
  const vm = app.mount(dialog)
  document.body.append(dialog)
  dialog.addEventListener('keydown', event => {
    if (vm.editing || !(event.ctrlKey || event.metaKey) || event.altKey || event.target.matches('textarea,input[type=text],input:not([type]),[contenteditable]')) return
    const key = event.key.toLowerCase()
    if (key !== 'z' && key !== 'y') return
    event.preventDefault()
    vm.travel(key === 'z' && !event.shiftKey)
  })
  dialog.addEventListener('collage-drop', event => {
    if (vm.live || vm.busy || vm.mode !== '画像') return
    const paths = event.detail.filter(p => /\.(png|jpe?g|webp)$/i.test(p))
    if (paths.length) vm.checkpoint()
    paths.slice(0, vm.layout.panels.length - vm.active).forEach((file, i) => {
      vm.layout.panels[vm.active + i].file = file
    })
  })
  dialog.oncancel = e => { if (vm.busy) e.preventDefault() }
  dialog.onclose = () => {
    vm.remember()
    closed = true
    unsubscribeParking?.()
    vm.cancelOpening()
    void api.ClearCollagePreview()
    vm.endMonitoring()
    clearTimeout(timer)
    if (vm.live) vm.stop()
    app.unmount()
    dialog.remove()
    finish(nextSchedule)
  }
  dialog.showModal()
  return finished
}
