import { captureSummary } from './connectionAdvice.js'

// CaptureProgress は時計の更新を自分だけで行い、他の画面を描き直さないようにする。
export const CaptureProgress = {
  name: 'CaptureProgress',
  inject: ['app'],
  props: { multi: Boolean, bar: { type: Boolean, default: false } },
  data() { return { now: Date.now(), timer: null } },
  computed: {
    status() { return this.multi ? this.app.multiCaptureStatus : this.app.captureStatus },
    summary() { return captureSummary(this.status, this.now) }
  },
  watch: {
    // 予定が決まった直後に前回の時計で5分を「5:01」と表示しない。
    'status.nextAt'() { this.now = Date.now() }
  },
  mounted() { this.timer = window.setInterval(() => { this.now = Date.now() }, 500) },
  unmounted() { window.clearInterval(this.timer) },
  template: `
    <div class="capture-progress" :class="{ running: summary.running }">
      <div class="capture-time"><strong>{{ summary.text }}</strong><span class="subtle">{{ summary.note }}</span></div>
      <div v-if="bar" class="capture-cells" aria-hidden="true"><i v-for="cell in 40" :key="cell" :class="{ done: summary.running && cell <= summary.ratio * 40, now: summary.running && cell === Math.min(40, Math.floor(summary.ratio * 40) + 1) }"></i></div>
    </div>
  `
}
