#!/usr/bin/env node
import path from 'node:path'
import { createRequire } from 'node:module'
import { frontendSources, vueTemplates } from './frontend-sources.mjs'

const root = process.cwd()
const frontendPackagePath = path.join(root, 'src', 'frontend', 'package.json')

let compile
try {
  const frontendRequire = createRequire(frontendPackagePath)
  ;({ compile } = frontendRequire('@vue/compiler-dom'))
} catch (error) {
  console.error('Failed to load @vue/compiler-dom from src/frontend dependencies.')
  console.error('Run npm ci in src/frontend before this check.')
  console.error(String(error))
  process.exit(1)
}

let count = 0
let failed = false

for (const { file, source } of frontendSources()) {
  for (const template of vueTemplates(source)) {
    count += 1
    if (!template.closed) {
      console.error(`${file}:${template.startLine}: Vue runtime template literal was not closed`)
      failed = true
      continue
    }
    const errors = []
    try {
      compile(template.lines.join('\n'), { onError(error) { errors.push(error) } })
    } catch (error) {
      errors.push(error)
    }
    for (const error of errors) {
      failed = true
      const offset = error.loc?.start?.line ?? 0
      const column = error.loc?.start?.column ?? 1
      console.error(`${file}:${template.startLine + offset}:${column}: Vue runtime template error ${error.code ?? 'unknown'}: ${error.message}`)
      for (let i = Math.max(1, offset - 2); i <= Math.min(template.lines.length, offset + 2); i += 1) {
        console.error(`${String(template.startLine + i).padStart(5)} ${template.lines[i - 1]}`)
      }
    }
  }
}

if (count === 0) {
  console.error('Vue runtime template literal was not found')
  failed = true
}
if (failed) process.exit(1)

console.log(`Vue runtime template check OK: ${count} templates`)
