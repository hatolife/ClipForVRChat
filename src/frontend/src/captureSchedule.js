import { api } from './appApi.js'
import { discordPost } from './automationRules.js'
import { cameraDraft, scheduleEditor, schedulePlan, scheduleProblem, scheduledEditor, timingDraft, timingProblem } from './collageSchedule.js'
import { intervalLabel } from './connectionAdvice.js'

// 編集用の配置と実行中の設定を分ける。明示した開始・適用まで共有タイマーは触らない。
export const CaptureSchedule = {
  name: 'CaptureSchedule',
  inject: ['app'],
  data() {
    const { config } = this.app.state
    const saved = timingDraft(config.autoCapture.schedule)
    const previous = this.app.scheduleDraft
    const resume = previous?.base === JSON.stringify(saved) && previous.enabled === Boolean(config.autoCapture.schedule.enabled) ? previous : null
    const timing = resume?.timing || saved
    const draft = cameraDraft(this.app)
    const applied = Boolean(config.scheduledCollage)
    let source = applied ? 'applied' : 'camera'
    if (resume?.applied === applied && (resume.source !== 'draft' || draft)) source = resume.source
    if (draft && this.app.scheduleFromEditor) source = 'draft'
    return {
      source, draft, timing, saving: false, error: '',
      timingExpanded: resume?.timingExpanded ?? (timing.initialDelaySec > 0 || !timing.captureOnStart)
    }
  },
  mounted() {
    this.app.scheduleFromEditor = false
    this.app.scheduleDraft = null
  },
  beforeUnmount() {
    this.app.scheduleDraft = {
      base: JSON.stringify(timingDraft(this.schedule)), enabled: this.running, timing: { ...this.timing },
      timingExpanded: this.timingExpanded, source: this.source, applied: this.applied
    }
  },
  computed: {
    config() { return this.app.state.config },
    schedule() { return this.config.autoCapture.schedule },
    running() { return Boolean(this.schedule.enabled) },
    applied() { return Boolean(this.config.scheduledCollage) },
    multi() { return this.source !== 'camera' },
    editor() {
      const fromDraft = this.source === 'draft'
      if (!this.multi) return null
      const state = fromDraft ? this.draft : scheduledEditor(this.config)
      return state ? scheduleEditor(state, this.app, this.timing, fromDraft) : null
    },
    activeTarget() { return this.app.captureTarget + ' ・ ' + intervalLabel(this.schedule.captureIntervalSec) },
    cameraCount() { return this.app.autoCaptureViews.filter(v => v.enabled).length },
    planName() {
      if (!this.editor) return this.cameraCount + '構図'
      const { layout, sequential, temporary } = this.editor
      const mode = sequential ? '順次撮影' : temporary ? '固定Dolly' : 'Spout送信元'
      return mode + ' ・ ' + layout.panels.length + '枠'
    },
    timerProblem() {
      if (!this.multi) {
        if (!this.cameraCount && !this.app.effectiveAutoCapturePreplacedLocalAnchor) return '「カメラ」で撮影する構図をオンにしてください。'
        return timingProblem(this.timing)
      }
      if (!this.editor) return '「マルチカメラ」で配置を選んでください。'
      if (this.source === 'draft' && this.draft.editing) return '編集中の構図を保存するか、キャンセルしてください。'
      return scheduleProblem(this.editor)
    },
    firstShot() {
      if (this.running || this.timerProblem) return ''
      const t = this.timing
      const wait = t.initialDelaySec + (t.captureOnStart ? 0 : t.captureIntervalSec)
      return wait ? '初回は' + wait + '秒後。' : '開始時にも撮影。'
    },
    timerHint() {
      const { discord, similarity } = this.config.autoCapture
      const editor = this.editor
      const subject = editor?.sequential ? (editor.layout.onlyComposite ? '合成画像のみを' : '両方を') : ''
      const post = discord.enabled && discord.includeImages ? '・' + discordPost(this.config, true, subject) : ''
      const hint = similarity?.mode === 'all' ? '似た写真は保存・投稿を省きます。'
        : similarity?.mode === 'discord' && post ? '似た写真は投稿だけ省きます。' : ''
      if (!editor) return '構図ごとに保存' + post + '。' + hint
      if (editor.sequential) return '各構図と合成画像を保存' + post + '。' + hint
      const output = '合成画像を保存' + post + '。' + hint
      if (!editor.temporary) return output + '指定した送信元の映像を使います。'
      return output + (editor.backupEnabled ? '毎回Dolly経路をバックアップし、撮影後に退避します。' : '毎回Dolly経路を上書きし、撮影後に退避します。')
    }
  },
  methods: {
    focusProblem() { this.$refs.hint.focus() },
    choose(source) {
      this.source = source
      this.error = ''
    },
    editLayout() {
      if (!this.multi) return this.app.navigateTo('camera')
      if (this.source === 'applied') return this.app.showMultiCamera('定期撮影')
      return this.app.navigateTo('multiCamera', { draft: this.draft })
    },
    async apply(start = false) {
      if (this.saving || (start && this.running)) return
      this.error = this.timerProblem
      if (this.error) return
      this.saving = this.app.multiCameraBusy = true
      try {
        // 保留している保存・投稿先の確認を終えてから、配置と開始を一度に保存する。
        await this.app.configQueue
        if (this.app.configDirty && !(await this.app.flushConfig())) return
        if (this.timerProblem) return
        const last = !this.multi && !this.draft ? scheduledEditor(this.config) : null
        const plan = this.multi ? schedulePlan(this.editor) : { layout: null, spout: null }
        const timing = { ...this.timing }
        if (start) timing.enabled = true
        if (plan.layout) await api.PreviewCollage(plan.layout)
        if (await this.app.applyScheduledCollage(plan.layout, plan.spout, timing)) {
          if (last) this.draft = last
          this.timing = timingDraft(this.schedule)
          this.source = this.applied ? 'applied' : 'camera'
        }
      } catch (e) { this.error = String(e) }
      finally { this.saving = this.app.multiCameraBusy = false }
    },
    async stop() {
      if (this.saving || !this.running) return
      this.saving = this.app.multiCameraBusy = true
      try { await this.app.toggleAutoCapture() }
      finally { this.saving = this.app.multiCameraBusy = false }
    }
  },
  template: `
    <section class="capture-schedule" aria-label="定期撮影">
      <header class="schedule-heading">
        <h2>定期撮影</h2>
        <small v-if="running">撮影中の設定　{{ activeTarget }}</small>
        <capture-progress />
        <div class="schedule-actions">
          <button type="button" class="secondary" :disabled="saving || !!timerProblem" @click="apply()">{{ !multi && applied ? '合成を解除' : '定期撮影に適用' }}</button>
          <button v-if="running" type="button" class="with-icon secondary danger-button" :disabled="saving" @click="stop"><app-icon name="stop" />定期撮影を停止</button>
          <button v-else type="button" class="with-icon" :disabled="saving || !!timerProblem" @click="apply(true)"><app-icon name="timer" />定期撮影を開始</button>
        </div>
      </header>
      <fieldset class="schedule-options" :disabled="saving">
        <div class="schedule-source" role="group" aria-label="撮影方法">
          <button type="button" :aria-pressed="!multi" @click="choose('camera')">カメラ</button>
          <button type="button" :aria-pressed="multi" @click="choose(multi ? source : applied ? 'applied' : 'draft')">マルチカメラ</button>
        </div>
        <div class="schedule-layout">
          <select v-if="multi && applied && draft" aria-label="定期撮影に使う配置" :value="source" @change="choose($event.target.value)">
            <option value="applied">適用中の配置</option><option value="draft">編集中の配置</option>
          </select>
          <span>{{ planName }}</span>
          <small v-if="editor" title="合成画像のサイズ">{{ editor.layout.width }} × {{ editor.layout.height }} px</small>
          <button type="button" class="link-button" :disabled="app.processing" @click="editLayout">{{ multi ? '配置を編集' : '構図を編集' }}</button>
        </div>
        <label class="schedule-interval">間隔<input type="number" aria-label="撮影間隔（秒）" min="10" max="86400" step="1" v-model.number="timing.captureIntervalSec" @input="error=''">秒</label>
        <button type="button" class="secondary with-icon" :aria-expanded="timingExpanded" @click="timingExpanded=!timingExpanded"><app-icon name="settings" />初回の設定</button>
      </fieldset>
      <fieldset v-if="timingExpanded" class="schedule-initial" :disabled="saving">
        <label>初回待機<input type="number" aria-label="最初の待ち時間（秒）" min="0" step="1" v-model.number="timing.initialDelaySec" @input="error=''">秒</label>
        <label><input type="checkbox" v-model="timing.captureOnStart">開始時にも撮影</label>
      </fieldset>
      <p ref="hint" class="schedule-hint" tabindex="-1" role="status" :class="{ failed: error || timerProblem }">
        <span v-if="editor?.temporary" class="schedule-plus">VRC+ 必須</span>
        {{ error || timerProblem || firstShot + timerHint }}
      </p>
      <p v-if="running && app.captureStatus?.lastNotice" role="status" class="schedule-hint">{{ app.captureStatus.lastNotice }}</p>
      <p v-if="running && app.captureStatus?.lastError" role="status" class="schedule-hint failed">前回の撮影 ・ {{ app.captureStatus.lastError }}</p>
    </section>
  `
}
