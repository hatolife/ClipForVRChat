import fs from 'node:fs'
import path from 'node:path'

const root = process.cwd()
const directory = path.join(root, 'src', 'frontend', 'src')

// frontendSources はテストを除くフロントエンドの全JavaScriptを読む。
export function frontendSources() {
  return fs.readdirSync(directory)
    .filter((name) => name.endsWith('.js') && !name.endsWith('.test.js'))
    .sort()
    .map((name) => {
      const file = path.join(directory, name)
      return { file, source: fs.readFileSync(file, 'utf8') }
    })
}

// vueTemplates はファイル内のVue templateと、その開始行を返す。閉じていないtemplateはbodyをnullにする。
export function vueTemplates(source) {
  const lines = source.split(/\r?\n/)
  const templates = []
  for (let i = 0; i < lines.length; i += 1) {
    if (!lines[i].includes('template: `')) continue
    const end = lines.findIndex((line, index) => index > i && /^\s*`\s*,?\s*$/.test(line))
    templates.push({ startLine: i + 1, lines: end < 0 ? lines.slice(i + 1) : lines.slice(i + 1, end), closed: end >= 0 })
    if (end < 0) break
    i = end
  }
  return templates
}
