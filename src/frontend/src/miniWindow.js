import { photoWhen, sortPhotos } from './photoLibrary.js'

export const MiniWindow = {
  name: 'MiniWindow',
  inject: ['app'],
  data() { return { selectedId: '' } },
  computed: {
    photos() { return sortPhotos(this.app.state.history).slice(0, 24) },
    photo() { return this.photos.find(({ id }) => id === this.selectedId) || this.photos[0] || null },
    recent() { return this.photos.filter((item) => item !== this.photo).slice(0, 4) },
    scheduled() { return Boolean(this.app.autoCaptureSettings.schedule?.enabled) }
  },
  watch: {
    // 新しい写真が届いたら、選んでいた写真より最新の1枚を優先して見せる。
    'photos.0.id'() { this.selectedId = '' }
  },
  methods: { photoWhen },
  template: `
    <section class="mini-window">
      <header><i class="dot" :class="app.advice.level" :title="app.advice.title"></i><strong>{{ photo?.worldName || app.advice.label }}</strong><button type="button" class="plain-icon" title="通常の大きさに戻す" aria-label="通常の大きさに戻す" @click="app.setMini(false)"><app-icon name="expand" /></button></header>
      <div class="mini-image">
        <img v-if="photo && app.photoSource(photo)" :src="app.photoSource(photo)" :alt="photo.name || '最新の写真'" @error="app.photoFailed(photo)" />
        <p v-else>{{ photo ? '画像を表示できません' : 'まだ写真がありません。画像をここへドロップできます。' }}</p>
        <span v-if="app.processing" class="mini-busy">処理しています {{ app.processedCount }} / {{ app.totalProcessingCount }}</span>
      </div>
      <p v-if="app.error" class="error mini-error">{{ app.error }}</p>
      <div class="mini-actions">
        <button type="button" @click="app.copy(photo.url)" :disabled="!photo?.url || photo.discordDeleted" :title="photo && !photo.url ? 'Discordに投稿した写真だけURLがあります' : ''">URLをコピー</button>
        <button type="button" class="secondary" @click="app.revealPhoto(photo)" :disabled="!photo || photo.localDeleted">開く</button>
        <button type="button" class="secondary" @click="app.requestDelete([photo])" :disabled="!photo || photo.pinned">消す</button>
      </div>
      <div class="mini-recent"><button v-for="item in recent" :key="item.id" type="button" :aria-label="photoWhen(item) + 'の写真を選ぶ'" @click="selectedId = item.id"><img v-if="app.photoSource(item)" :src="app.photoSource(item, 320)" alt="" @error="app.photoFailed(item)" /></button></div>
      <footer><capture-progress /><button type="button" class="secondary" @click="app.toggleAutoCapture">{{ scheduled ? '止める' : '始める' }}</button></footer>
    </section>
  `
}
