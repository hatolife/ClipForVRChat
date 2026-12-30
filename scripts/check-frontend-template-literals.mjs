#!/usr/bin/env node
import { frontendSources, vueTemplates } from './frontend-sources.mjs'

const problems = []
let count = 0

for (const { file, source } of frontendSources()) {
  for (const template of vueTemplates(source)) {
    count += 1
    if (!template.closed) problems.push(`${file}:${template.startLine}: Vue template literal was not closed`)
    template.lines.forEach((line, index) => {
      if (line.includes('`')) problems.push(`${file}:${template.startLine + index + 1}: raw backtick inside Vue template literal started at line ${template.startLine}`)
    })
  }
}

if (count === 0) problems.push('Vue template literal was not found')

if (problems.length > 0) {
  console.error(problems.join('\n'))
  console.error('Use <code>...</code> or escaped text instead of raw backticks inside template: `...`.')
  process.exit(1)
}

console.log(`Frontend template literal check OK: ${count} templates`)
