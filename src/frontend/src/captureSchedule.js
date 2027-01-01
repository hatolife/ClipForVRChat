import { api } from './appApi.js'
import { discordPost } from './automationRules.js'
import { cameraDraft, scheduleEditor, schedulePlan, scheduleProblem, scheduledEditor, timingDraft, timingProblem } from './collageSchedule.js'
import { intervalLabel } from './connectionAdvice.js'

// 開始時だけ初回設定を使う。動いている時計に撮影を追加しても、次の予定は動かさない。
export const CaptureSchedule = {
  name: 'CaptureSchedule',
  inject: ['app'],
  data() {
    const { config } = this.app.state
    const timing = timingDraft(config.autoCapture.schedule)
    const previous = this.app.scheduleDraft
    const resume = previous?.base === JSON.stringify(timing) ? previous : null
    const draft = cameraDraft(this.app)
    const applied = Boolean(config.scheduledCollage)
    const useDraft = draft && (!applied || this.app.scheduleFromEditor || (resume?.applied === applied && resume.source === 'draft'))
    return {
      draft, source: useDraft ? 'draft' : 'applied', timing: resume?.timing || timing,
      timingExpanded: Boolean(this.app.scheduleFromEditor || resume?.timingExpanded), saving: false, error: ''
    }
  },
  mounted() {
    if (this.app.scheduleFromEditor) this.$nextTick(() => this.$el?.scrollIntoView?.({ block: 'nearest' }))
    this.app.scheduleFromEditor = false
    this.app.scheduleDraft = null
  },
  beforeUnmount() {
    this.app.scheduleDraft = {
      base: JSON.stringify(timingDraft(this.schedule)), timing: { ...this.timing },
      timingExpanded: this.timingExpanded, source: this.source, applied: this.applied
    }
  },
  computed: {
    config() { return this.app.state.config },
    schedule() { return this.config.autoCapture.schedule },
    camera() { return Boolean(this.schedule.enabled) },
    multi() { return Boolean(this.config.multiCamera.schedule.enabled) },
    running() { return this.camera || this.multi },
    applied() { return Boolean(this.config.scheduledCollage) },
    timingChanged() { return JSON.stringify(this.timing) !== JSON.stringify(timingDraft(this.schedule)) },
    changed() { return this.timingChanged || this.source === 'draft' },
    showSave() { return this.timingExpanded || this.timingChanged || (this.applied && this.source === 'draft') },
    interval() { return intervalLabel(this.schedule.captureIntervalSec) },
    editor() {
      const fromDraft = this.source === 'draft'
      const state = fromDraft ? this.draft : scheduledEditor(this.config)
      return state ? scheduleEditor(state, this.app, this.timing, fromDraft) : null
    },
    cameraCount() { return this.app.autoCaptureViews.filter(v => v.enabled).length },
    planName() {
      if (!this.editor) return '配置を選択'
      const { layout, sequential, temporary } = this.editor
      const mode = sequential ? '順次撮影' : temporary ? '固定Dolly' : 'Spout送信元'
      return mode + ' ・ ' + layout.panels.length + '枠'
    },
    cameraProblem() {
      return this.cameraCount || this.app.effectiveAutoCapturePreplacedLocalAnchor ? '' : '「カメラ」で撮影する構図をオンにしてください。'
    },
    timingProblem() { return timingProblem(this.timing) },
    timerProblem() {
      if (!this.editor) return '「マルチカメラ」で配置を選んでください。'
      if (this.source === 'draft' && this.draft.editing) return '編集中の構図を保存するか、キャンセルしてください。'
      return scheduleProblem(this.editor)
    },
    firstShot() {
      if (this.running || this.timingProblem) return ''
      const t = this.timing
      const wait = t.initialDelaySec + (t.captureOnStart ? 0 : t.captureIntervalSec)
      return wait ? '初回は' + wait + '秒後。' : '開始時にも撮影。'
    },
    cameraHint() { return this.outputHint(false) },
    timerHint() { return this.outputHint(true) },
    results() {
      return [
        { name: 'カメラ', status: this.camera && this.app.captureStatus },
        { name: 'マルチカメラ', status: this.multi && this.app.multiCaptureStatus }
      ].filter(({ status }) => status?.lastNotice || status?.lastError)
    }
  },
  methods: {
    outputHint(multi) {
      const { discord, similarity } = this.config.autoCapture
      const editor = multi && this.editor
      const subject = editor?.sequential ? (editor.layout.onlyComposite ? '合成画像のみを' : '両方を') : ''
      const post = (multi ? this.config.multiCamera.uploadDiscord : discord.enabled) && discord.includeImages ? '・' + discordPost(this.config, true, subject) : ''
      const hint = similarity?.mode === 'all' ? '似た写真は保存・投稿を省きます。'
        : similarity?.mode === 'discord' && post ? '似た写真は投稿だけ省きます。' : ''
      if (!editor) return '構図ごとに保存' + post + '。' + hint
      if (editor.sequential) return '各構図と合成画像を保存' + post + '。' + hint
      const output = '合成画像を保存' + post + '。' + hint
      return editor.temporary ? output : output + '指定した送信元の映像を使います。'
    },
    focusProblem() { this.$nextTick(() => this.$refs.hint?.focus()) },
    choose(source) {
      this.source = source
      this.error = ''
    },
    editLayout(multi) {
      if (!multi) return this.app.navigateTo('camera')
      if (this.source === 'applied') return this.app.showMultiCamera('定期撮影')
      return this.app.navigateTo('multiCamera', { draft: this.draft })
    },
    toggle(target) {
      return this[target] ? this.stop(target) : this.apply(target)
    },
    async apply(target = 'save') {
      if (this.saving || this.app.multiCameraBusy) return
      const camera = target === 'camera' || target === 'both'
      const multi = target === 'multi' || target === 'both'
      const save = target === 'save'
      if ((camera && this.camera) || (multi && this.multi)) return
      const withPlan = multi || (save && this.source === 'draft' && (this.applied || !this.timerProblem))
      this.error = this.timingProblem || (camera && this.cameraProblem) || (withPlan && this.timerProblem) || ''
      if (this.error) return this.focusProblem()
      this.saving = this.app.multiCameraBusy = true
      try {
        await this.app.configQueue
        if (this.app.configDirty && !(await this.app.flushConfig())) return
        const plan = withPlan ? schedulePlan(this.editor) : null
        const timing = save || !this.running ? { ...this.timing } : null
        if (plan) await api.PreviewCollage(plan.layout)
        const joined = this.running && !save
        if (await this.app.applyCaptureSchedule({ timing, plan, camera: camera || undefined, multi: multi || undefined })) {
          if (timing) this.timing = timingDraft(this.schedule)
          if (plan) this.source = 'applied'
          this.app.showToast(save ? '定期撮影の設定を保存しました。' : joined ? '次の定期撮影から追加します。' : '定期撮影を開始しました。')
        }
      } catch (e) { this.error = String(e); this.focusProblem() }
      finally { this.saving = this.app.multiCameraBusy = false }
    },
    async forgetLayout() {
      if (this.multi || !this.applied || this.app.multiCameraBusy) return
      if (!(await this.app.ask({ title: '定期撮影の配置を解除しますか', message: 'マルチカメラで編集中の配置や撮影した写真は残ります。', action: '解除する' }))) return
      this.saving = this.app.multiCameraBusy = true
      try {
        const draft = this.draft || scheduledEditor(this.config)
        if (await this.app.applyCaptureSchedule({ plan: { layout: null, spout: null } })) {
          this.draft = draft
          this.choose('draft')
        }
      } finally { this.saving = this.app.multiCameraBusy = false }
    },
    async stop(target = 'both') {
      if (this.saving || this.app.multiCameraBusy || !this.running) return
      this.saving = this.app.multiCameraBusy = true
      try {
        this.error = ''
        const flags = target === 'both' ? { camera: false, multi: false } : { [target]: false }
        await this.app.applyCaptureSchedule(flags)
      } finally { this.saving = this.app.multiCameraBusy = false }
    }
  },
  template: `
    <div class="capture-schedule" role="group" aria-label="定期撮影の共通設定">
      <div class="schedule-line">
        <label class="schedule-interval"><app-icon name="timer" />撮影間隔<input type="number" aria-label="撮影間隔（秒）" min="10" max="86400" step="1" v-model.number="timing.captureIntervalSec" :disabled="app.multiCameraBusy" @input="error=''">秒</label>
        <capture-progress v-if="running" shared />
        <small v-else class="schedule-first">{{ firstShot }}</small>
        <div class="schedule-actions">
          <button type="button" class="secondary with-icon" aria-label="初回と詳細設定" title="撮影の初回設定とマルチカメラの配置" :aria-expanded="timingExpanded" @click="timingExpanded=!timingExpanded"><app-icon name="settings" />詳細</button>
          <button v-if="showSave" type="button" aria-label="定期撮影の設定を保存" :disabled="app.multiCameraBusy || !!timingProblem || !changed" @click="apply()">保存</button>
        </div>
      </div>
      <p v-if="error || timingProblem" ref="hint" tabindex="-1" class="schedule-hint failed" role="alert">{{ error || timingProblem }}</p>
      <p v-else-if="timingChanged" class="schedule-hint unsaved-plan" role="status">現在は{{ interval }}。撮影間隔と初回の変更は「保存」で反映します。</p>
      <p v-if="applied && source === 'draft'" class="schedule-hint unsaved-plan" role="status">編集中の配置を選択しています。{{ multi ? '現在の撮影は' + app.multiCaptureTarget + '。' : '' }}「保存」で反映します。</p>
      <p v-if="editor?.temporary" class="schedule-hint">
        <span class="schedule-plus">VRC+ 必須</span>
        マルチカメラの固定Dollyは毎回{{ editor.backupEnabled ? '経路をバックアップしてから' : '経路を保存せずに' }}上書きします。撮影の合間は静止経路で退避し、「カメラの退避を解除」で手元に戻せます。
      </p>
      <fieldset v-if="timingExpanded" class="schedule-initial" :disabled="app.multiCameraBusy">
        <div class="schedule-options">
          <label>初回待機<input type="number" aria-label="最初の待ち時間（秒）" min="0" step="1" v-model.number="timing.initialDelaySec" @input="error=''">秒</label>
          <label><input type="checkbox" v-model="timing.captureOnStart">開始時にも撮影</label>
          <button v-if="!running" type="button" class="secondary" :disabled="!!cameraProblem || !!timerProblem || !!timingProblem" @click="apply('both')">両方を開始</button>
          <button v-else-if="camera && multi" type="button" class="secondary danger-button" @click="stop()">両方を停止</button>
        </div>
        <small>{{ running ? '途中でオンにした対象は次回から加わります。初回の設定は両方を止めた後の開始時に使います。' : '初回から両方撮る場合は「両方を開始」を押してください。' }} 両方オンのときは、マルチカメラ、カメラの順に撮影します。</small>
        <div class="schedule-choice">
          <strong>マルチカメラの配置</strong>
          <select v-if="applied && draft" aria-label="定期撮影に使う配置" :value="source" @change="choose($event.target.value)">
            <option value="applied">保存済みの配置</option><option value="draft">編集中の配置</option>
          </select>
          <span>{{ planName }}</span>
          <small v-if="editor">{{ editor.layout.width }} × {{ editor.layout.height }} px</small>
          <button v-if="applied && !multi" type="button" class="link-button" @click="forgetLayout">定期撮影の配置を解除</button>
        </div>
        <p class="schedule-hint" :class="{ failed: cameraProblem }">カメラ ・ {{ cameraProblem || cameraHint }}</p>
        <p v-if="!timingProblem" class="schedule-hint" :class="{ failed: timerProblem }">マルチカメラ ・ {{ timerProblem || timerHint }}</p>
      </fieldset>
      <div v-for="result in results" :key="result.name" role="status" class="schedule-result">
        <strong>{{ result.name }}</strong>
        <span v-if="result.status.lastNotice">{{ result.status.lastNotice }}</span>
        <span v-if="result.status.lastError" class="failed">前回の撮影 ・ {{ result.status.lastError }}</span>
      </div>
    </div>
  `
}
