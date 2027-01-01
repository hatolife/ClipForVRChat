const appMark = new URL('../../build/icons/appicon-64.png', import.meta.url).href

const modes = [
  { id: 'main', icon: 'photos', label: '写真', title: '処理した画像と撮った写真を見る' },
  { id: 'camera', icon: 'camera', label: 'カメラ', title: '構図を決めて自動で撮影する' },
  { id: 'multiCamera', icon: 'grid', label: 'マルチカメラ', title: '複数の構図や写真を1枚にまとめる' },
  { id: 'automation', icon: 'controls', label: '自動化', title: '定期撮影と画像の保存・投稿を設定する' }
]

const compactKey = 'clip.navigation.compact'

export const AppNavigation = {
  name: 'AppNavigation',
  inject: ['app'],
  data() {
    let compact = false
    try { compact = localStorage.getItem(compactKey) === '1' } catch { /* 保存できない環境では標準の幅を使う */ }
    return { compact, modes, appMark }
  },
  computed: {
    settingsOpen() { return ['settings', 'help', 'about', 'licenses'].includes(this.app.screen) },
    toggleLabel() { return this.compact ? 'サイドバーを広げる' : 'サイドバーを折りたたむ' },
    statusLabel() { return this.app.advice.label + '。' + this.app.advice.title + '。接続画面を開く' }
  },
  methods: {
    toggle() {
      this.compact = !this.compact
      try { localStorage.setItem(compactKey, this.compact ? '1' : '0') } catch { /* このウィンドウには反映する */ }
    }
  },
  template: `
    <header class="app-navigation" :class="{ compact }">
      <div class="app-brand">
        <h1><img :src="appMark" alt="" />{{ app.info.name }}</h1>
        <button class="plain-icon" type="button" :title="toggleLabel" :aria-label="toggleLabel" :aria-expanded="!compact" @click="toggle"><app-icon name="sidebar" /></button>
      </div>
      <nav class="modes" aria-label="画面">
        <button v-for="mode in modes" :key="mode.id" type="button" class="nav-item" :aria-label="mode.label"
          :aria-current="app.screen === mode.id ? 'page' : null" :title="mode.label + ' ・ ' + mode.title"
          :disabled="app.multiCameraBusy || (app.processing && mode.id === 'multiCamera')" @click="app.navigateTo(mode.id)">
          <app-icon :name="mode.icon" /><span>{{ mode.label }}</span>
        </button>
      </nav>
      <div class="nav-utilities">
        <button type="button" class="nav-item clipboard-button" @click="app.processClipboard" :disabled="app.processing || app.multiCameraBusy" aria-label="クリップボードから追加" title="クリップボードの画像を処理する">
          <app-icon name="clipboard" /><span>クリップボードから追加</span>
        </button>
        <button type="button" class="nav-item" title="小さな窓に切り替える" aria-label="小さな窓に切り替える" @click="app.setMini(true)" :disabled="app.isSettings || app.multiCameraBusy">
          <app-icon name="mini" /><span>ミニウィンドウ</span>
        </button>
      </div>
      <div class="nav-bottom">
        <section v-if="app.screen !== 'automation' && (app.screen !== 'camera' || !app.captureStatus?.enabled) && (app.captureStatus?.enabled || app.multiCaptureStatus?.enabled)" class="nav-progress" aria-label="定期撮影の状況">
          <div class="nav-timer">
            <div class="nav-caption"><app-icon name="timer" />{{ app.multiCaptureStatus?.enabled ? (app.captureStatus?.enabled ? 'カメラ＋マルチ' : 'マルチカメラ') : 'カメラ ・ ' + app.captureTarget }}</div>
            <capture-progress shared bar />
          </div>
        </section>
        <button v-if="app.multiCaptureStatus?.parkingHeld" type="button" class="nav-item park-release"
          aria-label="カメラの退避を解除" title="Dollyを停止してカメラを手元に戻します。定期撮影は続き、次の撮影後に再び退避します。"
          :disabled="app.releasingParking" @click="app.releaseCameraParking">
          <app-icon name="undo" /><span>カメラの退避を解除</span>
        </button>
        <button type="button" class="nav-item" :class="{ active: settingsOpen }" title="設定、使い方、情報" aria-label="設定、使い方、情報" :disabled="app.multiCameraBusy" @click="app.navigateTo('settings')">
          <app-icon name="settings" /><span>設定・使い方</span>
        </button>
        <button type="button" class="connection-state" :class="app.advice.level" :disabled="app.multiCameraBusy" :aria-current="app.screen === 'connection' ? 'page' : null" :title="statusLabel" :aria-label="statusLabel" @click="app.navigateTo('connection')">
          <app-icon name="link" /><span>接続</span><small><i class="dot" :class="app.advice.level"></i><span>{{ app.advice.label }}</span></small>
        </button>
      </div>
    </header>
  `
}
