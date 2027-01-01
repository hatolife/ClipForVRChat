import assert from 'node:assert/strict'
import test from 'node:test'

import { PhotoScreen } from './photoScreen.js'
import { canDeleteHistoryLocal, dayLabel, filterPhotos, groupPhotos, pendingResults, photoRatio, sizeLabel, sortPhotos } from './photoLibrary.js'

const now = new Date(2026, 5, 21, 23, 0).getTime()
const at = (day, hour, minute = 0) => new Date(2026, 5, day, hour, minute).toISOString()
const items = [
  { id: 'a', takenAt: at(21, 22, 40), worldName: '屋上', worldJoinedAt: at(21, 22, 10), users: ['しらたま', 'Kinako'], kind: 'autoCapture', viewName: '正面' },
  { id: 'b', takenAt: at(21, 22, 50), worldName: '屋上', worldJoinedAt: at(21, 22, 10), users: ['Kinako', 'ミナト'], kind: 'photo', pinned: true },
  { id: 'c', createdAt: at(20, 12), kind: 'manual', name: 'poster.png' }
]

test('同じ滞在の写真をワールドの見出しへまとめ、場所が不明な写真は日付にする', () => {
  const groups = groupPhotos(sortPhotos(items), now)
  assert.deepEqual(groups.map(({ title, detail }) => [title, detail]), [['屋上', '今日 22:10から、3人と一緒に'], ['昨日', '1枚']])
  assert.deepEqual(groups[0].items.map(({ id }) => id), ['b', 'a'])
})

test('ワールド、人、日付、種類、ピン留めで絞り込む', () => {
  const ids = (filter) => filterPhotos(items, filter, now).map(({ id }) => id)
  assert.deepEqual(ids({ query: 'kinako 屋上' }), ['a', 'b'])
  assert.deepEqual(ids({ query: 'ＫＩＮＡＫＯ 正面' }), ['a'])
  assert.deepEqual(ids({ query: '6/20' }), ['c'])
  assert.deepEqual(ids({ kind: 'photo' }), ['b'])
  assert.deepEqual(ids({ pinnedOnly: true }), ['b'])
})

test('別の年の日付には年を付ける', () => {
  assert.equal(dayLabel(new Date(2025, 0, 2).getTime(), now), '2025年1月2日（木）')
  assert.equal(dayLabel(0, now), '日付不明')
})

test('極端な縦横比を抑え、大きさを表示する', () => {
  assert.equal(photoRatio({ width: 100, height: 1000 }), 0.5625)
  assert.equal(photoRatio({}), 16 / 9)
  assert.equal(sizeLabel({ width: 2048, height: 1152, bytes: 1887437 }), '2048 × 1152、1.8 MB')
})

test('履歴に載った結果は処理中の一覧へ重ねて出さない', () => {
  const results = [{ historyId: 'a' }, { error: '失敗' }, { processing: true }, { name: 'done' }]
  assert.deepEqual(pendingResults(results).map(({ key }) => key), ['result-1', 'result-2'])
  assert.equal(pendingResults(results, true).length, 3)
})

test('定期撮影の保存先を写真詳細に表示し、通常保存の管理外の原本は削除候補にしない', () => {
  const capture = { kind: 'autoCapture', outputPath: 'scheduled/front.png', localExists: true, localReadOnly: true }
  const managed = { outputPath: 'output/collage.png', localExists: true }
  const { localLabel, fileName } = PhotoScreen.methods
  assert.equal(localLabel(capture) || fileName(capture), 'front.png')
  assert.equal(localLabel({ ...capture, localExists: false }), 'ファイルが見つかりません')
  assert.equal(canDeleteHistoryLocal(capture), false)
  assert.equal(canDeleteHistoryLocal(managed), true)
  assert.equal(canDeleteHistoryLocal({ ...managed, pinned: true }), false)
  assert.equal(canDeleteHistoryLocal({ ...managed, localDeleted: true }), false)
})

test('旧履歴に混ざったワールドの入室ログは同席者の詳細・人数・検索から除く', () => {
  const original = { ...items[0], users: ['しらたま', '/ player=しらたま', '/ player=Me (local)'] }
  const history = PhotoScreen.computed.history.call({ app: { state: { history: [original] } } })
  assert.deepEqual(history[0].users, ['しらたま'])
  assert.equal(groupPhotos(history, now)[0].detail, '今日 22:10から、1人と一緒に')
  assert.equal(filterPhotos(history, { query: 'player=' }).length, 0)
  assert.equal(filterPhotos(history, { query: 'しらたま' }).length, 1)
  assert.equal(original.users.length, 3)
})
