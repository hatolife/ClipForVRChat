import { api } from './appApi.js'

// This list only covers photos that predate the current watcher. A review
// has no default selection and submits one server-issued ID at a time.
export const PhotoReview = {
  name: 'PhotoReview',
  inject: ['app'],
  data() {
    return {
      page: 0, photos: [], selected: [], review: {}, step: '', message: '', error: '',
      loading: false, stopAfterCurrent: false, request: 0
    }
  },
  computed: {
    sending() { return this.step === 'sending' },
    destination() { return this.review.dedicated ? 'VRChatの写真専用の投稿先' : 'ふだんの投稿先' },
    action() {
      if (this.review.upload) return this.review.save ? '保存してDiscordに投稿' : 'Discordに投稿'
      return this.review.save ? '端末に保存' : 'QRコードを読む'
    }
  },
  beforeUnmount() { this.stopAfterCurrent = true; this.dismissed() },
  methods: {
    open() {
      if (this.$refs.dialog.open) return
      this.app.reviewingPhotos = true
      this.$refs.dialog.showModal()
      return this.load(0)
    },
    dismissed() {
      this.request++
      this.app.reviewingPhotos = false
      this.photos = []
      this.review = {}
      this.selected = []
    },
    async load(page) {
      if (this.sending) return
      const request = ++this.request
      this.loading = true
      this.step = 'select'
      this.review = {}
      this.photos = []
      this.selected = []
      this.error = this.message = ''
      try {
        const review = await api.ReviewVRChatPhotos(page)
        if (this.request !== request) return
        this.page = page
        this.review = review
        this.photos = review.photos || []
      } catch (e) {
        if (this.request === request) this.error = String(e)
      } finally {
        if (this.request === request) this.loading = false
      }
    },
    cancel() {
      if (this.sending) this.stopAfterCurrent = true
      else if (this.step === 'confirm') this.step = 'select'
      else this.$refs.dialog.close()
    },
    async submit(event) {
      if (event?.detail > 1 || this.sending || this.loading || !this.selected.length) return
      if (this.step === 'select') {
        this.step = 'confirm'
        return
      }
      if (this.step !== 'confirm') return
      const chosen = this.photos.filter(p => this.selected.includes(p.id)).reverse()
      this.step = 'sending'
      this.stopAfterCurrent = false
      let count = 0
      try {
        for (const photo of chosen) {
          if (this.stopAfterCurrent) break
          this.message = (count + 1) + ' / ' + chosen.length + ' 枚を処理しています'
          await api.ProcessReviewedPhoto(photo.id)
          count++
        }
      } catch (e) {
        this.error = String(e)
      } finally {
        this.message = count + ' / ' + chosen.length + ' 枚を処理しました。'
        this.step = 'done'
        this.selected = []
        this.photos = []
      }
    }
  },
  template: `
    <dialog class="photo-review" ref="dialog" aria-labelledby="photo-review-title" @cancel.prevent="cancel" @close="dismissed">
      <header>
        <h2 id="photo-review-title">{{ step === 'confirm' ? '選んだ写真を確認' : '未処理のVRChat写真' }}</h2>
        <button type="button" class="secondary" :disabled="sending && stopAfterCurrent" @click="cancel">{{ sending ? (stopAfterCurrent ? '停止中' : '次の写真から中止') : step === 'confirm' ? '選び直す' : '閉じる' }}</button>
      </header>
      <template v-if="step === 'select'">
        <p class="subtle">監視開始前の24時間に撮影され、履歴にない写真です。別の方法で投稿した写真も含まれる場合があります。</p>
        <p v-if="loading" role="status">写真を確認しています…</p>
        <p v-else-if="!photos.length && !error && !review.unreadable" role="status">未処理の写真はありません。</p>
        <p v-if="review.unreadable" class="subtle">{{ review.unreadable }}枚を読み込めませんでした。</p>
      </template>
      <p v-else-if="step === 'confirm'">{{ selected.length }}枚を「VRChatで撮った写真」の設定で処理します。<strong v-if="review.upload">Discordの「{{ destination }}」に投稿します。</strong><span v-else>Discordには投稿しません。</span></p>
      <p v-if="error" role="alert" class="warning">{{ error }}</p>
      <p v-if="message" role="status">{{ message }}</p>
      <div v-if="photos.length && !sending" class="review-grid">
        <template v-for="photo of photos" :key="photo.id">
          <label v-if="step === 'select' || selected.includes(photo.id)" :class="{ chosen: selected.includes(photo.id) }" :title="photo.name">
            <img :src="photo.thumbnail" alt="" />
            <span><input v-if="step === 'select'" type="checkbox" v-model="selected" :value="photo.id" :aria-label="photo.name" />{{ photo.takenAt.slice(5, 19).replace('T', ' ') }}</span>
          </label>
        </template>
      </div>
      <footer v-if="!loading && !sending">
        <template v-if="step === 'select'">
          <button v-if="photos.length" type="button" class="secondary" @click="selected = selected.length === photos.length ? [] : photos.map(p => p.id)">{{ selected.length === photos.length ? '選択解除' : 'このページを全選択' }}</button>
          <button v-if="page" type="button" class="secondary" :disabled="!!selected.length" @click="load(page - 1)">前のページ</button>
          <button v-if="review.more" type="button" class="secondary" :disabled="!!selected.length" @click="load(page + 1)">次のページ</button>
        </template>
        <button v-if="step === 'done' || error" type="button" class="secondary" @click="load(0)">もう一度確認</button>
        <button v-else-if="photos.length" type="button" :key="step" class="review-next" :disabled="!selected.length" @click="submit">{{ step === 'confirm' ? action : selected.length + '枚を確認' }}</button>
      </footer>
    </dialog>
  `
}
