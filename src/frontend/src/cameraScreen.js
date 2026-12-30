import { aimAtHead, horizontalFov, localToWorld, moveAround, normalizeAngle, round, worldToLocal, yawToward } from './cameraGeometry.js'
import { intervalLabel } from './connectionAdvice.js'
import { sortPhotos } from './photoLibrary.js'

const defaultViewIds = new Set(['front', 'back', 'diagonal'])

export const CameraScreen = {
  name: 'CameraScreen',
  inject: ['app'],
  data() { return { selectedId: '', drag: null, intervalOpen: false, testing: false } },
  computed: {
    views() { return this.app.autoCaptureViews },
    view() { return this.views.find(({ id }) => id === this.selectedId) || this.views[0] || null },
    fallback() { return this.app.effectiveAutoCapturePreplacedLocalAnchor },
    schedule() { return this.app.autoCaptureSettings.schedule },
    intervalText() { return `${intervalLabel(this.schedule.captureIntervalSec)}に${this.app.enabledAutoCaptureViewCount}構図` },
    canReset() { return defaultViewIds.has(this.view?.id) },
    basis() {
      const beacon = this.app.connection?.beacon
      if (this.app.autoCaptureSettings.playerLocal.basisSource === 'manual') return this.app.autoCaptureSettings.playerLocal.calibrated ? this.app.autoCaptureSettings.playerLocal.basisPose : null
      return beacon?.fresh ? beacon.pose : null
    },
    latestPhotos() {
      const latest = {}
      for (const item of sortPhotos(this.app.state.history)) {
        if (item.kind === 'autoCapture' && item.viewId && !latest[item.viewId] && !item.localDeleted) latest[item.viewId] = item
      }
      return latest
    },
    placed() {
      return this.views.map((view) => {
        const pose = this.localPose(view)
        return { view, pose, yaw: pose && view.lookAtMe ? aimAtHead(pose.position).y : pose?.rotation.y }
      }).filter(({ pose }) => pose)
    },
    // 図に入る広さ。動かしている間は、つまんだ点がずれないように固定する。
    range() {
      if (this.drag) return this.drag.range
      const farthest = Math.max(0, ...this.placed.map(({ pose }) => Math.hypot(pose.position.x, pose.position.z)))
      return Math.min(60, Math.max(2.4, Math.ceil(farthest * 1.35 * 2) / 2))
    },
    unit() { return this.range / 2.4 },
    rings() {
      const step = [1, 2, 5, 10, 20].find((value) => this.range / value <= 4) || 20
      return [step, step * 2, step * 3]
    },
    viewBox() { return [-this.range, -this.range, this.range * 2, this.range * 2].join(' ') },
    testResult() { return this.view ? this.app.autoCaptureTestResults[this.view.id] : null }
  },
  watch: { 'view.id': { immediate: true, handler(id) { if (id) this.selectedId = id } } },
  unmounted() { this.endDrag() },
  methods: {
    round,
    localPose(view) {
      if (view.coordinateSpace !== 'world') return view.pose
      return this.basis ? worldToLocal(this.basis, view.pose) : null
    },
    setLocalPose(view, pose) {
      if (view.lookAtMe) pose = this.aimed(pose)
      const next = view.coordinateSpace === 'world' ? localToWorld(this.basis, pose) : pose
      for (const part of ['position', 'rotation']) {
        for (const axis of ['x', 'y', 'z']) view.pose[part][axis] = round(next[part][axis])
      }
    },
    // aimed は自分の方を向かせる構図の角度を、VRChatが合わせる向きにそろえる。
    aimed(pose) {
      const aim = aimAtHead(pose.position)
      return { position: pose.position, rotation: { x: round(aim.x, 1), y: round(aim.y, 1), z: pose.rotation.z } }
    },
    toggleLookAtMe(view) {
      view.lookAtMe = !view.lookAtMe
      const pose = this.localPose(view)
      if (pose) this.setLocalPose(view, this.aimed(pose))
      this.commit()
    },
    commit() { this.app.commitConfig() },
    toggle(view, key) {
      view[key] = !view[key]
      this.commit()
    },
    clampNumber(view, key, min, max) {
      const value = Number(view[key])
      view[key] = Number.isFinite(value) ? Math.min(max, Math.max(min, value)) : min
      this.commit()
    },
    commitPose(view) {
      for (const part of ['position', 'rotation']) {
        for (const axis of ['x', 'y', 'z']) view.pose[part][axis] = Number.isFinite(Number(view.pose[part][axis])) ? Number(view.pose[part][axis]) : 0
      }
      const pose = this.localPose(view)
      if (view.lookAtMe && pose) this.setLocalPose(view, pose)
      this.commit()
    },
    cone(view) {
      const half = horizontalFov(view.zoom) / 2 * Math.PI / 180
      const length = this.range * 0.75
      return `M0 0L${-Math.sin(half) * length} ${-Math.cos(half) * length}A${length} ${length} 0 0 1 ${Math.sin(half) * length} ${-Math.cos(half) * length}z`
    },
    stagePoint(event) {
      const matrix = this.$refs.stage.getScreenCTM()
      if (!matrix) return null
      const point = new DOMPoint(event.clientX, event.clientY).matrixTransform(matrix.inverse())
      return { x: point.x, z: -point.y }
    },
    startDrag(event, view, turning = false) {
      if (event.button !== 0) return
      this.selectedId = view.id
      if (this.fallback) return
      event.preventDefault()
      const point = this.stagePoint(event)
      const pose = this.localPose(view)
      if (!point || !pose) return
      this.drag = { id: view.id, turning, range: this.range, dx: pose.position.x - point.x, dz: pose.position.z - point.z, moved: false }
      window.addEventListener('pointermove', this.moveDrag)
      window.addEventListener('pointerup', this.endDrag)
      window.addEventListener('pointercancel', this.endDrag)
    },
    moveDrag(event) {
      const view = this.views.find(({ id }) => id === this.drag?.id)
      const point = this.stagePoint(event)
      if (!view || !point) return
      const pose = this.localPose(view)
      if (!pose) return
      this.drag.moved = true
      if (this.drag.turning) {
        this.setLocalPose(view, { ...pose, rotation: { ...pose.rotation, y: yawToward(pose.position.x, pose.position.z, point.x, point.z) } })
        return
      }
      this.setLocalPose(view, moveAround(pose, point.x + this.drag.dx, point.z + this.drag.dz))
    },
    endDrag() {
      window.removeEventListener('pointermove', this.moveDrag)
      window.removeEventListener('pointerup', this.endDrag)
      window.removeEventListener('pointercancel', this.endDrag)
      const moved = this.drag?.moved
      this.drag = null
      if (moved) this.commit()
    },
    nudge(event, view) {
      const move = { ArrowUp: [0, 0.1], ArrowDown: [0, -0.1], ArrowLeft: [-0.1, 0], ArrowRight: [0.1, 0] }[event.key]
      const pose = this.localPose(view)
      if (!move || this.fallback || !pose) return
      event.preventDefault()
      this.selectedId = view.id
      this.setLocalPose(view, moveAround(pose, pose.position.x + move[0], pose.position.z + move[1]))
      this.commit()
    },
    changeSpace(view, space) {
      if (view.coordinateSpace === space) return
      // 基準位置が分かる間は、見た目の位置を保ったまま座標の種類だけを変える。
      if (this.basis) {
        const pose = space === 'world' ? localToWorld(this.basis, view.pose) : worldToLocal(this.basis, view.pose)
        for (const part of ['position', 'rotation']) {
          for (const axis of ['x', 'y', 'z']) view.pose[part][axis] = round(part === 'rotation' ? normalizeAngle(pose[part][axis]) : pose[part][axis])
        }
      }
      view.coordinateSpace = space
      this.commit()
    },
    addView() {
      this.app.autoCaptureSettings.views.push(this.app.newAutoCaptureView({ coordinateSpace: 'player_local', lookAtMe: true, pose: { position: { x: -0.8, y: 0.1, z: 1.2 }, rotation: { x: 4, y: 146.3 } } }))
      this.app.normalizeAutoCaptureViewOrders()
      this.selectedId = this.views[this.views.length - 1].id
      this.commit()
    },
    duplicate(view) {
      const known = new Set(this.views.map(({ id }) => id))
      this.app.duplicateAutoCaptureView(view)
      this.selectedId = this.views.find(({ id }) => !known.has(id))?.id || view.id
      this.commit()
    },
    async remove(view) {
      if (!(await this.app.ask({ title: `構図「${view.name}」を削除しますか`, message: '撮った写真は消えません。', action: '構図を削除' }))) return
      const index = this.views.indexOf(view)
      this.app.deleteAutoCaptureView(view)
      this.selectedId = (this.views[index] || this.views[index - 1])?.id || ''
      this.commit()
    },
    move(view, direction) {
      this.app.moveAutoCaptureView(view, direction)
      this.commit()
    },
    // run は画面の変更を保存し終えてから、本体側の保存済み構図を使う操作を行う。
    async run(action) {
      if (!(await this.app.flushConfig())) return
      await action(this.view)
      this.app.rememberAppliedConfig()
    },
    async resetAll() {
      if (!(await this.app.ask({ title: '最初の3構図に戻しますか', message: 'いまの構図はすべて消えます。撮った写真は消えません。', action: '3構図に戻す' }))) return
      await this.run(() => this.app.resetCameraViewsToDefaults())
    },
    async test() {
      if (this.testing) return
      this.testing = true
      try {
        await this.run((view) => this.app.testAutoCaptureView(view))
        this.app.state.history = await this.app.loadHistory()
      } finally {
        this.testing = false
      }
    },
    commitInterval() {
      const schedule = this.schedule
      schedule.captureIntervalSec = Math.max(10, Math.round(Number(schedule.captureIntervalSec) || 10))
      schedule.initialDelaySec = Math.max(0, Math.round(Number(schedule.initialDelaySec) || 0))
      this.commit()
    },
    setInterval(seconds) {
      this.schedule.captureIntervalSec = seconds
      this.commitInterval()
    }
  },
  template: `
    <section class="camera">
      <aside class="shots" aria-label="構図の一覧">
        <article v-for="item in views" :key="item.id" class="shot" :class="{ on: view && item.id === view.id, off: !item.enabled }">
          <button type="button" class="shot-image" :aria-label="item.name + 'を編集'" :aria-pressed="Boolean(view && item.id === view.id)" @click="selectedId = item.id">
            <img v-if="latestPhotos[item.id] && app.photoSource(latestPhotos[item.id])" :src="app.photoSource(latestPhotos[item.id])" alt="" @error="app.photoFailed(latestPhotos[item.id])" />
            <camera-preview v-else :view="item" :pose="localPose(item)" />
            <span v-if="!latestPhotos[item.id]" class="shot-tag">予想</span>
          </button>
          <div class="shot-name">
            <strong>{{ item.name || '名前なし' }}</strong>
            <label class="switch" :title="item.enabled ? '撮影する' : '撮影しない'"><input type="checkbox" :checked="item.enabled" :aria-label="item.name + 'を撮影する'" @change="toggle(item, 'enabled')" /><span></span></label>
          </div>
        </article>
        <button type="button" class="secondary" @click="addView">構図を追加</button>
      </aside>

      <div class="stage">
        <svg ref="stage" :viewBox="viewBox" preserveAspectRatio="xMidYMid meet" aria-label="自分を真上から見た、カメラの配置図">
          <defs><pattern id="stage-grid" :width="rings[0] / 2" :height="rings[0] / 2" patternUnits="userSpaceOnUse"><path :d="'M' + rings[0] / 2 + ' 0H0V' + rings[0] / 2" fill="none" class="stage-grid" :stroke-width="unit * 0.007" /></pattern></defs>
          <rect :x="-range * 5" :y="-range * 5" :width="range * 10" :height="range * 10" fill="url(#stage-grid)" />
          <g class="stage-ring" :stroke-width="unit * 0.008" :stroke-dasharray="unit * 0.03 + ' ' + unit * 0.04">
            <circle v-for="ring in rings" :key="ring" :r="ring" />
          </g>
          <text v-for="ring in rings" :key="'t' + ring" class="stage-text" :x="-ring - unit * 0.04" :y="-unit * 0.04" text-anchor="end" :font-size="unit * 0.095">{{ ring }}m</text>
          <g class="stage-self" :transform="'scale(' + unit + ')'">
            <path d="M-.07 -.24L0 -.37L.07 -.24z" class="nose" />
            <ellipse rx=".25" ry=".13" class="shoulder" />
            <circle r=".16" class="head" />
          </g>
          <g v-for="entry in placed" :key="entry.view.id" class="stage-camera" :class="{ on: view && entry.view.id === view.id, off: !entry.view.enabled, locked: fallback }" :transform="'translate(' + entry.pose.position.x + ' ' + -entry.pose.position.z + ')'">
            <g :transform="'rotate(' + entry.yaw + ')'">
              <path class="cone" :d="cone(entry.view)" />
              <g v-if="view && entry.view.id === view.id && !fallback && !entry.view.lookAtMe" class="turn" @pointerdown.stop="startDrag($event, entry.view, true)">
                <line :y2="-unit * 0.42" :stroke-width="unit * 0.01" /><circle :cy="-unit * 0.42" :r="unit * 0.05" />
              </g>
              <g :transform="'scale(' + unit + ')'" class="body" tabindex="0" role="button" :aria-label="entry.view.name + 'のカメラ。矢印キーで動かせます'" @pointerdown="startDrag($event, entry.view)" @focus="selectedId = entry.view.id" @keydown="nudge($event, entry.view)">
                <circle r=".19" class="halo" />
                <rect x="-.08" y="-.06" width=".16" height=".17" rx=".03" /><path d="M-.04 -.06L-.08 -.13H.08L.04 -.06z" />
              </g>
            </g>
            <text :x="unit * 0.22" :y="unit * 0.04" :font-size="unit * 0.105">{{ entry.view.name }}</text>
          </g>
        </svg>
        <p class="stage-hint">{{ fallback ? 'フォールバックモード中は、VRChat側で固定したカメラをそのまま使います。' : '上が自分の正面。カメラをつまんで動かす' }}</p>
        <button v-if="fallback" type="button" class="secondary stage-fallback" @click="app.openSettingsTab('autoCapture')">モードを変える</button>
        <div v-if="view" class="stage-view">
          <camera-preview :view="view" :pose="localPose(view)" />
          <small>{{ view.name }}から撮れる絵（予想）</small>
        </div>
      </div>

      <aside v-if="view" class="camera-props" :aria-label="view.name + 'の設定'">
        <div class="camera-head">
          <input v-model.lazy.trim="view.name" aria-label="構図の名前" placeholder="構図の名前" @change="commit" />
          <span class="subtle">{{ view.coordinateSpace === 'world' ? 'ワールドに固定' : '自分についてくる' }}</span>
        </div>
        <fieldset :disabled="fallback">
          <div class="number-row">
            <label v-for="(label, axis) in { x: '左右 m', y: '高さ m', z: '前後 m' }" :key="axis"><small>{{ label }}</small><input type="number" step="0.05" v-model.lazy.number="view.pose.position[axis]" @change="commitPose(view)" /></label>
          </div>
          <div class="number-row">
            <label v-for="(label, axis) in { x: '上下角 °', y: '向き °', z: '傾き °' }" :key="axis"><small>{{ label }}</small><input type="number" step="1" v-model.lazy.number="view.pose.rotation[axis]" :disabled="Boolean(view.lookAtMe) && axis !== 'z'" :title="view.lookAtMe && axis !== 'z' ? '自分の方を向かせる間は自動で決まります' : ''" @change="commitPose(view)" /></label>
          </div>
          <label class="check-line"><input type="checkbox" :checked="Boolean(view.lookAtMe)" @change="toggleLookAtMe(view)" />VRChatの機能で自分の方を向かせる</label>
          <label class="slider"><span>拡大率</span><input type="number" min="20" max="150" step="1" aria-label="拡大率の数値" v-model.lazy.number="view.zoom" @change="clampNumber(view, 'zoom', 20, 150)" /><input type="range" min="20" max="150" step="1" v-model.number="view.zoom" @change="clampNumber(view, 'zoom', 20, 150)" /></label>
          <label class="slider"><span>明るさ</span><input type="number" min="-10" max="10" step="0.1" aria-label="明るさの数値" v-model.lazy.number="view.exposure" @change="clampNumber(view, 'exposure', -10, 10)" /><input type="range" min="-10" max="10" step="0.1" v-model.number="view.exposure" @change="clampNumber(view, 'exposure', -10, 10)" /></label>
          <div class="chip-group" role="group" aria-label="写すもの">
            <span>写すもの</span>
            <div><button v-for="(label, key) in { localPlayer: '自分', remotePlayer: '他の人', environment: 'ワールド' }" :key="key" type="button" class="chip" :class="{ on: view[key] }" :aria-pressed="Boolean(view[key])" @click="toggle(view, key)">{{ label }}</button></div>
          </div>
        </fieldset>
        <div class="camera-actions">
          <button type="button" class="secondary" @click="run(app.saveCurrentCameraPoseToView)" :disabled="fallback">いまのカメラ位置を使う</button>
          <button type="button" class="secondary" @click="run(app.moveCameraToView)" :disabled="fallback">VRChatのカメラをここへ動かす</button>
          <button type="button" @click="test" :disabled="testing">{{ testing ? '撮影しています' : '1枚ためし撮り' }}</button>
        </div>
        <div v-if="testResult" class="test-note" :class="{ warning: !testResult.ok }" role="status">
          <p>{{ testResult.message }}</p>
          <template v-for="(result, index) in testResult.results" :key="index">
            <img v-if="result.thumbnail" :src="result.thumbnail" alt="ためし撮りの結果" />
            <button v-if="result.outputPath || result.sourcePath" type="button" class="link-button" @click="app.revealAutoCaptureResult(result)">保存先を開く</button>
          </template>
        </div>
        <details>
          <summary>くわしい設定</summary>
          <label><small>位置の決め方</small><select :value="view.coordinateSpace" :disabled="fallback" @change="changeSpace(view, $event.target.value)"><option value="player_local">自分についてくる</option><option value="world">ワールドに固定</option></select></label>
          <div class="number-row two">
            <label title="0なら設定の共通値を使います"><small>構図の反映待ち ms</small><input type="number" min="0" max="30000" step="50" v-model.lazy.number="view.settleDelayMs" :disabled="fallback" @change="clampNumber(view, 'settleDelayMs', 0, 30000)" /></label>
            <label><small>撮影前の待ち ms</small><input type="number" min="0" max="30000" step="50" v-model.lazy.number="view.captureDelayMs" :disabled="fallback" @change="clampNumber(view, 'captureDelayMs', 0, 30000)" /></label>
          </div>
          <div class="button-row">
            <button type="button" class="secondary" @click="move(view, -1)" :disabled="views.indexOf(view) === 0">先に撮る</button>
            <button type="button" class="secondary" @click="move(view, 1)" :disabled="views.indexOf(view) === views.length - 1">後に撮る</button>
            <button type="button" class="secondary" @click="duplicate(view)">複製</button>
            <button type="button" class="secondary" v-if="canReset" @click="run(app.resetCameraPoseToDefault)" :disabled="fallback">最初の位置へ戻す</button>
            <button type="button" class="secondary danger-button" @click="remove(view)">構図を削除</button>
          </div>
          <div class="button-row">
            <button type="button" class="link-button" @click="resetAll" :disabled="fallback">最初の3構図に戻す</button>
            <button type="button" class="link-button" @click="app.openSettingsTab('autoCapture')">撮影方式や待機時間を変える</button>
          </div>
        </details>
      </aside>
      <aside v-else class="camera-props"><p class="subtle">構図がありません。左の「構図を追加」から作れます。</p><button type="button" class="secondary" @click="resetAll">最初の3構図に戻す</button></aside>

      <footer class="camera-run">
        <capture-progress bar />
        <span class="subtle run-interval">{{ intervalText }}</span>
        <div class="popover-anchor">
          <button type="button" class="secondary" :aria-expanded="intervalOpen" @click="intervalOpen = !intervalOpen">間隔を変える</button>
          <div v-if="intervalOpen" class="popover" @keydown.esc="intervalOpen = false">
            <div class="chip-group"><span>撮影の間隔</span><div><button v-for="seconds in [60, 180, 300, 600, 1800]" :key="seconds" type="button" class="chip" :class="{ on: schedule.captureIntervalSec === seconds }" :aria-pressed="schedule.captureIntervalSec === seconds" @click="setInterval(seconds)">{{ seconds / 60 }}分</button></div></div>
            <div class="number-row two">
              <label><small>間隔（秒、10以上）</small><input type="number" min="10" v-model.lazy.number="schedule.captureIntervalSec" @change="commitInterval" /></label>
              <label><small>最初の待ち時間（秒）</small><input type="number" min="0" v-model.lazy.number="schedule.initialDelaySec" @change="commitInterval" /></label>
            </div>
            <label class="check-line"><input type="checkbox" v-model="schedule.captureOnStart" @change="commit" />始めたときにも1回撮る</label>
            <button type="button" class="secondary" @click="intervalOpen = false">閉じる</button>
          </div>
        </div>
        <button type="button" :class="{ secondary: schedule.enabled }" @click="app.toggleAutoCapture">{{ schedule.enabled ? '自動撮影を止める' : '自動撮影を始める' }}</button>
      </footer>
    </section>
  `
}
