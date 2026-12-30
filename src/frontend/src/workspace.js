import { api } from './appApi.js'
import { openCollage } from './collageEditor.js'
import { collagePhotoPaths, scheduleViews } from './collageModel.js'
import { missingWebhookSources, postingChanges } from './automationRules.js'
import { connectionAdvice } from './connectionAdvice.js'

const connectionPollMs = 3000

// workspace は写真、カメラ、自動化、接続の各画面が共有する状態と操作を持つ。
export const workspace = {
  data() {
    return {
      collageOpen: false,
      savedConfigJSON: '',
      configDirty: false,
      configTimer: null,
      configQueue: Promise.resolve(true),
      postingConfirmation: null,
      captureStatus: null,
      connection: null,
      connectionTimer: null,
      deleteRequest: null,
      brokenPhotos: {},
      mini: false,
      includeAutomationSettings: false
    }
  },
  computed: {
    scheduledViews() {
      return scheduleViews(this.state.config?.scheduledCollage)
    },
    screen() {
      return this.isSettings ? 'settings' : this.view
    },
    advice() {
      const capture = this.state.config?.autoCapture || {}
      return connectionAdvice(this.connection, {
        fallback: Boolean(capture.capture?.preplacedLocalAnchor),
        manualBasis: capture.playerLocal?.basisSource === 'manual'
      })
    },
    webhookMissingSources() {
      return this.state.config ? missingWebhookSources(this.state.config) : []
    },
    deletableTargets() {
      const items = this.deleteRequest?.items || []
      return {
        discord: items.filter((item) => this.canDeleteHistoryDiscord(item)),
        local: items.filter((item) => this.canDeleteHistoryLocal(item)),
        entry: items.filter((item) => !item.pinned),
        pinned: items.filter((item) => item.pinned)
      }
    },
    deleteReady() {
      const request = this.deleteRequest
      return Boolean(request && !request.busy && ['discord', 'local', 'entry'].some((key) => request[key] && this.deletableTargets[key].length))
    }
  },
  watch: {
    state(next) {
      if (!this.configDirty) this.rememberAppliedConfig(next?.config)
    }
  },
  unmounted() {
    window.clearInterval(this.connectionTimer)
    window.clearTimeout(this.configTimer)
  },
  methods: {
    async startWorkspace() {
      this.rememberAppliedConfig()
      window.runtime?.EventsOn?.('auto-capture:status', (status) => {
        this.captureStatus = status
      })
      this.connectionTimer = window.setInterval(() => { void this.refreshConnection() }, connectionPollMs)
      await Promise.all([this.refreshConnection(), this.refreshCaptureStatus()])
    },
    showToast(message, duration = 2200) {
      this.toast = message
      window.clearTimeout(this.toastTimer)
      this.toastTimer = window.setTimeout(() => { this.toast = '' }, duration)
    },
    async refreshConnection() {
      if (!api?.GetConnectionStatus) return
      try {
        this.connection = await api.GetConnectionStatus()
      } catch {
        this.connection = null
      }
    },
    async refreshCaptureStatus() {
      if (!api?.GetAutoCaptureStatus) return
      try {
        this.captureStatus = await api.GetAutoCaptureStatus()
      } catch {
        this.captureStatus = null
      }
    },
    rememberAppliedConfig(config = this.state.config) {
      this.savedConfigJSON = config ? JSON.stringify(config) : ''
    },
    // commitConfig は画面での変更をまとめて保存する。設定画面では下書きのままにする。
    commitConfig() {
      if (this.isSettings) return
      this.configDirty = true
      window.clearTimeout(this.configTimer)
      this.configTimer = window.setTimeout(() => { void this.flushConfig() }, 250)
    },
    flushConfig() {
      window.clearTimeout(this.configTimer)
      this.configQueue = this.configQueue.then(() => this.applyConfigChanges())
      return this.configQueue
    },
    async applyConfigChanges() {
      if (!this.configDirty) return true
      this.configDirty = false
      if (this.isSettings || !this.savedConfigJSON) return true
      const before = JSON.parse(this.savedConfigJSON)
      const changes = postingChanges(before, this.state.config)
      if (changes.length && !(await this.confirmPosting(changes))) {
        this.state.config = before
        return false
      }
      const sent = JSON.stringify(this.state.config)
      try {
        const saved = await api.ApplyConfig(JSON.parse(sent))
        this.savedConfigJSON = JSON.stringify(saved)
        // 保存中に別の変更があった場合は、その変更を残して続けて保存する。
        if (!this.configDirty) this.state.config = saved
        this.error = ''
        return true
      } catch (err) {
        this.error = `変更を保存できませんでした。${String(err)}`
        this.configDirty = false
        this.state.config = before
        return false
      }
    },
    confirmPosting(changes) {
      const items = changes.map((change) => ({
        ...change,
        targetLabel: change.target ? this.maskWebhook(change.target) : '未設定',
        warning: change.directory ? this.autoProcessingWatchDirectoryWarning(change.directory) : ''
      }))
      this.logUserAction('settings_confirmation_required', `posting ${items.map((item) => item.id).join(',')}`)
      return new Promise((resolve) => { this.postingConfirmation = { items, resolve } })
    },
    answerPosting(accepted) {
      const confirmation = this.postingConfirmation
      this.postingConfirmation = null
      this.logUserAction('button_click', `posting_confirmation accepted=${accepted}`)
      confirmation?.resolve(accepted)
    },
    async showCollage(mode, items = []) {
      if (this.collageOpen || this.processing || !this.state.config) return
      const paths = collagePhotoPaths(items)
      if (paths.length !== items.length || paths.length > 7) {
        this.showToast('端末にある写真を7枚まで選んでください。')
        return
      }
      this.collageOpen = true
      try {
        if (!(await this.flushConfig())) return
        const next = await openCollage(api, this, mode, paths)
        // 投稿確認はネイティブのダイアログが閉じてから表示する。
        if (next !== undefined) {
          this.state.config.scheduledCollage = next
          this.commitConfig()
          if (await this.flushConfig()) {
            await this.refreshCaptureStatus()
            this.showToast(next ? '定期撮影にコラージュを適用しました。' : '定期撮影のコラージュを解除しました。')
          }
        }
      } catch (err) {
        this.error = String(err)
      } finally {
        this.collageOpen = false
      }
    },
    async saveCollageView(view) {
      const target = this.autoCaptureViews.find(v => v.id === view.id)
      if (!target) throw new Error('構図が見つかりません。')
      Object.assign(target, view)
      this.commitConfig()
      if (!(await this.flushConfig())) throw new Error(this.error || '構図を保存できませんでした。')
    },
    async toggleAutoCapture() {
      const enabled = !this.autoCaptureSettings.schedule.enabled
      if (enabled && !this.enabledAutoCaptureViewCount && !this.effectiveAutoCapturePreplacedLocalAnchor) {
        this.error = '撮影する構図がありません。カメラ画面で構図を1つ以上オンにしてください。'
        return
      }
      this.logUserAction('button_click', `auto_capture_schedule enabled=${enabled}`)
      this.autoCaptureSettings.schedule.enabled = enabled
      this.commitConfig()
      await this.flushConfig()
      await this.refreshCaptureStatus()
    },
    photoSource(item, width = 640) {
      if (!item) return ''
      const id = item.historyId || item.id
      const hasFile = item.localDeleted ? Boolean(item.sourcePath && item.sourcePath !== item.outputPath) : Boolean(item.outputPath || item.sourcePath)
      if (id && hasFile && !this.brokenPhotos[id]) return `/clip-photo/${encodeURIComponent(id)}?w=${width}`
      if (item.thumbnail) return item.thumbnail
      return this.isTrustedDiscordImageURL(item.url) && !item.discordDeleted ? item.url : ''
    },
    photoFailed(item) {
      const id = item?.historyId || item?.id
      if (id) this.brokenPhotos[id] = true
    },
    async revealPhoto(item) {
      if (!item?.id) return
      this.error = ''
      this.logUserAction('button_click', `photo_reveal id=${item.id}`)
      try {
        await api.RevealHistoryFile(item.id)
      } catch (err) {
        this.error = String(err)
      }
    },
    requestDelete(items) {
      if (!items?.length) return
      this.deleteRequest = { items: [...items], discord: false, local: false, entry: false, busy: false, error: '' }
      const targets = this.deletableTargets
      this.deleteRequest.entry = targets.entry.length > 0
    },
    async confirmDelete() {
      const request = this.deleteRequest
      if (!this.deleteReady) return
      const targets = this.deletableTargets
      const ids = Object.fromEntries(Object.entries(targets).map(([key, items]) => [key, items.map((item) => item.id)]))
      request.busy = true
      request.error = ''
      this.logUserAction('button_click', `photo_delete discord=${request.discord ? ids.discord.length : 0} local=${request.local ? ids.local.length : 0} entry=${request.entry ? ids.entry.length : 0}`)
      try {
        // Discordへの削除依頼には履歴が要るため、一覧からは最後に消す。
        if (request.discord && ids.discord.length) this.state.history = await api.DeleteDiscordHistoryEntries(ids.discord)
        if (request.local && ids.local.length) this.state.history = await api.DeleteLocalHistoryFiles(ids.local)
        if (request.entry && ids.entry.length) this.state.history = await api.DeleteHistoryEntries(ids.entry)
        this.deleteRequest = null
        this.showToast('削除しました')
      } catch (err) {
        request.busy = false
        request.error = String(err)
        try { this.state.history = await api.GetHistory() } catch { /* 元のエラーを優先して表示する。 */ }
      }
    },
    async setMini(enabled) {
      this.logUserAction('button_click', `mini_window enabled=${enabled}`)
      if (enabled) await this.flushConfig()
      try {
        await api.SetMiniWindow(enabled)
        this.mini = enabled
      } catch (err) {
        this.error = String(err)
      }
    },
    async openSettingsTab(tab, detail = '') {
      await this.openSettings()
      if (!this.isSettings) return
      this.selectSettingsTab(tab)
      if (detail) this.openAutoCaptureDetail(detail)
    }
  }
}
