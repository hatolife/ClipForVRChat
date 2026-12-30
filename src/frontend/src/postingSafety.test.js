import assert from 'node:assert/strict'
import test from 'node:test'
import { autoProcessingWatchDirectoryWarning, isTrustedDiscordImageURL, maskWebhook } from './postingSafety.js'

test('範囲が広すぎる監視フォルダーを警告する', () => {
  for (const path of ['', 'C:\\', 'C:\\Users\\name', 'C:\\Users\\name\\Pictures', '/']) assert.notEqual(autoProcessingWatchDirectoryWarning(path), '', path)
  assert.equal(autoProcessingWatchDirectoryWarning('C:\\Users\\name\\Pictures\\VRChat'), '')
})

test('Discordの画像だけを信頼する', () => {
  assert.equal(isTrustedDiscordImageURL('https://cdn.discordapp.com/attachments/1/2/a.png'), true)
  assert.equal(isTrustedDiscordImageURL('http://cdn.discordapp.com/attachments/1/2/a.png'), false)
  assert.equal(isTrustedDiscordImageURL('https://example.com/attachments/1/2/a.png'), false)
})

test('短いトークンはすべて伏せる', () => {
  assert.equal(maskWebhook('https://discord.com/api/webhooks/1/short'), '1/****')
  assert.equal(maskWebhook(''), '')
})
