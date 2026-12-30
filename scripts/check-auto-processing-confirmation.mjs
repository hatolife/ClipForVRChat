#!/usr/bin/env node
import { frontendSources } from './frontend-sources.mjs'

const source = frontendSources().map((entry) => entry.source).join('\n')

const problems = []

function requireSource(pattern, message) {
  if (!pattern.test(source)) problems.push(message)
}

requireSource(
  /if \(uploadEnabled\(config, 'photo'\) && autoPhoto\.enabled\) \{\s*const target = effectiveWebhookURL\(vm, autoPhoto\.webhookUrl, primary\)\s*items\.push\(/s,
  'autoPhoto confirmation must be created whenever Discord upload and auto photo are enabled'
)

requireSource(
  /if \(uploadEnabled\(config, 'screenshot'\) && screenshot\.enabled\) \{\s*const target = effectiveWebhookURL\(vm, screenshot\.webhookUrl, primary\)\s*items\.push\(/s,
  'screenshot confirmation must be created whenever Discord upload and screenshot auto processing are enabled'
)

requireSource(
  /watchDirectoryWarning\(vm, autoPhoto\.photoDirectory\)/,
  'autoPhoto confirmation must include watch directory risk warning'
)

requireSource(
  /watchDirectoryWarning\(vm, screenshot\.screenshotDirectory\)/,
  'screenshot confirmation must include watch directory risk warning'
)

requireSource(
  /directoryPath: 'autoPhoto\.photoDirectory'/,
  'settings UI must expose autoPhoto.photoDirectory'
)

requireSource(
  /directoryPath: 'screenshotAutoPost\.screenshotDirectory'/,
  'settings UI must expose screenshotAutoPost.screenshotDirectory'
)

requireSource(
  /v-if="item\.warning" class="warning"/,
  'confirmation dialog must render warning messages'
)

requireSource(
  /parts\[1\] === 'users' && parts\.length <= 3/,
  'watch directory warning must treat Windows user profile roots as broad folders'
)

if (problems.length > 0) {
  console.error(problems.join('\n'))
  process.exit(1)
}

console.log('Auto processing confirmation check OK')
