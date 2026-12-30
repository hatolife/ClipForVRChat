import { aimAtHead, makeProjector } from './cameraGeometry.js'

// 頭の中心を原点とした、おおよその体つき。太さは半径で、単位はメートル。
const limbs = [
  { a: [-0.09, -0.75, 0], b: [-0.1, -1.42, 0], r: 0.065, c: 'leg' },
  { a: [0.09, -0.75, 0], b: [0.1, -1.42, 0], r: 0.065, c: 'leg' },
  { a: [-0.2, -0.28, 0], b: [-0.34, -0.72, 0.03], r: 0.045, c: 'arm' },
  { a: [0.2, -0.28, 0], b: [0.34, -0.72, 0.03], r: 0.045, c: 'arm' },
  { a: [0, -0.32, 0], b: [0, -0.68, 0], r: 0.17, c: 'body' },
  { a: [0, -0.1, 0], b: [0, -0.24, 0], r: 0.05, c: 'skin' },
  { a: [0, 0, 0], b: [0, 0.02, 0], r: 0.125, c: 'head' },
  { a: [0, 0.02, -0.035], b: [0, -0.06, -0.045], r: 0.145, c: 'hair' },
  { a: [-0.07, 0.085, 0.06], b: [0.07, 0.085, 0.06], r: 0.055, c: 'hair' },
  { a: [-0.075, 0.11, -0.01], b: [-0.09, 0.165, -0.01], r: 0.028, c: 'hair' },
  { a: [0.075, 0.11, -0.01], b: [0.09, 0.165, -0.01], r: 0.028, c: 'hair' }
]
const floor = -1.48

// CameraPreview は構図の数値から、撮れる絵のおおよその予想を描く。
export const CameraPreview = {
  name: 'CameraPreview',
  props: { pose: { type: Object, default: null }, view: { type: Object, required: true } },
  computed: {
    scene() {
      if (!this.pose) return null
      const pose = this.view.lookAtMe ? { position: this.pose.position, rotation: { ...aimAtHead(this.pose.position), z: this.pose.rotation.z } } : this.pose
      const project = makeProjector(pose, this.view.zoom)
      const line = (a, b) => this.clip(project, a, b)
      const floorLines = this.view.environment === false ? [] : Array.from({ length: 17 }, (_, index) => index - 8).flatMap((step) => [line([step, floor, -8], [step, floor, 8]), line([-8, floor, step], [8, floor, step])]).filter(Boolean)
      if (this.view.localPlayer === false) return { floorLines, parts: [], face: null }
      const parts = limbs.map((limb) => {
        const from = project(limb.a)
        const to = project(limb.b)
        const depth = (from.depth + to.depth) / 2
        return { ...limb, from, to, depth, width: limb.r * 2 * (from.scale + to.scale) / 2 }
      }).filter((part) => part.from.depth > 0.12 && part.to.depth > 0.12).sort((a, b) => b.depth - a.depth)
      // 顔は前面にあるため、カメラが正面側にあるときだけ描く。
      const { x, y, z } = pose.position
      const frontal = z / (Math.hypot(x, y, z) || 1)
      const eyes = [[-0.045, -0.01, 0.115], [0.045, -0.01, 0.115]].map(project)
      const mouth = project([0, -0.065, 0.11])
      const face = frontal > 0.15 && eyes[0].depth > 0.1 ? { eyes, mouth } : null
      return { floorLines, parts, face }
    }
  },
  methods: {
    // clip はカメラの後ろへ回り込む線を手前で切る。
    clip(project, a, b) {
      let from = a
      let to = b
      const near = 0.1
      const depthA = project(a).depth
      const depthB = project(b).depth
      if (depthA < near && depthB < near) return null
      if (depthA < near || depthB < near) {
        const ratio = (near - depthA) / (depthB - depthA)
        const cut = a.map((value, index) => value + (b[index] - value) * ratio)
        if (depthA < near) from = cut
        else to = cut
      }
      const start = project(from)
      const end = project(to)
      return { x1: start.x, y1: start.y, x2: end.x, y2: end.y }
    }
  },
  template: `
    <svg class="camera-preview" viewBox="0 0 320 180" preserveAspectRatio="xMidYMid slice" role="img" :aria-label="view.name + 'から撮れる絵の予想'">
      <rect width="320" height="180" class="sky" />
      <template v-if="scene">
        <line v-for="(line, index) in scene.floorLines" :key="'f' + index" v-bind="line" class="floor" />
        <line v-for="(part, index) in scene.parts" :key="'p' + index" :x1="part.from.x" :y1="part.from.y" :x2="part.to.x" :y2="part.to.y" :stroke-width="part.width" :class="'part ' + part.c" />
        <g v-if="scene.face" class="face">
          <ellipse v-for="(eye, index) in scene.face.eyes" :key="'e' + index" :cx="eye.x" :cy="eye.y" :rx="eye.scale * 0.012" :ry="eye.scale * 0.018" />
          <path :d="'M' + (scene.face.mouth.x - scene.face.mouth.scale * 0.018) + ' ' + scene.face.mouth.y + 'q' + scene.face.mouth.scale * 0.018 + ' ' + scene.face.mouth.scale * 0.014 + ' ' + scene.face.mouth.scale * 0.036 + ' 0'" :stroke-width="scene.face.mouth.scale * 0.006" />
        </g>
      </template>
      <text v-else x="160" y="94" text-anchor="middle">位置がまだ分かりません</text>
    </svg>
  `
}
