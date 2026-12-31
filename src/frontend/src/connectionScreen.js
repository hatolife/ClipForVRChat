import { hasPlayerBasis, isLastKnownBasis } from './oscText.js'
import { api } from './appApi.js'
import { isPositionLog } from './connectionAdvice.js'

const logLimit = 200

export const ConnectionScreen = {
  name: 'ConnectionScreen',
  inject: ['app'],
  data() { return { paused: null, hidePosition: true, checking: false, timer: null, unsubscribe: [] } },
  computed: {
    status() { return this.app.connection || {} },
    advice() { return this.app.advice },
    capture() { return this.app.autoCaptureSettings },
    forward() { return this.capture.osc.forward },
    evidence() { return this.app.connectionContext },
    beaconRow() {
      const beacon = this.status.beacon
      if (isLastKnownBasis(beacon)) return { level: 'ok', text: 'AvatarBeacon 前回の位置' }
      return beacon?.fresh ? { level: 'ok', text: 'AvatarBeacon 受信中' } : { level: 'off', text: 'AvatarBeacon 未受信' }
    },
    beaconText() {
      const beacon = this.status.beacon
      if (!hasPlayerBasis(beacon) || !beacon.pose) return '自分の位置はまだ分かりません'
      const value = axis => Number(beacon.pose.position?.[axis] || 0).toFixed(2)
      const label = isLastKnownBasis(beacon) ? '前回の位置' : '自分の位置'
      return `${label} x ${value('x')}、y ${value('y')}、z ${value('z')}`
    },
    beaconDetail() {
      const beacon = this.status.beacon
      if (!hasPlayerBasis(beacon)) return beacon?.error || ''
      const seconds = Math.max(0, Number(beacon.ageMs || 0) / 1000)
      const age = seconds < 60 ? `${seconds.toFixed(1)}秒` : `${Math.floor(seconds / 60)}分`
      return `向き ${Number(beacon.pose?.rotation?.y || 0).toFixed(1)}°、${age}前`
    },
    cameraRow() { return this.evidence.camera },
    videoText() {
      if (!this.evidence.stream) return '映像 使いません（Photo方式）'
      const sender = this.evidence.sender
      if (sender) return `送信元 ${sender.name}${sender.width && sender.height ? `、${sender.width} × ${sender.height}` : ''}`
      if (this.cameraRow.kind === 'frame') return `映像 ${(this.status.spoutFrameAgeMs / 1000).toFixed(1)}秒前に受信`
      if (this.app.spoutSendersLoading) return '送信元を確認中'
      return this.evidence.checked ? '該当する送信元は未検出' : '送信元は未確認'
    },
    merged() {
      return [...(this.app.oscLogEntries || []).map((entry) => ({ ...entry, key: `in-${entry.seq}` })), ...(this.app.oscSendLogEntries || []).map((entry) => ({ ...entry, key: `out-${entry.seq}` }))]
        .sort((a, b) => String(b.time).localeCompare(String(a.time)) || b.seq - a.seq)
    },
    entries() {
      let entries = this.paused || this.merged
      if (this.hidePosition) entries = entries.filter((entry) => !isPositionLog(entry))
      const query = String(this.app.oscLogFilter || '').trim()
      if (query && !this.app.oscLogFilterError) {
        const pattern = new RegExp(query, 'i')
        entries = entries.filter((entry) => pattern.test(this.app.formatOSCLogLine(entry)))
      }
      return entries.slice(0, logLimit)
    }
  },
  async mounted() {
    this.timer = window.setInterval(() => { void this.app.refreshConnection() }, 1000)
    const listen = (name, key) => {
      const stop = window.runtime?.EventsOn?.(name, (entries) => { this.app[key] = Array.isArray(entries) ? entries : [] })
      if (stop) this.unsubscribe.push(stop)
    }
    listen('osc-log:entries', 'oscLogEntries')
    listen('osc-send-log:entries', 'oscSendLogEntries')
    await this.recheck()
  },
  unmounted() {
    window.clearInterval(this.timer)
    for (const stop of this.unsubscribe) stop()
  },
  methods: {
    async recheck(manual = false) {
      this.checking = true
      try {
        if (manual && !hasPlayerBasis(this.status.beacon)) await api?.RecheckAvatarBeacon?.()
        await Promise.all([this.app.refreshConnection(), this.app.refreshOSCLogEntries()])
        if (this.evidence.stream) await this.app.refreshSpoutSenders()
      } finally {
        this.checking = false
      }
    },
    toggleForward() {
      if (!this.forward.enabled && !this.forward.targets.length) {
        void this.app.openSettingsTab('osc')
        return
      }
      this.forward.enabled = !this.forward.enabled
      this.app.commitConfig()
    },
    async copyLog() {
      if (!api?.CopyText || !this.entries.length) return
      await this.app.copy([...this.entries].reverse().map((entry) => this.app.formatOSCLogLine(entry)).join('\n'))
    }
  },
  template: `
    <section class="connection">
      <header class="page-heading">
        <h2>接続</h2>
        <span class="status-label" :class="advice.level"><i class="dot" :class="advice.level"></i>{{ advice.label }}</span>
        <button type="button" class="with-icon" @click="recheck(true)" :disabled="checking"><app-icon name="refresh" />{{ checking ? '確認しています' : 'もう一度確認する' }}</button>
      </header>
      <div class="chain">
        <div class="node">
          <h3><app-icon name="screen" />VRChat</h3>
          <p><i class="dot" :class="status.receiving ? 'ok' : 'off'"></i>{{ status.receiving ? 'OSC オン' : 'OSC 未受信' }}</p>
          <p><i class="dot" :class="beaconRow.level"></i>{{ beaconRow.text }}</p>
          <p><i class="dot" :class="cameraRow.level"></i>{{ cameraRow.text }}</p>
        </div>
        <div class="wire"><span>受信 {{ status.listenPort }}</span><i :class="{ live: status.receiving }"></i><i class="live"></i><span>送信 {{ status.sendPort }}</span></div>
        <div class="node me">
          <h3><app-icon name="photos" />ClipForVRChat</h3>
          <p>{{ beaconText }}</p>
          <p v-if="beaconDetail">{{ beaconDetail }}</p>
          <p>{{ videoText }}</p>
        </div>
        <div class="wire"><span>転送 {{ forward.targets.map((target) => target.port).join('、') || '先なし' }}</span><i :class="{ live: forward.enabled }"></i><span>{{ forward.enabled ? '転送中' : '停止中' }}</span></div>
        <div class="node">
          <h3><app-icon name="share" />他のOSCアプリ</h3>
          <p v-for="(target, index) in forward.targets" :key="index"><i class="dot" :class="forward.enabled ? 'ok' : 'off'"></i>{{ target.host }}:{{ target.port }}</p>
          <p class="subtle">同じ信号を使うアプリへ、ここから分けて送ります。</p>
          <div class="button-row"><button type="button" class="secondary" @click="toggleForward">{{ forward.enabled ? '転送を止める' : forward.targets.length ? '転送を始める' : '転送先を決める' }}</button></div>
        </div>
      </div>

      <div class="connection-body">
        <section class="connection-log">
          <header>
            <h3>やりとりの記録</h3>
            <span class="count-label">{{ entries.length }}件</span>
          </header>
          <div class="log-tools">
            <label class="search-field">
              <app-icon name="search" />
              <input type="search" v-model="app.oscLogFilter" aria-label="記録の絞り込み（正規表現）" placeholder="絞り込み。例: usercamera|Grounded" />
            </label>
            <button type="button" class="secondary toggle" :class="{ on: hidePosition }" :aria-pressed="hidePosition" @click="hidePosition = !hidePosition">位置情報を隠す</button>
            <button type="button" class="secondary toggle" :class="{ on: paused }" :aria-pressed="Boolean(paused)" @click="paused = paused ? null : [...merged]">{{ paused ? '再開' : '一時停止' }}</button>
            <button type="button" class="secondary with-icon" :disabled="!entries.length" @click="copyLog"><app-icon name="copy" />コピー</button>
          </div>
          <p v-if="app.oscLogFilterError" class="setting-note warning">絞り込みの書き方が正しくありません: {{ app.oscLogFilterError }}</p>
          <div class="log-table" role="log">
            <p v-for="entry in entries" :key="entry.key" :class="[entry.direction, { bad: entry.status === 'error' || entry.status === 'invalid' }]" :title="app.formatOSCLogLine(entry)"><span>{{ entry.time }}</span><span>{{ app.oscLogDirectionLabel(entry.direction) }}</span><span>{{ entry.address || entry.error }}</span><span>{{ entry.values }}</span></p>
            <p v-if="!entries.length" class="log-empty"><app-icon name="activity" />{{ status.receiving ? '表示できる記録がありません。' : 'VRChatから信号が届くと、ここに並びます。' }}</p>
          </div>
          <form class="osc-send" @submit.prevent="app.sendDebugOSC"><input v-model="app.debugOSCInput" aria-label="手動で送るOSC" placeholder="/chatbox/input test" /><button type="submit" class="secondary with-icon" :disabled="app.debugOSCSending || !String(app.debugOSCInput || '').trim()"><app-icon name="send" />OSCを送る</button></form>
          <p v-if="app.debugOSCResult" :class="['setting-note', app.debugOSCResult.ok ? 'ok' : 'warning']">{{ app.debugOSCResult.message }} {{ app.debugOSCResult.address }}</p>
        </section>
        <aside class="connection-side">
          <section>
            <h3>いま必要なこと</h3>
            <p class="advice-title" :class="advice.level"><i class="dot" :class="advice.level"></i>{{ advice.title }}</p>
            <p>{{ advice.detail }}</p>
            <button v-if="advice.reviewPhotos" type="button" class="secondary" @click="app.navigateTo('main')">写真を見比べる</button>
          </section>
          <section>
            <h3>困ったとき</h3>
            <button type="button" class="secondary" @click="app.resetCameraOSC">カメラの状態を初期化</button>
            <button type="button" class="secondary" @click="app.createDiagnosticPackage" :disabled="app.diagnosticGenerating">不具合報告用データを作る</button>
            <button type="button" class="link-button" @click="app.openSettingsTab('osc')">ポートや転送先の設定</button>
          </section>
        </aside>
      </div>
    </section>
  `
}
