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
      timingExpanded: resume?.timingExpanded ?? false, saving: false, error: ''
    }
  },
  mounted() {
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
    targets() {
      return [
        { id: 'camera', name: 'カメラ', icon: 'camera', on: this.camera, status: this.app.captureStatus,
          summary: this.cameraCount + '構図', problem: this.cameraProblem, hint: this.cameraHint },
        { id: 'multi', name: 'マルチカメラ', icon: 'grid', on: this.multi, status: this.app.multiCaptureStatus,
          summary: this.planName, problem: this.timingProblem ? '' : this.timerProblem, hint: this.timerHint }
      ]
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
      if (!editor.temporary) return output + '指定した送信元の映像を使います。'
      return output + (editor.backupEnabled ? '毎回Dolly経路をバックアップし、撮影後に退避します。' : '毎回Dolly経路を上書きし、撮影後に退避します。')
    },
    focusProblem() { this.$refs.hint?.focus() },
    choose(source) {
      this.source = source
      this.error = ''
    },
    editLayout(multi) {
      if (!multi) return this.app.navigateTo('camera')
      if (this.source === 'applied') return this.app.showMultiCamera('定期撮影')
      return this.app.navigateTo('multiCamera', { draft: this.draft })
    },
    toggle(target, event) {
      if (event) event.currentTarget.checked = this[target]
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
      } catch (e) { this.error = String(e) }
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
    <section class="capture-schedule" aria-label="定期撮影">
      <header class="schedule-line">
        <h2>定期撮影</h2>
        <capture-progress shared />
        <label class="schedule-interval">間隔<input type="number" aria-label="撮影間隔（秒）" min="10" max="86400" step="1" v-model.number="timing.captureIntervalSec" :disabled="app.multiCameraBusy" @input="error=''">秒</label>
        <div class="schedule-actions">
          <button type="button" class="secondary with-icon" aria-label="初回と詳細設定" :aria-expanded="timingExpanded" @click="timingExpanded=!timingExpanded"><app-icon name="settings" />詳細</button>
          <button type="button" class="secondary" aria-label="定期撮影の設定を保存" :disabled="app.multiCameraBusy || !!timingProblem || !changed" @click="apply()">保存</button>
          <button v-if="!running" type="button" class="with-icon" :disabled="app.multiCameraBusy || !!cameraProblem || !!timerProblem || !!timingProblem" @click="apply('both')"><app-icon name="timer" />両方を開始</button>
          <button v-else type="button" class="with-icon secondary danger-button" :disabled="app.multiCameraBusy" @click="stop()"><app-icon name="stop" />{{ camera && multi ? '両方を停止' : '停止' }}</button>
        </div>
      </header>
      <fieldset v-if="timingExpanded" class="schedule-initial" :disabled="app.multiCameraBusy">
        <label>初回待機<input type="number" aria-label="最初の待ち時間（秒）" min="0" step="1" v-model.number="timing.initialDelaySec" @input="error=''">秒</label>
        <label><input type="checkbox" v-model="timing.captureOnStart">開始時にも撮影</label>
        <small v-if="running">初回の設定は、両方を停止してから次に開始するときに反映されます。</small>
        <button v-if="applied && !multi" type="button" class="link-button" @click="forgetLayout">定期撮影の配置を解除</button>
      </fieldset>
      <p ref="hint" tabindex="-1" class="schedule-hint" role="status" :class="{ failed: error || timingProblem }">
        <template v-if="error || timingProblem">{{ error || timingProblem }}</template>
        <template v-else>
          <span v-if="running && timingChanged" class="unsaved-plan">現在は{{ interval }}。変更は「保存」で反映します。</span>
          {{ firstShot }}{{ camera && multi ? '同じ時刻に予約し、マルチカメラ、カメラの順に撮影します。' : running ? 'もう片方をオンにすると、次の撮影から一緒に撮ります。' : '撮影する対象をオンにしてください。両方を選ぶと同じ間隔で順に撮ります。' }}
        </template>
      </p>
      <div class="schedule-targets">
        <section v-for="target in targets" :key="target.id" class="schedule-target" :aria-label="target.name + 'の定期撮影'">
          <div class="schedule-layout">
            <label class="switch"><input type="checkbox" :aria-label="target.name + 'の定期撮影'" :checked="target.on" :disabled="app.multiCameraBusy" @change="toggle(target.id, $event)"><span></span></label>
            <h3><app-icon :name="target.icon" />{{ target.name }}</h3>
            <span>{{ target.summary }}</span>
            <button type="button" class="link-button" :disabled="app.processing || app.multiCameraBusy" @click="editLayout(target.id === 'multi')">{{ target.id === 'multi' ? '配置を編集' : '構図を編集' }}</button>
          </div>
          <div v-if="target.id === 'multi' && applied && draft" class="schedule-choice">
            <select aria-label="定期撮影に使う配置" :disabled="app.multiCameraBusy" :value="source" @change="choose($event.target.value)">
              <option value="applied">保存済みの配置</option><option value="draft">編集中の配置</option>
            </select>
            <small v-if="editor">{{ editor.layout.width }} × {{ editor.layout.height }} px</small>
          </div>
          <p class="schedule-hint" :class="{ failed: target.problem }">
            <span v-if="target.id === 'multi' && editor?.temporary" class="schedule-plus">VRC+ 必須</span>
            <span v-if="target.id === 'multi' && multi && source === 'draft'" class="unsaved-plan">現在は{{ app.multiCaptureTarget }}。配置の変更は「保存」で反映します。</span>
            {{ target.problem || target.hint }}
          </p>
          <p v-if="target.on && target.status?.lastNotice" role="status" class="schedule-hint">{{ target.status.lastNotice }}</p>
          <p v-if="target.on && target.status?.lastError" role="status" class="schedule-hint failed">前回の撮影 ・ {{ target.status.lastError }}</p>
        </section>
      </div>
    </section>
  `
}
