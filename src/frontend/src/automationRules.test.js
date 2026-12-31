import assert from 'node:assert/strict'
import test from 'node:test'

import { actionEnabled, missingWebhookSources, postingChanges, setAction } from './automationRules.js'

function makeConfig() {
  return {
    output: { saveLocal: true, uploadDiscord: false, copySingleUrlToClipboard: false, detectQrCodeUrls: false },
    automation: { manualResize: true, photo: { uploadDiscord: true }, screenshot: { uploadDiscord: true }, autoCapture: {} },
    discord: { webhookUrl: 'https://discord.com/api/webhooks/1/a' },
    autoPhoto: { enabled: false, photoDirectory: 'C:/VRChat', webhookUrl: '' },
    screenshotAutoPost: { enabled: true, screenshotDirectory: 'C:/Shots', webhookUrl: 'https://discord.com/api/webhooks/2/b' },
    autoCapture: { schedule: { enabled: false }, discord: { enabled: true, webhookUrl: '' } }
  }
}

function changed(edit, base = makeConfig()) {
  const after = structuredClone(base)
  edit(after)
  return postingChanges(base, after).map(({ id }) => id)
}

test('投稿が増える変更だけを確認する', () => {
  assert.deepEqual(changed((c) => { c.output.uploadDiscord = true }), ['manual'])
  assert.deepEqual(changed((c) => { c.autoPhoto.enabled = true }), ['photo'])
  assert.deepEqual(changed((c) => { c.autoCapture.schedule.enabled = true }), ['autoCapture'])
  assert.deepEqual(changed((c) => { c.screenshotAutoPost.enabled = false }), [])
  assert.deepEqual(changed((c) => { c.output.saveLocal = false }), [])
})

test('投稿中の送り先と見張る場所の変更も確認する', () => {
  assert.deepEqual(changed((c) => { c.screenshotAutoPost.webhookUrl = 'https://discord.com/api/webhooks/3/c' }), ['screenshot'])
  assert.deepEqual(changed((c) => { c.screenshotAutoPost.screenshotDirectory = 'C:/' }), ['screenshot'])
  assert.deepEqual(changed((c) => { c.discord.webhookUrl = 'https://discord.com/api/webhooks/4/d' }), [])
})

test('種類ごとの処理を別々に切り替え、自動撮影の保存は常に行う', () => {
  const config = makeConfig()
  setAction(config, 'photo', 'uploadDiscord', false)
  setAction(config, 'manual', 'copyUrl', true)
  setAction(config, 'autoCapture', 'saveLocal', false)
  assert.equal(actionEnabled(config, 'photo', 'uploadDiscord'), false)
  assert.equal(actionEnabled(config, 'screenshot', 'uploadDiscord'), true)
  assert.equal(config.output.copySingleUrlToClipboard, true)
  assert.equal(actionEnabled(config, 'autoCapture', 'saveLocal'), true)
})

test('投稿先がない種類を見つける', () => {
  const config = makeConfig()
  config.discord.webhookUrl = ''
  config.autoPhoto.enabled = true
  assert.deepEqual(missingWebhookSources(config).map(({ id }) => id), ['photo'])
})

test('定期撮影の投稿対象が切り替わるときは投稿先が同じでも確認する', () => {
  const config = makeConfig()
  config.autoCapture.schedule.enabled = true
  const apply = c => { c.scheduledCollage = { onlyComposite: true } }
  assert.deepEqual(changed(apply, config), ['autoCapture'])
  apply(config)
  assert.deepEqual(changed(c => { c.scheduledCollage.onlyComposite = false }, config), ['autoCapture'])
  assert.deepEqual(changed(c => { c.scheduledCollage = null }, config), ['autoCapture'])
  assert.deepEqual(changed(c => { c.scheduledCollage.width = 1920 }, config), [])
  config.autoCapture.schedule.enabled = false
  assert.deepEqual(changed(c => { c.scheduledCollage = null }, config), [])
})

test('マルチカメラの定期投稿は開始・入力変更・方式変更で確認し、間隔や停止だけなら確認しない', () => {
  const cfg = makeConfig()
  cfg.scheduledCollage = { onlyComposite: true, panels: [{ sender: 'A' }, { sender: 'B' }] }
  cfg.scheduledSpout = { mode: 'senders' }
  const active = structuredClone(cfg)
  active.autoCapture.schedule.enabled = true
  const items = postingChanges(cfg, active)
  assert.equal(items.length, 1)
  assert.match(items[0].detail, /Spout送信元の合成画像のみ/)
  assert.deepEqual(changed(c => { c.scheduledCollage.panels[0].sender = 'C' }, active), ['autoCapture'])
  assert.deepEqual(changed(c => { c.scheduledSpout.mode = 'dolly' }, active), ['autoCapture'])
  assert.deepEqual(changed(c => { c.autoCapture.schedule.captureIntervalSec = 10 }, active), [])
  assert.deepEqual(changed(c => { c.autoCapture.schedule.enabled = false }, active), [])
})
