import assert from 'node:assert/strict'
import test from 'node:test'
import { buildSensitiveSettingsConfirmationItems, changedPathsFromBaseline, settingLabelForPath } from './settingsChanges.js'

test('変わった項目だけを返し、配列は項目全体として扱う', () => {
  const before = JSON.stringify({ image: { maxWidth: 1 }, autoCapture: { views: [{ id: 'a' }], idle: { enabled: false } } })
  const after = { image: { maxWidth: 1 }, autoCapture: { views: [{ id: 'b' }], idle: { enabled: true } } }
  const paths = changedPathsFromBaseline(before, after)
  assert.deepEqual(paths, ['autoCapture.views', 'autoCapture.idle.enabled'])
  assert.equal(settingLabelForPath(paths[1]), '待機カメラ位置')
  assert.equal(changedPathsFromBaseline('{', after), null)
})

test('Webhookの変更は伏せた値で確認する', () => {
  const token = 'abcdefghijklmnop'
  const items = buildSensitiveSettingsConfirmationItems({}, { discord: { webhookUrl: `https://discord.com/api/webhooks/123/${token}` } })
  assert.equal(items.length, 1)
  assert.match(items[0].text, /未設定から123\/abcd\.\.\.mnopに変更/)
  assert.ok(!items[0].text.includes(token))
})
