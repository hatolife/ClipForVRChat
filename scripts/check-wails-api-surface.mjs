#!/usr/bin/env node
import fs from 'node:fs'
import path from 'node:path'
import { frontendSources } from './frontend-sources.mjs'

const appDirectory = path.join(process.cwd(), 'src')
const app = fs.readdirSync(appDirectory)
  .filter((name) => name.endsWith('.go') && !name.endsWith('_test.go'))
  .map((name) => fs.readFileSync(path.join(appDirectory, name), 'utf8'))
  .join('\n')

const calls = new Set()
for (const { source } of frontendSources()) {
  for (const match of source.matchAll(/\bapi\??\.([A-Z][A-Za-z0-9_]*)/g)) {
    calls.add(match[1])
  }
}

const methods = new Set()
for (const match of app.matchAll(/func\s*\(\s*a\s+\*App\s*\)\s+([A-Z][A-Za-z0-9_]*)\s*\(/g)) {
  methods.add(match[1])
}

const missing = [...calls].filter((name) => !methods.has(name)).sort()
if (missing.length > 0) {
  console.error(`frontend calls missing App methods: ${missing.join(', ')}`)
  process.exit(1)
}

console.log(`Wails API surface OK: ${calls.size} frontend calls matched App methods.`)
