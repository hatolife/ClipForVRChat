import { hasPlayerBasis } from './oscText.js'
import { aimAtHead, localToWorld, round, worldToLocal } from './cameraGeometry.js'

// 構図の編集とプレビューでは、同じ基準位置と座標変換を使う。
export const cameraBasis = {
  basis() {
    const beacon = this.app.connection?.beacon
    if (this.app.autoCaptureSettings.playerLocal.basisSource === 'manual') return this.app.autoCaptureSettings.playerLocal.calibrated ? this.app.autoCaptureSettings.playerLocal.basisPose : null
    return hasPlayerBasis(beacon) ? beacon.pose : null
  }
}

export const cameraPose = {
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
}

export const CameraFields = {
  name: 'CameraFields',
  props: { view: { type: Object, required: true }, basis: Object, disabled: Boolean },
  emits: ['change'],
  methods: {
    ...cameraPose,
    toggleLookAtMe(view) {
      view.lookAtMe = !view.lookAtMe
      const pose = this.localPose(view)
      if (pose) this.setLocalPose(view, this.aimed(pose))
      this.commit()
    },
    commit() { this.$emit('change') },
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
  },
  template: `
    <fieldset :disabled="disabled">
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
  `
}
