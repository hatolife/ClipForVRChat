import test from 'node:test'
import assert from 'node:assert/strict'

const calls = []
const api = { RecheckAvatarBeacon: async () => { calls.push('beacon') } }
globalThis.window = { go: { main: { App: api } } }
const { ConnectionScreen } = await import('./connectionScreen.js')

test('接続画面で位置がないときだけ手動の再確認でAvatarBeaconを問い合わせる', async () => {
  const vm = {
    status: { beacon: { status: 'partial' } },
    evidence: { stream: true },
    app: {
      refreshConnection: async () => { calls.push('connection') },
      refreshOSCLogEntries: async () => { calls.push('log') },
      refreshSpoutSenders: async () => { calls.push('spout') }
    }
  }
  const check = ConnectionScreen.methods.recheck.bind(vm)
  const ordinary = ['connection', 'log', 'spout']
  await check()
  assert.deepEqual(calls.splice(0), ordinary)
  await check(true)
  assert.deepEqual(calls.splice(0), ['beacon', ...ordinary])
  for (const beacon of [
    { status: 'ready', fresh: true },
    { status: 'last_known', source: 'avatar_osc', updatedAt: '2027-01-01', pose: { position: {}, rotation: {} } }
  ]) {
    vm.status.beacon = beacon
    await check(true)
    assert.deepEqual(calls.splice(0), ordinary)
    assert.equal(vm.checking, false)
  }
})
