import { PhotoReview } from './photoReview.js'
import { CaptureSchedule } from './captureSchedule.js'
import { collageSize } from './collageModel.js'
import { actionEnabled, actionLocked, automationActions, automationSources, setAction, setValueAt, sourceEnabled, valueAt, webhookFor } from './automationRules.js'
import { intervalLabel } from './connectionAdvice.js'

// AutomationPanel は画像の種類ごとの処理をまとめて編集する。設定画面の中では下書きとして扱う。
export const AutomationPanel = {
  name: 'AutomationPanel',
  inject: ['app'],
  components: { CaptureSchedule, PhotoReview },
  data() { return { actions: automationActions, sources: automationSources, shownWebhook: '' } },
  computed: {
    config() { return this.app.state.config },
    anySave() { return this.sources.some(({ id }) => !['autoCapture', 'multiCamera'].includes(id) && actionEnabled(this.config, id, 'saveLocal')) },
    webhooks() {
      return [
        { id: 'manual', label: 'ふだんの投稿', note: '' },
        { id: 'photo', label: 'VRChatの写真', note: '空ならふだんの投稿先' },
        { id: 'screenshot', label: 'スクリーンショット', note: '空ならふだんの投稿先' },
        { id: 'autoCapture', label: '定期撮影（共通）', note: '空ならふだんの投稿先' }
      ].map((row) => ({ ...row, path: this.sources.find(({ id }) => id === row.id).webhookPath }))
    }
  },
  methods: {
    actionEnabled,
    actionLocked,
    valueAt,
    isTimer(source) { return source.id === 'autoCapture' || source.id === 'multiCamera' },
    enabled(source) { return sourceEnabled(this.config, source.id) },
    detail(source) {
      if (source.id === 'manual') return 'ドロップ、クリップボード'
      if (this.isTimer(source)) {
        const multi = source.id === 'multiCamera'
        const target = multi ? this.app.multiCaptureTarget : this.app.captureTarget
        if (!this.app.isSettings) return target
        if (multi && !this.config.scheduledCollage) return '「自動化」で配置を設定'
        return intervalLabel(this.config.autoCapture.schedule.captureIntervalSec) + '、' + target
      }
      const folder = String(valueAt(this.config, source.directoryPath) || '').split(/[\\/]/).filter(Boolean).slice(-2).join('\\')
      return folder ? `${folder} を見張る` : '見張るフォルダが未設定です'
    },
    postingNote(source) {
      if (!actionEnabled(this.config, source.id, 'uploadDiscord')) return ''
      if (!webhookFor(this.config, source.id)) return '投稿先が未設定'
      return source.id !== 'manual' && valueAt(this.config, source.webhookPath) ? '専用の投稿先' : 'ふだんの投稿先'
    },
    toggleSource(source, event) {
      // clickをキャンセルすると、保存後の描画より後にブラウザがチェックを元に戻す。
      // 確認待ちや入力エラーの間も、反映済みの値だけをスイッチに表示する。
      event.currentTarget.checked = this.enabled(source)
      if (this.isTimer(source) && !this.app.isSettings) {
        return this.$refs.schedule.toggle(source.id === 'multiCamera' ? 'multi' : 'camera')
      }
      setValueAt(this.config, source.enabledPath, !this.enabled(source))
      this.commit()
    },
    toggleAction(source, action) {
      setAction(this.config, source.id, action.id, !actionEnabled(this.config, source.id, action.id))
      this.commit()
    },
    setValue(path, value) {
      setValueAt(this.config, path, value)
      // 上限を変更したときだけ、適用済みの合成にも反映する。編集途中の構図は適用しない。
      const layout = this.config.scheduledCollage
      if (layout && (path === 'image.maxWidth' || path === 'image.maxHeight')) {
        Object.assign(layout, collageSize(layout, this.config.image))
      }
      this.commit()
    },
    setNumber(path, value, min, max) {
      const number = Math.round(Number(value))
      this.setValue(path, Number.isFinite(number) ? Math.min(max, Math.max(min, number)) : min)
    },
    setPath(path, value) { this.setValue(path, String(value).trim().replace(/^"+|"+$/g, '')) },
    async choose(kind, path) {
      const selected = await this.app.pickDirectory(kind, valueAt(this.config, path))
      if (selected) this.setValue(path, selected)
    },
    folderWarning(source) {
      return this.enabled(source) ? this.app.autoProcessingWatchDirectoryWarning(valueAt(this.config, source.directoryPath)) : ''
    },
    commit() { this.app.commitConfig() }
  },
  template: `
    <div class="automation">
      <photo-review ref="review" />
      <header class="automation-head">
        <h2>届いた画像の扱い</h2>
        <p class="subtle">{{ app.isSettings ? '変更は「保存」を押すと反映されます。' : '左のスイッチで監視や定期撮影を切り替えます。表の変更は自動保存します。Discordへの投稿が増えるときは確認します。' }}</p>
      </header>
      <div class="matrix-scroll">
        <table class="matrix" :inert="app.multiCameraBusy" aria-label="画像の種類ごとの処理">
          <thead><tr><th scope="col">画像の種類</th><th v-for="action in actions" :key="action.id" scope="col">{{ action.label }}</th></tr></thead>
          <tbody>
            <tr v-for="source in sources" :key="source.id" :class="{ off: !enabled(source) }">
              <th scope="row">
                <div>
                  <label v-if="source.enabledPath" class="switch"><input type="checkbox" :checked="enabled(source)" :disabled="app.isSettings && source.id === 'multiCamera' && !config.scheduledCollage" :aria-label="isTimer(source) ? source.label : source.label + 'を自動で扱う'" @change="toggleSource(source, $event)" /><span></span></label>
                  <i v-else class="switch-space"></i>
                  <span>
                    <strong>{{ source.label }}</strong>
                    <small v-if="isTimer(source) && !app.isSettings" class="matrix-target">
                      {{ detail(source) }}
                      <button type="button" class="link-button" :disabled="app.processing" @click="$refs.schedule.editLayout(source.id === 'multiCamera')">{{ source.id === 'multiCamera' ? '配置を編集' : '構図を編集' }}</button>
                    </small>
                    <small v-else class="matrix-target">
                      {{ detail(source) }}
                      <button v-if="source.id === 'photo' && !app.isSettings && enabled(source)" type="button" class="link-button" @click="$refs.review.open()">未処理を確認</button>
                    </small>
                  </span>
                </div>
              </th>
              <td v-for="action in actions" :key="action.id">
                <button type="button" role="checkbox" class="tick" :class="{ on: actionEnabled(config, source.id, action.id) }" :aria-checked="actionEnabled(config, source.id, action.id)" :aria-label="source.label + '：' + action.label" :disabled="actionLocked(source.id, action.id)" :title="actionLocked(source.id, action.id) ? '似た写真の扱いは「設定」の「撮影処理」で変更できます' : ''" @click="toggleAction(source, action)"><app-icon name="check" /><span>{{ action.label }}</span></button>
                <small v-if="isTimer(source) && action.id === 'saveLocal' && config.autoCapture.similarity?.mode === 'all'">似た写真は省く</small>
                <small v-if="action.id === 'uploadDiscord' && postingNote(source)" :class="{ warning: postingNote(source) === '投稿先が未設定' }">{{ postingNote(source) }}</small>
              </td>
            </tr>
          </tbody>
        </table>
        <capture-schedule v-if="!app.isSettings" ref="schedule" />
      </div>
      <div class="automation-details" :inert="app.multiCameraBusy">
        <section>
          <h3><app-icon name="resize" />画像サイズと形式</h3>
          <div class="line"><span>大きさの上限</span><div class="size-pair"><input type="number" min="1" max="8192" aria-label="幅の上限" :value="config.image.maxWidth" @change="setNumber('image.maxWidth', $event.target.value, 1, 8192)" />×<input type="number" min="1" max="8192" aria-label="高さの上限" :value="config.image.maxHeight" @change="setNumber('image.maxHeight', $event.target.value, 1, 8192)" /></div></div>
          <p class="subtle">合成画像は縦横比を保って上限に合わせます。</p>
          <label class="line"><span>形式</span><select :value="config.image.outputFormat" @change="setValue('image.outputFormat', $event.target.value)"><option value="png">PNG（きれい）</option><option value="jpg">JPG（軽い）</option></select></label>
          <label v-if="config.image.outputFormat === 'jpg'" class="line"><span>JPGの画質</span><input type="number" min="1" max="100" :value="config.image.jpegQuality" @change="setNumber('image.jpegQuality', $event.target.value, 1, 100)" /></label>
          <label class="line"><span>名前の末尾</span><input :value="config.image.suffix" :disabled="!anySave" @change="setValue('image.suffix', $event.target.value)" /></label>
          <p class="subtle">例: {{ app.outputExample }}</p>
        </section>
        <section>
          <h3><app-icon name="folder" />フォルダ</h3>
          <div class="line"><span>保存先</span><div class="input-with-button"><input aria-label="保存先" :value="config.image.outputDirectory" placeholder="./output" @change="setPath('image.outputDirectory', $event.target.value)" /><button type="button" class="secondary" @click="choose('output', 'image.outputDirectory')">選ぶ</button></div></div>
          <div class="line"><span>定期撮影の保存先（共通）</span><div class="input-with-button"><input aria-label="自動撮影の保存先" :value="config.autoCapture.output.directory" @change="setPath('autoCapture.output.directory', $event.target.value)" /><button type="button" class="secondary" @click="choose('output', 'autoCapture.output.directory')">選ぶ</button></div></div>
          <template v-for="source in sources.slice(1, 3)" :key="source.id">
            <div class="line"><span>{{ source.id === 'photo' ? 'VRChatの写真を見張る場所' : 'スクリーンショットを見張る場所' }}</span><div class="input-with-button"><input :aria-label="source.label + 'を見張る場所'" :value="valueAt(config, source.directoryPath)" @change="setPath(source.directoryPath, $event.target.value)" /><button type="button" class="secondary" @click="choose(source.id, source.directoryPath)">選ぶ</button></div></div>
            <p v-if="folderWarning(source)" class="setting-note warning">{{ folderWarning(source) }}</p>
          </template>
        </section>
        <section>
          <h3><app-icon name="send" />Discordの投稿先</h3>
          <div v-for="row in webhooks" :key="row.id" class="line">
            <span>{{ row.label }}</span>
            <div class="input-with-button"><input :type="shownWebhook === row.id ? 'text' : 'password'" autocomplete="off" :aria-label="row.label + 'のWebhook URL'" :value="valueAt(config, row.path)" :placeholder="row.note || 'Webhook URLを貼り付け'" :class="{ 'attention-input': row.id === 'manual' && app.webhookMissingSources.length }" @change="setValue(row.path, $event.target.value.trim())" /><button type="button" class="secondary" @click="shownWebhook = shownWebhook === row.id ? '' : row.id">{{ shownWebhook === row.id ? '隠す' : '見る' }}</button></div>
          </div>
          <button type="button" class="link-button" @click="app.openURL(app.webhookGuideUrl)">Webhook URLの作り方（Discord公式）</button>
        </section>
      </div>
    </div>
  `
}
