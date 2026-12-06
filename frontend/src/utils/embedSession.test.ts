import assert from 'node:assert/strict'
import test from 'node:test'

import {
  chatlunaLoginRescueAction,
  rescueChatlunaLoginSession,
  resetChatlunaEmbedSessionForTests,
  tryChatlunaEmbedSession,
} from './embedSession.ts'
import { chatlunaSessionBridgeUrl, requestChatlunaSession } from './chatlunaSession.ts'
import type { ChatlunaSessionBridgeResponse } from './chatlunaSession.ts'

type StubResponse = { ok: boolean; status: number; json: () => Promise<unknown> }

function stubFetch(body: unknown, status = 200) {
  const calls: { url: string; init?: RequestInit }[] = []
  const impl = async (input: URL | RequestInfo, init?: RequestInit): Promise<Response> => {
    calls.push({ url: String(input), init })
    const response: StubResponse = {
      ok: status >= 200 && status < 300,
      status,
      json: async () => body,
    }
    // Minimal stand-in: the bridge only reads ok/status/json.
    return response as unknown as Response
  }
  return { calls, impl }
}

test.afterEach(() => {
  resetChatlunaEmbedSessionForTests()
})

test('the bridge URL lives below the app base and sends the session cookie', async () => {
  assert.equal(chatlunaSessionBridgeUrl(), '/_chatluna/session')
  const { calls, impl } = stubFetch({ token: 'bridged-jwt', user: { id: 'u1' } })
  const session = await requestChatlunaSession({ fetch: impl })
  assert.equal(session?.token, 'bridged-jwt')
  assert.equal(calls.length, 1)
  assert.equal(calls[0].url, '/_chatluna/session')
  assert.equal(calls[0].init?.credentials, 'same-origin')
  assert.equal(calls[0].init?.method, 'GET')
})

test('a rejected bridge (no ChatLuna session) resolves to null instead of throwing', async () => {
  const { impl } = stubFetch({ success: false, error: { code: 'UNAUTHORIZED' } }, 401)
  assert.equal(await requestChatlunaSession({ fetch: impl }), null)
})

test('a login JSON without a token is not a usable session', async () => {
  const { impl } = stubFetch({ user: { id: 'u1' } }, 200)
  assert.equal(await requestChatlunaSession({ fetch: impl }), null)
})

test('the guard persists a bridged session and keeps the login JSON intact', async () => {
  const { impl } = stubFetch({
    token: 'bridged-jwt',
    refresh_token: 'bridged-rt',
    user: { id: 'u1' },
    tenant: { id: 't1' },
    memberships: [{ tenant_id: 't1' }],
  })
  const persisted: ChatlunaSessionBridgeResponse[] = []
  const restored = await tryChatlunaEmbedSession((session) => { persisted.push(session) }, { fetch: impl })
  assert.equal(restored, true)
  assert.equal(persisted.length, 1)
  assert.equal(persisted[0].token, 'bridged-jwt')
  assert.deepEqual(persisted[0].tenant, { id: 't1' })
  assert.deepEqual(persisted[0].memberships, [{ tenant_id: 't1' }])
})

test('a token without a user is not enough to enter the workspace', async () => {
  const { impl } = stubFetch({ token: 'bridged-jwt' })
  let persisted = 0
  assert.equal(await tryChatlunaEmbedSession(() => { persisted += 1 }, { fetch: impl }), false)
  assert.equal(persisted, 0)
})

test('bridge attempts are budgeted per page load and reset after a success', async () => {
  const failing = stubFetch({}, 404)
  for (let attempt = 0; attempt < 3; attempt += 1) {
    assert.equal(await tryChatlunaEmbedSession(() => {}, { fetch: failing.impl }), false)
  }
  assert.equal(failing.calls.length, 2, 'a dead bridge is probed at most twice per load')

  resetChatlunaEmbedSessionForTests()
  const succeeding = stubFetch({ token: 'bridged-jwt', user: { id: 'u1' } })
  assert.equal(await tryChatlunaEmbedSession(() => {}, { fetch: succeeding.impl }), true)
  assert.equal(await tryChatlunaEmbedSession(() => {}, { fetch: succeeding.impl }), true)
  assert.equal(succeeding.calls.length, 2, 'success refills the budget for later navigations')
})

test('only an embedded, logged-out /login visit asks for the rescue', () => {
  assert.equal(chatlunaLoginRescueAction({ path: '/login', loggedIn: false, embed: true }), 'try-session')
  assert.equal(chatlunaLoginRescueAction({ path: '/login', loggedIn: true, embed: true }), 'none')
  assert.equal(chatlunaLoginRescueAction({ path: '/login', loggedIn: false, embed: false }), 'none')
  assert.equal(chatlunaLoginRescueAction({ path: '/platform/knowledge-bases', loggedIn: false, embed: true }), 'none')
})

test('an embedded /login visit with a live ChatLuna session redirects back to the workspace', async () => {
  const { impl } = stubFetch({ token: 'bridged-jwt', user: { id: 'u1' }, tenant: { id: 't1' } })
  const persisted: ChatlunaSessionBridgeResponse[] = []
  const result = await rescueChatlunaLoginSession(
    (session) => { persisted.push(session) },
    { path: '/login', loggedIn: false, embed: true },
    { fetch: impl },
  )
  assert.equal(result, 'redirect-workspace')
  assert.equal(persisted.length, 1)
  assert.equal(persisted[0].token, 'bridged-jwt')
})

test('an embedded /login visit keeps the login form when the bridge is gone', async () => {
  const { impl } = stubFetch({}, 401)
  let persisted = 0
  const result = await rescueChatlunaLoginSession(
    () => { persisted += 1 },
    { path: '/login', loggedIn: false, embed: true },
    { fetch: impl },
  )
  assert.equal(result, 'continue')
  assert.equal(persisted, 0)
})

test('a non-embedded /login visit never calls the bridge', async () => {
  const { calls, impl } = stubFetch({ token: 'bridged-jwt', user: { id: 'u1' } })
  const result = await rescueChatlunaLoginSession(
    () => {},
    { path: '/login', loggedIn: false, embed: false },
    { fetch: impl },
  )
  assert.equal(result, 'continue')
  assert.equal(calls.length, 0)
})
