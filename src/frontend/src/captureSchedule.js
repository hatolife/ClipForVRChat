import { api } from './appApi.js'
import { discordPost } from './automationRules.js'
import { cameraDraft, scheduleEditor, schedulePlan, scheduleProblem, scheduledEditor, timingDraft, timingProblem } from './collageSchedule.js'
import { intervalLabel } from './connectionAdvice.js'

// 1行ごとに間隔・初回・エラーの下書きを持ち、保存・開始時にその行だけを適用する。
export const CaptureSchedule = {
  name: 'CaptureSchedule',
  inject: ['app'],
  props: { multi: Boolean },
  data() {
    const { config } = this.app.state
    const key = this.multi ? 'multiCamera' : 'autoCapture'
    const schedule = config[key].schedule
    const saved = timingDraft(schedule)
    const previous = this.app.scheduleDraft[key]
    const resume = previous?.base === JSON.stringify(saved) && previous.enabled === Boolean(schedule.enabled) ? previous : null
    const draft = this.multi ? cameraDraft(this.app) : null
    const applied = this.multi && Boolean(config.scheduledCollage)
    let source = applied ? 'applied' : 'draft'
    if (draft && (this.app.scheduleFromEditor || (resume?.applied === applied && resume.source === 'draft'))) source = 'draft'
    return {
      key, source, draft, timing: resume?.timing || saved,
      saving: false, error: '', timingExpanded: resume?.timingExpanded ?? false
    }
  },
  mounted() {
    if (this.multi) this.app.scheduleFromEditor = false
    delete this.app.scheduleDraft[this.key]
  },
  beforeUnmount() {
    this.app.scheduleDraft[this.key] = {
      base: JSON.stringify(timingDraft(this.schedule)), enabled: this.running, timing: { ...this.timing },
      timingExpanded: this.timingExpanded, source: this.source, applied: this.applied
    }
  },
  computed: {
    config() { return this.app.state.config },
    name() { return this.multi ? 'マルチカメラ' : 'カメラ' },
    schedule() { return this.config[this.key].schedule },
    status() { return this.multi ? this.app.multiCaptureStatus : this.app.captureStatus },
    running() { return Boolean(this.schedule.enabled) },
    applied() { return this.multi && Boolean(this.config.scheduledCollage) },
    changed() {
      return JSON.stringify(this.timing) !== JSON.stringify(timingDraft(this.schedule)) || (this.multi && this.source === 'draft')
    },
    editor() {
      const fromDraft = this.source === 'draft'
      if (!this.multi) return null
      const state = fromDraft ? this.draft : scheduledEditor(this.config)
      return state ? scheduleEditor(state, this.app, this.timing, fromDraft) : null
    },
    activeTarget() {
      const label = this.multi ? this.app.multiCaptureTarget : this.app.captureTarget
      return label + ' ・ ' + intervalLabel(this.schedule.captureIntervalSec)
    },
    cameraCount() { return this.app.autoCaptureViews.filter(v => v.enabled).length },
    planName() {
      if (!this.editor) return this.multi ? '配置を選択' : this.cameraCount + '構図'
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
      const post = (this.multi ? this.config.multiCamera.uploadDiscord : discord.enabled) && discord.includeImages ? '・' + discordPost(this.config, true, subject) : ''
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
      if (this.saving || this.app.multiCameraBusy || (start && this.running)) return
      this.error = this.timerProblem
      if (this.error) return
      this.saving = this.app.multiCameraBusy = true
      try {
        // 保留している保存・投稿先の確認を終えてから、配置と開始を一度に保存する。
        await this.app.configQueue
        if (this.app.configDirty && !(await this.app.flushConfig())) return
        if (this.timerProblem) return
        const plan = this.multi ? schedulePlan(this.editor) : null
        const timing = { ...this.timing }
        if (start) timing.enabled = true
        if (plan) await api.PreviewCollage(plan.layout)
        if (await this.app.applyCaptureTimer(this.multi, plan, timing)) {
          this.timing = timingDraft(this.schedule)
          if (this.multi) this.source = 'applied'
        }
      } catch (e) { this.error = String(e) }
      finally { this.saving = this.app.multiCameraBusy = false }
    },
    async forgetLayout() {
      if (this.running || !this.applied || this.app.multiCameraBusy) return
      if (!(await this.app.ask({ title: '定期撮影の配置を解除しますか', message: 'マルチカメラで編集中の配置や撮影した写真は残ります。', action: '解除する' }))) return
      this.saving = this.app.multiCameraBusy = true
      try {
        const draft = this.draft || scheduledEditor(this.config)
        if (await this.app.applyCaptureTimer(true, { layout: null, spout: null }, {})) {
          this.draft = draft
          this.choose('draft')
        }
      } finally { this.saving = this.app.multiCameraBusy = false }
    },
    async stop() {
      if (this.saving || this.app.multiCameraBusy || !this.running) return
      this.saving = this.app.multiCameraBusy = true
      try { await this.app.toggleAutoCapture(this.multi) }
      finally { this.saving = this.app.multiCameraBusy = false }
    }
  },
  template: `
    <section class="capture-schedule" :aria-label="name + 'の定期撮影'" :class="{ active: running }">
      <div class="schedule-line">
        <div class="schedule-layout">
          <h3><app-icon :name="multi ? 'grid' : 'camera'" />{{ name }}</h3>
          <span>{{ planName }}</span>
          <button type="button" class="link-button" :disabled="app.processing || app.multiCameraBusy" @click="editLayout">{{ multi ? '配置を編集' : '構図を編集' }}</button>
        </div>
        <capture-progress :multi="multi" />
        <label class="schedule-interval">間隔<input type="number" :aria-label="name + 'の撮影間隔（秒）'" min="10" max="86400" step="1" v-model.number="timing.captureIntervalSec" :disabled="app.multiCameraBusy" @input="error=''">秒</label>
        <div class="schedule-actions">
          <button type="button" class="secondary with-icon" :aria-label="name + 'の初回と詳細設定'" :aria-expanded="timingExpanded" @click="timingExpanded=!timingExpanded"><app-icon name="settings" />詳細</button>
          <button type="button" class="secondary" :aria-label="name + 'の定期撮影の設定を保存'" :disabled="app.multiCameraBusy || !!timerProblem || !changed" @click="apply()">保存</button>
          <button v-if="running" type="button" class="with-icon secondary danger-button" :aria-label="name + 'の定期撮影を停止'" :disabled="app.multiCameraBusy" @click="stop"><app-icon name="stop" />停止</button>
          <button v-else type="button" class="with-icon" :aria-label="name + 'の定期撮影を開始'" :disabled="app.multiCameraBusy || !!timerProblem" @click="apply(true)"><app-icon name="timer" />開始</button>
        </div>
      </div>
      <div v-if="multi && applied && draft" class="schedule-choice">
        <select aria-label="定期撮影に使う配置" :disabled="app.multiCameraBusy" :value="source" @change="choose($event.target.value)">
          <option value="applied">保存済みの配置</option><option value="draft">編集中の配置</option>
        </select>
        <small v-if="editor">{{ editor.layout.width }} × {{ editor.layout.height }} px</small>
      </div>
      <fieldset v-if="timingExpanded" class="schedule-initial" :disabled="app.multiCameraBusy">
        <label>初回待機<input type="number" :aria-label="name + 'の最初の待ち時間（秒）'" min="0" step="1" v-model.number="timing.initialDelaySec" @input="error=''">秒</label>
        <label><input type="checkbox" v-model="timing.captureOnStart">開始時にも撮影</label>
        <small v-if="running">初回の設定は次の開始時に反映されます。</small>
        <button v-if="applied && !running" type="button" class="link-button" @click="forgetLayout">定期撮影の配置を解除</button>
      </fieldset>
      <p ref="hint" class="schedule-hint" tabindex="-1" role="status" :class="{ failed: error || timerProblem }">
        <span v-if="editor?.temporary" class="schedule-plus">VRC+ 必須</span>
        <span v-if="running && changed" class="unsaved-plan">現在は{{ activeTarget }}。保存すると変更が反映されます。</span>
        {{ error || timerProblem || firstShot + timerHint }}
      </p>
      <p v-if="running && status?.lastNotice" role="status" class="schedule-hint">{{ status.lastNotice }}</p>
      <p v-if="running && status?.lastError" role="status" class="schedule-hint failed">前回の撮影 ・ {{ status.lastError }}</p>
    </section>
  `
}
