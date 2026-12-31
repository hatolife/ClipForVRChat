import { filterPhotos, groupPhotos, pendingResults, photoKindLabel, photoKinds, photoRatio, photoWhen, sizeLabel, sortPhotos } from './photoLibrary.js'

const pageSize = 300

export const PhotoScreen = {
  name: 'PhotoScreen',
  inject: ['app'],
  data() {
    return { query: '', kind: '', pinnedOnly: false, selectedIds: [], anchorId: '', limit: pageSize, drag: null, photoKinds }
  },
  computed: {
    history() { return sortPhotos(this.app.state.history) },
    filtered() { return filterPhotos(this.history, { query: this.query, kind: this.kind, pinnedOnly: this.pinnedOnly }) },
    groups() { return groupPhotos(this.filtered.slice(0, this.limit)) },
    // 見出しでまとめた後の並びを、矢印キーとShift選択の順番に使う。
    ordered() { return this.groups.flatMap((group) => group.items) },
    pending() { return pendingResults(this.app.state.results, this.app.processing).slice(0, 12) },
    // 何も選んでいない間は最新の1枚を詳細に出す。
    active() {
      const selected = new Set(this.selectedIds)
      const items = this.history.filter((item) => selected.has(item.id))
      return items.length ? items : this.ordered.slice(0, 1)
    },
    activeIds() { return new Set(this.active.map((item) => item.id)) },
    single() { return this.active.length === 1 ? this.active[0] : null },
    filtering() { return Boolean(this.query.trim() || this.kind || this.pinnedOnly) },
    copyableURLs() { return this.active.filter((item) => item.url && !item.discordDeleted).map((item) => item.url) },
    dragStyle() {
      const { from, to } = this.drag
      return { left: `${Math.min(from.x, to.x)}px`, top: `${Math.min(from.y, to.y)}px`, width: `${Math.abs(from.x - to.x)}px`, height: `${Math.abs(from.y - to.y)}px` }
    }
  },
  mounted() { window.addEventListener('keydown', this.onKey) },
  unmounted() {
    window.removeEventListener('keydown', this.onKey)
    this.endDrag()
  },
  methods: {
    photoKindLabel,
    photoWhen,
    sizeLabel,
    tileStyle(item) {
      const ratio = photoRatio(item)
      return { flexGrow: ratio, flexBasis: `calc(var(--tile) * ${ratio.toFixed(3)})`, aspectRatio: ratio.toFixed(3) }
    },
    fileName(item) { return String(item.outputPath || item.sourcePath || item.name || '').split(/[\\/]/).pop() },
    discordLabel(item) {
      if (!this.app.hasHistoryDiscordRecord(item)) return '投稿していません'
      return item.discordDeleted ? '削除済み' : '投稿済み'
    },
    localLabel(item) {
      if (item.localDeleted) return '削除済み'
      if (!item.outputPath) return '保存していません'
      return item.localExists ? '' : 'ファイルが見つかりません'
    },
    select(event, item) {
      const ordered = this.ordered.map(({ id }) => id)
      if (event.shiftKey && this.anchorId) {
        const range = [ordered.indexOf(this.anchorId), ordered.indexOf(item.id)].sort((a, b) => a - b)
        if (range[0] >= 0) this.selectedIds = [...new Set([...this.selectedIds, ...ordered.slice(range[0], range[1] + 1)])]
        return
      }
      if (event.ctrlKey || event.metaKey) {
        this.selectedIds = this.selectedIds.includes(item.id) ? this.selectedIds.filter((id) => id !== item.id) : [...this.selectedIds, item.id]
      } else {
        this.selectedIds = [item.id]
      }
      this.anchorId = item.id
    },
    onKey(event) {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'f' && this.$refs.search && !this.app.dialogOpen) {
        event.preventDefault()
        this.$refs.search.focus()
        this.$refs.search.select()
        return
      }
      if (event.target.closest?.('input, select, textarea, [role="dialog"]') || this.app.dialogOpen) return
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'a') {
        event.preventDefault()
        this.selectedIds = this.filtered.map(({ id }) => id)
      } else if (event.key === 'Escape') {
        this.selectedIds = []
      } else if (event.key === 'Delete') {
        this.app.requestDelete(this.active)
      } else if (['ArrowLeft', 'ArrowRight'].includes(event.key) && this.active.length) {
        const index = this.ordered.findIndex(({ id }) => id === this.active[this.active.length - 1].id)
        const next = this.ordered[index + (event.key === 'ArrowRight' ? 1 : -1)]
        if (!next) return
        event.preventDefault()
        this.selectedIds = [next.id]
        this.anchorId = next.id
        void this.$nextTick(() => {
          const tile = this.$refs.feed?.querySelector('.photo-tile.selected')
          tile?.focus({ preventScroll: true })
          tile?.scrollIntoView({ block: 'nearest' })
        })
      }
    },
    dragPoint(event) {
      const rect = this.$refs.feed.getBoundingClientRect()
      return { x: event.clientX - rect.left, y: event.clientY - rect.top }
    },
    startDrag(event) {
      if (event.button !== 0 || event.target.closest('button, .photo-pending')) return
      const point = this.dragPoint(event)
      const additive = event.ctrlKey || event.metaKey
      this.drag = { from: point, to: point, base: additive ? [...this.selectedIds] : [], moved: false }
      window.addEventListener('mousemove', this.moveDrag)
      window.addEventListener('mouseup', this.endDrag)
    },
    moveDrag(event) {
      if (!this.drag) return
      this.drag.to = this.dragPoint(event)
      const { from, to, base } = this.drag
      if (!this.drag.moved && Math.hypot(from.x - to.x, from.y - to.y) < 5) return
      this.drag.moved = true
      event.preventDefault()
      const origin = this.$refs.feed.getBoundingClientRect()
      const area = { left: Math.min(from.x, to.x), right: Math.max(from.x, to.x), top: Math.min(from.y, to.y), bottom: Math.max(from.y, to.y) }
      const hits = [...this.$refs.feed.querySelectorAll('.photo-tile[data-id]')].filter((tile) => {
        const rect = tile.getBoundingClientRect()
        return rect.left - origin.left <= area.right && rect.right - origin.left >= area.left && rect.top - origin.top <= area.bottom && rect.bottom - origin.top >= area.top
      })
      this.selectedIds = [...new Set([...base, ...hits.map((tile) => tile.dataset.id)])]
    },
    endDrag() {
      window.removeEventListener('mousemove', this.moveDrag)
      window.removeEventListener('mouseup', this.endDrag)
      if (this.drag && !this.drag.moved && !this.drag.base.length) this.selectedIds = []
      this.drag = null
    },
    clearFilter() {
      this.query = ''
      this.kind = ''
      this.pinnedOnly = false
    }
  },
  template: `
    <section class="photos" :class="{ 'no-photos': !history.length && !pending.length, 'has-detail': active.length > 0 }">
      <div v-if="!history.length && !pending.length" class="photo-welcome">
        <span class="welcome-icon"><app-icon name="drop" /></span>
        <h2>画像をここへドロップ</h2>
        <p>縮小、保存、Discordへの投稿をまとめて行い、結果をここに並べます。</p>
        <div class="button-row">
          <button class="with-icon" type="button" @click="app.processClipboard" :disabled="app.processing"><app-icon name="clipboard" />クリップボードから追加</button>
          <button type="button" class="with-icon secondary" :disabled="app.processing" @click="app.showMultiCamera('画像')"><app-icon name="grid" />マルチカメラで合成</button>
          <button type="button" class="with-icon secondary" @click="app.navigateTo('automation')"><app-icon name="controls" />VRChatの写真を自動で取り込む</button>
        </div>
      </div>
      <template v-else>
        <header class="photo-tools">
          <div class="page-heading">
            <h2>写真</h2>
            <span class="count-label">{{ filtering ? filtered.length + ' / ' : '' }}{{ history.length }}枚</span>
          </div>
          <label class="search-field">
            <app-icon name="search" />
            <input ref="search" type="search" v-model="query" aria-label="写真を探す" aria-keyshortcuts="Control+f" placeholder="ワールド、一緒にいた人、日付で探す" />
            <kbd v-if="!query">Ctrl F</kbd>
          </label>
          <select v-model="kind" aria-label="画像の種類"><option v-for="option in photoKinds" :key="option.id" :value="option.id">{{ option.label }}</option></select>
          <button type="button" class="secondary with-icon toggle" :class="{ on: pinnedOnly }" :aria-pressed="pinnedOnly" @click="pinnedOnly = !pinnedOnly"><app-icon name="pin" />ピン留めのみ</button>
        </header>
        <div class="photo-scroll">
          <div ref="feed" class="photo-feed" @mousedown="startDrag">
            <section v-if="pending.length" class="photo-group photo-pending">
              <header>
                <h3>{{ app.processing ? '処理しています' : '処理できなかった画像' }}</h3>
                <span v-if="app.processing" class="subtle">{{ app.processedCount }} / {{ app.totalProcessingCount }}</span>
                <button v-else type="button" class="link-button" @click="app.clearResults">消す</button>
              </header>
              <div class="photo-row">
                <div v-for="item in pending" :key="item.key" class="photo-tile static" :class="{ failed: item.error }" :style="{ width: 'calc(var(--tile) * 1.6)', aspectRatio: 1.6 }">
                  <img v-if="item.thumbnail" :src="item.thumbnail" alt="" />
                  <span v-if="item.processing || (!item.error && !item.thumbnail)" class="progress-ring" :style="{ '--progress': (item.progress || 35) + '%' }"></span>
                  <p v-if="item.error" :title="item.error"><strong>{{ item.name }}</strong>{{ item.error }}</p>
                </div>
              </div>
            </section>
            <section v-for="group in groups" :key="group.key" class="photo-group">
              <header><h3>{{ group.title }}</h3><span class="subtle">{{ group.detail }}</span></header>
              <div class="photo-row">
                <button v-for="item in group.items" :key="item.id" type="button" class="photo-tile" :data-id="item.id" :class="{ selected: activeIds.has(item.id), gone: item.discordDeleted || item.localDeleted }" :style="tileStyle(item)" :aria-pressed="activeIds.has(item.id)" :aria-label="(item.name || '画像') + '、' + photoWhen(item)" @click="select($event, item)">
                  <img v-if="app.photoSource(item)" :src="app.photoSource(item)" alt="" loading="lazy" decoding="async" draggable="false" @error="app.photoFailed(item)" />
                  <span v-if="item.pinned || item.qrUrls?.length || item.discordDeleted || item.localDeleted" class="photo-tags">
                    <span v-if="item.pinned">ピン留め</span>
                    <span v-if="item.qrUrls?.length">QR</span>
                    <span v-if="item.discordDeleted">Discord削除済み</span>
                    <span v-if="item.localDeleted">ファイル削除済み</span>
                  </span>
                </button>
                <i class="photo-fill"></i>
              </div>
            </section>
            <div v-if="!groups.length && history.length" class="photo-none">
              <p>当てはまる写真がありません。</p>
              <button type="button" class="secondary" @click="clearFilter">絞り込みを解除</button>
            </div>
            <button v-if="filtered.length > limit" type="button" class="secondary photo-more" @click="limit += 300">さらに表示（残り{{ filtered.length - limit }}枚）</button>
            <div v-if="drag && drag.moved" class="selection-rect" :style="dragStyle"></div>
          </div>
        </div>
        <aside v-if="active.length" class="inspector" aria-label="選んだ写真">
          <template v-if="single">
            <div class="inspector-image"><img v-if="app.photoSource(single, 1280)" :key="single.id" :src="app.photoSource(single, 1280)" :alt="single.name || '画像'" @error="app.photoFailed(single)" /></div>
            <div class="inspector-caption">
              <h3>{{ single.worldName || single.name || '画像' }}</h3>
              <small>{{ photoWhen(single) }}</small>
              <small v-if="photoKindLabel(single)">{{ photoKindLabel(single) }}</small>
            </div>
            <template v-if="single.url && !single.discordDeleted">
              <div class="url-box" :title="single.url">{{ single.url }}</div>
              <button class="with-icon" type="button" @click="app.copy(single.url)"><app-icon name="copy" />URLをコピー</button>
            </template>
            <dl class="facts">
              <dt>Discord</dt><dd><span :class="{ 'status-label ok': app.hasHistoryDiscordRecord(single) && !single.discordDeleted }">{{ discordLabel(single) }}</span></dd>
              <dt>保存先</dt><dd :class="{ missing: single.outputPath && !single.localDeleted && !single.localExists }" :title="single.outputPath">{{ localLabel(single) || fileName(single) }}</dd>
              <template v-if="sizeLabel(single)"><dt>サイズ</dt><dd>{{ sizeLabel(single) }}</dd></template>
              <template v-if="single.users?.length"><dt>一緒に</dt><dd class="people"><button v-for="user in single.users" :key="user" type="button" :title="user + 'と一緒の写真を探す'" @click="query = user">{{ user }}</button></dd></template>
              <template v-if="single.qrUrls?.length"><dt>QR</dt><dd><button v-for="url in single.qrUrls" :key="url" type="button" class="link-button" title="QRコードのURLをコピー" @click="app.copy(url)">{{ url }}</button></dd></template>
            </dl>
            <div class="inspector-actions">
              <button type="button" class="with-icon secondary" @click="app.revealPhoto(single)" :disabled="Boolean(single.localDeleted) || !(single.outputPath || single.sourcePath)"><app-icon name="folder" />保存先を開く</button>
              <button type="button" class="with-icon secondary toggle" :class="{ on: single.pinned }" :aria-pressed="Boolean(single.pinned)" title="ピン留めした写真は削除の対象になりません" @click="app.toggleHistoryPinned(single)"><app-icon name="pin" />ピン留め</button>
              <button type="button" class="with-icon secondary danger-button" @click="app.requestDelete([single])" :disabled="single.pinned" :title="single.pinned ? 'ピン留めを外すと削除できます' : '消す場所を選ぶ'"><app-icon name="trash" />削除</button>
            </div>
          </template>
          <template v-else>
            <div class="inspector-stack"><img v-for="item in active.slice(0, 6)" :key="item.id" :src="app.photoSource(item)" alt="" @error="app.photoFailed(item)" /></div>
            <h3 class="inspector-caption">{{ active.length }}枚を選択中</h3>
            <button class="with-icon" type="button" @click="app.copy(copyableURLs.join('\\n'))" :disabled="!copyableURLs.length"><app-icon name="copy" />URLをまとめてコピー（{{ copyableURLs.length }}件）</button>
            <div class="inspector-actions">
              <button type="button" class="secondary" @click="selectedIds = []">選択を解除</button>
              <button type="button" class="with-icon secondary danger-button" @click="app.requestDelete(active)"><app-icon name="trash" />削除</button>
            </div>
          </template>
          <button type="button" class="secondary with-icon" @click="app.showMultiCamera('画像', active)" :disabled="app.processing || active.length > 7">
            <app-icon name="grid" />{{ active.length > 7 ? '合成は7枚まで' : active.length + '枚をマルチカメラで合成' }}
          </button>
        </aside>
      </template>
    </section>
  `
}
