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

test('Photo原本の移動を許可するか、対象を広げるときだけ条件も表示する', () => {
  const config = (recyclePhotoOriginals, thresholdPercent) => ({
    autoCapture: { capture: { mode: 'photo' }, similarity: { mode: 'all', thresholdPercent, recyclePhotoOriginals } }
  })
  const off = config(false, 2), exact = config(true, 0), similar = config(true, 2)
  assert.deepEqual(buildSensitiveSettingsConfirmationItems({}, off), [])
  const [enabled] = buildSensitiveSettingsConfirmationItems(off, exact)
  assert.equal(enabled.tab, 'autoCapture')
  assert.match(enabled.text, /完全に一致.*ごみ箱/)
  assert.match(buildSensitiveSettingsConfirmationItems(exact, similar)[0].text, /2%未満.*ごみ箱/)
  assert.deepEqual(buildSensitiveSettingsConfirmationItems(similar, off), [])
  assert.deepEqual(buildSensitiveSettingsConfirmationItems(similar, exact), [])
  assert.match(settingLabelForPath(enabled.key), /原本/)
})

test('原本移動の設定がオンでも、Photo方式で保存を省く設定に切り替えたときにだけ移動を確認する', () => {
  const config = (capture, mode, thresholdPercent = 2) => ({
    autoCapture: { capture: { mode: capture }, similarity: { mode, thresholdPercent, recyclePhotoOriginals: true } }
  })
  const photo = config('photo', 'all')
  for (const [capture, mode] of [['stream', 'all'], ['photo', 'discord'], ['photo', 'off']]) {
    const inactive = config(capture, mode)
    assert.deepEqual(buildSensitiveSettingsConfirmationItems(photo, inactive), [])
    assert.deepEqual(buildSensitiveSettingsConfirmationItems(inactive, config(capture, mode, 3)), [])
    assert.match(buildSensitiveSettingsConfirmationItems(inactive, photo)[0].text, /2%未満.*ごみ箱/)
  }
})

test('定期撮影の画像投稿が増える場合に知らせる', () => {
  const config = (mode, thresholdPercent) => ({
    autoCapture: { schedule: { enabled: true }, discord: { enabled: true, includeImages: true }, similarity: { mode, thresholdPercent } }
  })
  const before = config('all', 2)
  for (const after of [config('off', 2), config('discord', 0)]) {
    assert.match(buildSensitiveSettingsConfirmationItems(before, after)[0].text, /投稿する写真が増える/)
  }
  assert.deepEqual(buildSensitiveSettingsConfirmationItems(before, config('discord', 2)), [])
})
