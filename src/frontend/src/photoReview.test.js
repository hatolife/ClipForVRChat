import { test } from 'node:test'
import assert from 'node:assert/strict'

const api = {}
globalThis.window = { go: { main: { App: api } } }
const { PhotoReview } = await import('./photoReview.js')
delete globalThis.window

function review() {
  const state = { ...PhotoReview.data(), ...PhotoReview.methods, app: {} }
  Object.defineProperty(state, 'sending', { get: PhotoReview.computed.sending })
  api.ReviewVRChatPhotos = async () => ({ photos: [{ id: 'new' }, { id: 'old' }], upload: true, save: true })
  return state
}

test('review requires an explicit selection and confirmation before submitting any ID', async () => {
  const view = review()
  const posted = []
  api.ProcessReviewedPhoto = async id => posted.push(id)
  await view.load(0)
  await view.submit()
  assert.deepEqual(view.selected, [])
  assert.equal(view.step, 'select')
  view.selected = ['new', 'old']
  await view.submit()
  await view.submit({ detail: 2 })
  assert.equal(view.step, 'confirm')
  view.cancel()
  assert.deepEqual(posted, [])
  assert.equal(view.step, 'select')
  await view.submit()
  await Promise.all([view.submit(), view.submit()])
  assert.deepEqual(posted, ['old', 'new'])
  assert.equal(view.step, 'done')
  assert.deepEqual(view.selected, [])
})

test('stop and a failed upload both leave the rest of the selection untouched', async () => {
  for (const failed of [false, true]) {
    const view = review()
    await view.load(0)
    view.selected = ['new', 'old']
    await view.submit()
    const posted = []
    api.ProcessReviewedPhoto = async id => {
      posted.push(id)
      if (failed) throw new Error('upload failed')
      view.cancel()
    }
    await view.submit()
    assert.deepEqual(posted, ['old'])
    assert.equal(view.step, 'done')
    assert.equal(Boolean(view.error), failed)
    assert.ok(view.message.startsWith(failed ? '0 / 2' : '1 / 2'))
  }
})

test('closing the dialog discards a late response and previous selections', async () => {
  const view = review()
  const pending = view.load(0)
  view.dismissed()
  await pending
  assert.deepEqual(view.photos, [])
  assert.deepEqual(view.selected, [])
  assert.equal(view.app.reviewingPhotos, false)
})
