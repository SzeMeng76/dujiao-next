import test from 'node:test'
import assert from 'node:assert/strict'
import { buildShareFileName, displayHost, wrapText } from '../src/utils/productShare.ts'

test('share file name: strips illegal characters and folds whitespace', () => {
  assert.equal(buildShareFileName('Muse Ai: 10亿/Token?', 'qrcode'), 'Muse-Ai-10亿Token-qrcode.png')
})

test('share file name: falls back when title is empty after cleaning', () => {
  assert.equal(buildShareFileName('', 'poster'), 'product-poster.png')
  assert.equal(buildShareFileName('???', 'poster'), 'product-poster.png')
})

test('share file name: truncates by code point without splitting characters', () => {
  const name = buildShareFileName('😀'.repeat(60), 'qrcode')
  assert.equal(name, `${'😀'.repeat(40)}-qrcode.png`)
})

test('display host: keeps host and port, tolerates malformed urls', () => {
  assert.equal(displayHost('https://shop.example.com/products/a?aff=x'), 'shop.example.com')
  assert.equal(displayHost('http://localhost:5173/products/a'), 'localhost:5173')
  assert.equal(displayHost('shop.example.com/products/a'), 'shop.example.com')
})

// 用「每个字符宽 10」模拟 canvas 度量，便于断言折行结果
const tenPerChar = (value: string) => Array.from(value).length * 10

test('wrap text: breaks at spaces without splitting words', () => {
  assert.deepEqual(wrapText('hello world again', 110, tenPerChar), ['hello world', 'again'])
})

test('wrap text: breaks long single words by character', () => {
  assert.deepEqual(wrapText('abcdefghij', 30, tenPerChar), ['abc', 'def', 'ghi', 'j'])
})

test('wrap text: handles CJK without spaces', () => {
  assert.deepEqual(wrapText('一二三四五六七', 30, tenPerChar), ['一二三', '四五六', '七'])
})

test('wrap text: keeps explicit newlines', () => {
  assert.deepEqual(wrapText('ab\ncd', 100, tenPerChar), ['ab', 'cd'])
})
