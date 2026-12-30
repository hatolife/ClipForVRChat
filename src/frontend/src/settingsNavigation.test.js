import assert from 'node:assert/strict'
import test from 'node:test'

import { autoCaptureSettingsCategory, settingsNavigation } from './settingsNavigation.js'

test('設定ナビゲーションは主要カテゴリと詳細カテゴリを縦に整理する', () => {
  assert.deepEqual(settingsNavigation.map(({ id, label, group }) => ({ id, label, group })), [
    { id: 'automation', label: '画像の扱い', group: 'primary' },
    { id: 'autoCapture', label: '撮影処理', group: 'primary' },
    { id: 'osc', label: 'OSC', group: 'advanced' },
    { id: 'other', label: 'その他', group: 'advanced' }
  ])
})

test('自動撮影の未保存変更を撮影処理とOSCへ割り当てる', () => {
  assert.equal(autoCaptureSettingsCategory('autoCapture.schedule.enabled'), 'autoCapture')
  assert.equal(autoCaptureSettingsCategory('autoCapture.stream.startDelayMs'), 'autoCapture')
  assert.equal(autoCaptureSettingsCategory('autoCapture.osc.vrcHost'), 'osc')
  assert.equal(autoCaptureSettingsCategory('autoCapture.playerLocal.basisSource'), 'osc')
  assert.equal(autoCaptureSettingsCategory('discord.webhookUrl'), '')
})
