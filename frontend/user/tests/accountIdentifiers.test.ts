import test from 'node:test'
import assert from 'node:assert/strict'
import { identifierFrom } from '../src/utils/accountIdentifiers.ts'

// 卡密常以冒号分隔多字段发货：用户名:密码:邮箱:邮箱密码。
// 本地校验只应抠出首字段的公开标识做查活，密码/邮箱等后续字段不得被当成标识，
// 也不应因为整行带冒号就整体校验失败。
test('tiktok colon-delimited card line uses the first field as the username', () => {
  assert.deepEqual(identifierFrom('alice_tiktok:Passw0rd!:alice@example.com:MailPass1', 'tiktok'), {
    match: { identifier: 'alice_tiktok', type: '用户名' },
  })
  assert.deepEqual(identifierFrom('bob.smith1928:s3cret:Bob@Example.com:x', 'tiktok'), {
    match: { identifier: 'bob.smith1928', type: '用户名' },
  })
})

test('tiktok colon card line tolerates a fullwidth colon and a leading @', () => {
  assert.equal(identifierFrom('alice_tiktok：Passw0rd!', 'tiktok').match?.identifier, 'alice_tiktok')
  assert.equal(identifierFrom('@alice_tiktok:Passw0rd!', 'tiktok').match?.identifier, 'alice_tiktok')
})

test('facebook and x colon card lines keep their UID handling', () => {
  assert.deepEqual(identifierFrom('20531316728:whatever', 'facebook'), {
    match: { identifier: '20531316728', type: 'UID' },
  })
  assert.deepEqual(identifierFrom('1234567890123456:whatever', 'x'), {
    match: { identifier: 'id:1234567890123456', type: 'UID' },
  })
})

test('existing tiktok formats still resolve', () => {
  assert.equal(identifierFrom('alice_tiktok', 'tiktok').match?.identifier, 'alice_tiktok')
  assert.equal(identifierFrom('@alice_tiktok', 'tiktok').match?.identifier, 'alice_tiktok')
  assert.equal(
    identifierFrom('https://www.tiktok.com/@alice_tiktok', 'tiktok').match?.identifier,
    'alice_tiktok',
  )
})

test('a bare https url is not misread as a username via its scheme colon', () => {
  const out = identifierFrom('https://www.tiktok.com/alice_tiktok', 'tiktok')
  assert.equal(out.match, null)
  assert.equal(out.issue, '没有识别到该平台支持的账号标识')
})

test('triple-dash card lines use the first field as the username', () => {
  for (const [line, expected] of [
    ['raabneshi---x3%jl2FbX1Z9---korneev1tnou@rambler.ru---pK2Y12etcdHRs8', 'raabneshi'],
    ['boveco5---Xb6e%u7fM396---antonova9hhtc@rambler.ru---X352u2PfLWUDp', 'boveco5'],
    ['@alice_tiktok----Passw0rd!', 'alice_tiktok'],
    ['alice_tiktok------Passw0rd!', 'alice_tiktok'],
  ] as const) {
    assert.deepEqual(identifierFrom(line, 'tiktok'), {
      match: { identifier: expected, type: '用户名' },
    })
  }
})

test('hyphenated github usernames are not split on single dashes', () => {
  assert.equal(identifierFrom('john-doe', 'github').match?.identifier, 'john-doe')
  assert.equal(identifierFrom('john-doe---secret', 'github').match?.identifier, 'john-doe')
})
