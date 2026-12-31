import { aimAtHead } from './cameraGeometry.js'
import { renderPreview } from './cameraPreviewRaster.js'

// 選択中の予想図は一覧と編集欄に同時に出るため、同じ構図の描画結果を共有する。
let lastKey
let lastFrame

export const CameraPreview = {
  name: 'CameraPreview',
  props: { pose: { type: Object, default: null }, view: { type: Object, required: true } },
  computed: {
    camera() {
      if (!this.pose || !this.view.lookAtMe) return this.pose
      return { position: this.pose.position, rotation: { ...aimAtHead(this.pose.position), z: this.pose.rotation.z } }
    },
    // 通信状態や撮影のカウントダウンだけが変わったときは再描画しない。
    frameKey() {
      if (!this.camera) return ''
      const { position: p, rotation: r } = this.camera
      return [p.x, p.y, p.z, r.x, r.y, r.z, this.view.zoom, this.view.localPlayer !== false, this.view.environment !== false].join(',')
    }
  },
  watch: {
    frameKey() {
      if (!this.pendingFrame) this.pendingFrame = requestAnimationFrame(this.draw)
    }
  },
  mounted() { this.draw() },
  beforeUnmount() { if (this.pendingFrame) cancelAnimationFrame(this.pendingFrame) },
  methods: {
    draw() {
      this.pendingFrame = 0
      const context = this.$refs.preview?.getContext('2d')
      if (!context || !this.camera) return
      if (lastKey !== this.frameKey) {
        const frame = renderPreview(this.camera, this.view.zoom, this.view.localPlayer !== false, this.view.environment !== false)
        lastFrame = new ImageData(frame.pixels, frame.width, frame.height)
        lastKey = this.frameKey
      }
      context.putImageData(lastFrame, 0, 0)
    }
  },
  template: `
    <canvas v-if="camera" ref="preview" class="camera-preview" width="480" height="270" role="img" :aria-label="view.name + 'から撮れる絵の予想'"></canvas>
    <svg v-else class="camera-preview" viewBox="0 0 320 180" role="img" aria-label="位置がまだ分かりません">
      <text x="160" y="94" text-anchor="middle">位置がまだ分かりません</text>
    </svg>
  `
}
